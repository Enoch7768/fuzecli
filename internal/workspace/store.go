package workspace

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Enoch7768/fuzecli/internal/provider"
	_ "modernc.org/sqlite"
)

type State struct {
	FileHashes     map[string]string `json:"file_hashes"`
	ActiveProvider string            `json:"active_provider"`
	ActiveModel    string            `json:"active_model"`
}

type Store struct {
	Root   string
	DB     *sql.DB
	writeMu sync.Mutex
}

func Init(root string) (*Store, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, ".aicli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create .aicli: %w", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "session.db"))
	if err != nil {
		return nil, fmt.Errorf("open session database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err := db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=15000; PRAGMA foreign_keys=ON;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure session database: %w", err)
	}
	schema := `CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY AUTOINCREMENT, role TEXT NOT NULL, content TEXT NOT NULL, created_at TEXT NOT NULL);CREATE TABLE IF NOT EXISTS sessions(id INTEGER PRIMARY KEY AUTOINCREMENT, started_at TEXT NOT NULL, ended_at TEXT);CREATE TABLE IF NOT EXISTS touched_files(path TEXT PRIMARY KEY);CREATE TABLE IF NOT EXISTS telemetry_events(id INTEGER PRIMARY KEY AUTOINCREMENT,request_id TEXT NOT NULL,time TEXT NOT NULL,provider TEXT NOT NULL,model TEXT, prompt_tokens INTEGER NOT NULL DEFAULT 0,completion_tokens INTEGER NOT NULL DEFAULT 0,total_tokens INTEGER NOT NULL DEFAULT 0,latency_ms INTEGER NOT NULL DEFAULT 0,streaming INTEGER NOT NULL DEFAULT 0,success INTEGER NOT NULL DEFAULT 0,error TEXT,error_kind TEXT);`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize session database: %w", err)
	}
	return &Store{Root: root, DB: db}, nil
}

func Open(root string) (*Store, error) {
	return Init(root)
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) write(fn func() error) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("workspace database is not initialized")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var last error
	for attempt := 0; attempt < 8; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		last = err
		if !isSQLiteBusy(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 150 * time.Millisecond)
	}
	return last
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") ||
		strings.Contains(message, "database table is locked") ||
		strings.Contains(message, "sqlite_busy")
}

func (s *Store) SaveTelemetryEvent(event provider.TelemetryEvent) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("workspace database is not initialized")
	}
	err := s.write(func() error {
		_, err := s.DB.Exec(`INSERT INTO telemetry_events(request_id,time,provider,model,prompt_tokens,completion_tokens,total_tokens,latency_ms,streaming,success,error,error_kind) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			event.RequestID, event.Time.UTC().Format(time.RFC3339Nano), event.Provider, event.Model, event.PromptTokens, event.CompletionTokens, event.TotalTokens, event.LatencyMs, boolInt(event.Streaming), boolInt(event.Success), event.Error, event.ErrorKind)
		return err
	})
	return err
}

func (s *Store) TelemetryEvents(limit int) ([]provider.TelemetryEvent, error) {
	if limit <= 0 { limit = 500 }
	rows, err := s.DB.Query(`SELECT request_id,time,provider,model,prompt_tokens,completion_tokens,total_tokens,latency_ms,streaming,success,error,error_kind FROM telemetry_events ORDER BY id DESC LIMIT ?`, limit)
	if err != nil { return nil, err }
	defer rows.Close()
	out := make([]provider.TelemetryEvent, 0, limit)
	for rows.Next() {
		var e provider.TelemetryEvent
		var ts string
		var streaming, success int
		if err := rows.Scan(&e.RequestID,&ts,&e.Provider,&e.Model,&e.PromptTokens,&e.CompletionTokens,&e.TotalTokens,&e.LatencyMs,&streaming,&success,&e.Error,&e.ErrorKind); err != nil { return nil, err }
		e.Time, err = time.Parse(time.RFC3339Nano, ts)
		if err != nil { return nil, err }
		e.Streaming = streaming != 0
		e.Success = success != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

func boolInt(v bool) int { if v { return 1 }; return 0 }

func (s *Store) AddMessage(m provider.Message) error {
	err := s.write(func() error {
		_, err := s.DB.Exec(`INSERT INTO messages(role,content,created_at) VALUES(?,?,?)`, m.Role, m.Content, time.Now().UTC().Format(time.RFC3339Nano))
		return err
	})
	if err != nil {
		return fmt.Errorf("save conversation message: %w", err)
	}
	return nil
}

func (s *Store) ClearMemory() error {
	if err := s.write(func() error {
		_, err := s.DB.Exec(`DELETE FROM messages`)
		return err
	}); err != nil {
		return fmt.Errorf("clear conversation memory: %w", err)
	}
	return nil
}

func (s *Store) History(limit int) ([]provider.Message, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.DB.Query(`SELECT role,content FROM messages ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rev []provider.Message
	for rows.Next() {
		var m provider.Message
		if err := rows.Scan(&m.Role, &m.Content); err != nil {
			return nil, err
		}
		rev = append(rev, m)
	}
	out := make([]provider.Message, len(rev))
	for i := range rev {
		out[len(rev)-1-i] = rev[i]
	}
	return out, rows.Err()
}

func (s *Store) MarkTouched(paths []string) error {
	return s.write(func() error {
		for _, p := range paths {
			if _, err := s.DB.Exec(`INSERT OR IGNORE INTO touched_files(path) VALUES(?)`, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Touched() ([]string, error) {
	rows, err := s.DB.Query(`SELECT path FROM touched_files ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) LoadState() (State, error) {
	p := filepath.Join(s.Root, ".aicli", "state.json")
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return State{FileHashes: map[string]string{}}, nil
	}
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, err
	}
	if st.FileHashes == nil {
		st.FileHashes = map[string]string{}
	}
	return st, nil
}

func (s *Store) SaveState(st State) error {
	p := filepath.Join(s.Root, ".aicli", "state.json")
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(p), ".state-*.tmp")
	if err != nil { return err }
	tmp := file.Name()
	defer os.Remove(tmp)
	if err := file.Chmod(0600); err != nil { _ = file.Close(); return err }
	if _, err := file.Write(b); err != nil { _ = file.Close(); return err }
	if err := file.Sync(); err != nil { _ = file.Close(); return err }
	if err := file.Close(); err != nil { return err }
	return os.Rename(tmp, p)
}

func (s *Store) RefreshHashes(paths []string) error {
	st, err := s.LoadState()
	if err != nil {
		return err
	}
	for _, rel := range paths {
		path, resolveErr := filepath.Abs(filepath.Join(s.Root, filepath.FromSlash(rel)))
		if resolveErr != nil {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			delete(st.FileHashes, filepath.ToSlash(rel))
			continue
		}
		h := sha256.Sum256(b)
		st.FileHashes[filepath.ToSlash(rel)] = hex.EncodeToString(h[:])
	}
	return s.SaveState(st)
}

func (s *Store) WorkspaceContext() (string, error) {
	policy, err := LoadIgnorePolicy(s.Root)
	if err != nil {
		return "", fmt.Errorf("load .aicliignore: %w", err)
	}

	touched, err := s.Touched()
	if err != nil {
		return "", err
	}

	seen := make(map[string]struct{}, len(touched))
	paths := make([]string, 0, len(touched))
	for _, rel := range touched {
		rel = filepath.ToSlash(rel)
		if policy.Ignored(rel) {
			continue
		}
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}
		paths = append(paths, rel)
	}

	var discovered []string
	err = filepath.WalkDir(s.Root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == s.Root {
			return nil
		}
		// Never follow file symlinks while building model context: a harmless-
		// looking workspace path could otherwise point outside the repository.
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(s.Root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if policy.Ignored(rel) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if workspaceContextSkipDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if _, ok := seen[rel]; ok || !workspaceContextTextPath(rel) {
			return nil
		}
		discovered = append(discovered, rel)
		return nil
	})
	if err != nil {
		return "", err
	}

	sort.Strings(discovered)
	paths = append(paths, discovered...)

	var b strings.Builder
	b.WriteString("Workspace context is filtered by FuzeCLI security policy and .aicliignore. Secret-bearing paths are never included. The complete repository remains on disk and is authoritative. Binary files and generated/dependency directories are excluded.\n")

	for _, rel := range paths {
		if policy.Ignored(rel) {
			continue
		}
		path, err := filepath.Abs(filepath.Join(s.Root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil || !workspaceContextTextData(data) {
			continue
		}
		writeWorkspaceFileChunks(&b, rel, string(data))
	}
	return b.String(), nil
}

const workspaceChunkSize = 2400

func writeWorkspaceFileChunks(b *strings.Builder, rel, content string) {
	if len(content) <= workspaceChunkSize {
		b.WriteString(fmt.Sprintf("\n--- %s ---\n", rel))
		b.WriteString(content)
		b.WriteByte('\n')
		return
	}
	parts := splitWorkspaceContent(content, workspaceChunkSize)
	for i, part := range parts {
		b.WriteString(fmt.Sprintf("\n--- %s [part %d/%d] ---\n", rel, i+1, len(parts)))
		b.WriteString(part)
		if !strings.HasSuffix(part, "\n") {
			b.WriteByte('\n')
		}
	}
}

func splitWorkspaceContent(content string, maxChars int) []string {
	if len(content) <= maxChars {
		return []string{content}
	}
	parts := make([]string, 0, (len(content)/maxChars)+1)
	remaining := content
	for len(remaining) > maxChars {
		cut := maxChars
		if idx := strings.LastIndex(remaining[:maxChars], "\n"); idx >= maxChars/2 {
			cut = idx + 1
		}
		parts = append(parts, remaining[:cut])
		remaining = remaining[cut:]
	}
	if remaining != "" {
		parts = append(parts, remaining)
	}
	return parts
}

func workspaceContextSkipDir(name string) bool {
	switch strings.ToLower(name) {
	case ".aicli", ".git", ".hg", ".svn", "node_modules", "vendor", "dist", "build", "target", ".next", ".nuxt", ".cache", "coverage", ".idea", ".vscode":
		return true
	default:
		return false
	}
}

func workspaceContextTextPath(rel string) bool {
	ext := strings.ToLower(filepath.Ext(rel))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".bmp", ".tif", ".tiff", ".svgz", ".pdf", ".zip", ".7z", ".rar", ".gz", ".tar", ".exe", ".dll", ".so", ".dylib", ".bin", ".mp3", ".wav", ".flac", ".mp4", ".mov", ".avi", ".mkv", ".woff", ".woff2", ".ttf", ".otf":
		return false
	default:
		return true
	}
}

func workspaceContextTextData(data []byte) bool {
	return len(data) > 0 && !bytes.Contains(data, []byte{0})
}
