package workspace

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	maxSnapshotFiles       = 500
	maxSnapshotFileBytes   = 20 << 20
	maxSnapshotTotalBytes  = 100 << 20
	maxSnapshotArchiveSize = 110 << 20
	maxRetainedSnapshots   = 20
	maxRetainedSnapshotSize = 500 << 20
)

// CreateSnapshot stores a bounded point-in-time copy of selected regular files.
func (s *Store) CreateSnapshot(paths []string) (string, error) {
	if s == nil {
		return "", fmt.Errorf("workspace store is nil")
	}
	policy, err := LoadIgnorePolicy(s.Root)
	if err != nil {
		return "", err
	}

	unique := make(map[string]struct{}, len(paths))
	for _, value := range paths {
		rel := normalizeSnapshotPath(value)
		if rel == "" || rel == ".aicli" || strings.HasPrefix(rel, ".aicli/") || policy.Ignored(rel) {
			continue
		}
		unique[rel] = struct{}{}
	}
	if len(unique) == 0 {
		return "", fmt.Errorf("snapshot contains no eligible files")
	}
	if len(unique) > maxSnapshotFiles {
		return "", fmt.Errorf("snapshot exceeds the %d-file limit", maxSnapshotFiles)
	}

	names := make([]string, 0, len(unique))
	for rel := range unique {
		names = append(names, rel)
	}
	sort.Strings(names)

	type snapshotFile struct {
		name string
		data []byte
	}
	files := make([]snapshotFile, 0, len(names))
	var totalBytes int64
	for _, rel := range names {
		data, exists, readErr := readSnapshotSource(s.Root, rel)
		if readErr != nil {
			return "", fmt.Errorf("snapshot %s: %w", rel, readErr)
		}
		if !exists {
			continue
		}
		totalBytes += int64(len(data))
		if totalBytes > maxSnapshotTotalBytes {
			return "", fmt.Errorf("snapshot exceeds the %d-byte total limit", maxSnapshotTotalBytes)
		}
		files = append(files, snapshotFile{name: rel, data: data})
	}
	if len(files) == 0 {
		return "", fmt.Errorf("snapshot contains no existing regular files")
	}

	dir := filepath.Join(s.Root, ".aicli", "snapshots")
	if err := rejectSnapshotSymlinkComponents(s.Root, dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create snapshot directory: %w", err)
	}
	if err := rejectSnapshotSymlinkComponents(s.Root, dir); err != nil {
		return "", err
	}
	name := time.Now().UTC().Format("20060102-150405.000000000") + ".zip"
	target := filepath.Join(dir, name)
	file, err := os.CreateTemp(dir, ".snapshot-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := file.Name()
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(tmp)
	}
	zw := zip.NewWriter(file)
	for _, item := range files {
		entry, createErr := zw.Create(item.name)
		if createErr != nil {
			_ = zw.Close()
			cleanup()
			return "", createErr
		}
		if _, writeErr := entry.Write(item.data); writeErr != nil {
			_ = zw.Close()
			cleanup()
			return "", writeErr
		}
	}
	if err := zw.Close(); err != nil {
		cleanup()
		return "", err
	}
	if err := file.Sync(); err != nil {
		cleanup()
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if info, err := os.Stat(tmp); err != nil {
		_ = os.Remove(tmp)
		return "", err
	} else if info.Size() > maxSnapshotArchiveSize {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("snapshot archive exceeds the %d-byte limit", maxSnapshotArchiveSize)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := pruneSnapshots(dir); err != nil {
		return target, fmt.Errorf("snapshot created but retention cleanup failed: %w", err)
	}
	return target, nil
}

func readSnapshotSource(root, rel string) ([]byte, bool, error) {
	target, err := resolveSnapshotPath(root, rel)
	if err != nil {
		return nil, false, err
	}
	before, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.Mode().IsRegular() {
		return nil, false, fmt.Errorf("only regular non-symlink files can be snapshotted")
	}
	if before.Size() > maxSnapshotFileBytes {
		return nil, false, fmt.Errorf("file exceeds the %d-byte snapshot limit", maxSnapshotFileBytes)
	}
	file, err := os.Open(target)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	if !os.SameFile(before, after) || !after.Mode().IsRegular() {
		return nil, false, fmt.Errorf("file changed while the snapshot was being prepared")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSnapshotFileBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > maxSnapshotFileBytes {
		return nil, false, fmt.Errorf("file exceeds the %d-byte snapshot limit", maxSnapshotFileBytes)
	}
	return data, true, nil
}

func pruneSnapshots(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type retained struct {
		name string
		size int64
	}
	var snapshots []retained
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".zip" || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		snapshots = append(snapshots, retained{name: entry.Name(), size: info.Size()})
		total += info.Size()
	}
	sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].name < snapshots[j].name })
	for len(snapshots) > maxRetainedSnapshots || total > maxRetainedSnapshotSize {
		oldest := snapshots[0]
		if err := os.Remove(filepath.Join(dir, oldest.name)); err != nil {
			return err
		}
		total -= oldest.size
		snapshots = snapshots[1:]
	}
	return nil
}

func (s *Store) LatestSnapshot() (string, error) {
	if s == nil {
		return "", fmt.Errorf("workspace store is nil")
	}
	dir := filepath.Join(s.Root, ".aicli", "snapshots")
	if err := rejectSnapshotSymlinkComponents(s.Root, dir); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return "", fmt.Errorf("no snapshots exist")
	}
	if err != nil {
		return "", err
	}
	var latest string
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".zip" || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(dir, entry.Name()))
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if latest == "" || entry.Name() > filepath.Base(latest) {
			latest = filepath.Join(dir, entry.Name())
		}
	}
	if latest == "" {
		return "", fmt.Errorf("no snapshots exist")
	}
	return latest, nil
}

// RestoreSnapshot restores bounded regular files and never follows workspace symlinks.
func (s *Store) RestoreSnapshot(snapshot string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("workspace store is nil")
	}
	snapshot, err := filepath.Abs(snapshot)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(snapshot)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("snapshot archive must be a regular non-symlink file")
	}
	if info.Size() > maxSnapshotArchiveSize {
		return nil, fmt.Errorf("snapshot archive exceeds the %d-byte limit", maxSnapshotArchiveSize)
	}
	file, err := os.Open(snapshot)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, fmt.Errorf("snapshot archive changed while it was being opened")
	}
	if !opened.Mode().IsRegular() || opened.Size() > maxSnapshotArchiveSize {
		return nil, fmt.Errorf("snapshot archive exceeds the %d-byte limit", maxSnapshotArchiveSize)
	}
	zr, err := zip.NewReader(file, opened.Size())
	if err != nil {
		return nil, err
	}
	if len(zr.File) > maxSnapshotFiles {
		return nil, fmt.Errorf("snapshot contains more than %d entries", maxSnapshotFiles)
	}

	root, err := filepath.Abs(s.Root)
	if err != nil {
		return nil, err
	}
	policy, err := LoadIgnorePolicy(root)
	if err != nil {
		return nil, err
	}
	type pendingRestore struct {
		rel  string
		data []byte
	}
	pending := make([]pendingRestore, 0, len(zr.File))
	seen := make(map[string]struct{}, len(zr.File))
	var totalBytes uint64
	for _, entry := range zr.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.Mode()&os.ModeSymlink != 0 || !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("snapshot entry %q is not a regular file", entry.Name)
		}
		rel := normalizeSnapshotPath(entry.Name)
		if rel == "" || rel == ".aicli" || strings.HasPrefix(rel, ".aicli/") {
			return nil, fmt.Errorf("snapshot contains an unsafe path %q", entry.Name)
		}
		if _, ok := seen[rel]; ok {
			return nil, fmt.Errorf("snapshot contains duplicate path %q", rel)
		}
		seen[rel] = struct{}{}
		if policy.Ignored(rel) {
			continue
		}
		if entry.UncompressedSize64 > maxSnapshotFileBytes {
			return nil, fmt.Errorf("snapshot entry %q exceeds the per-file size limit", rel)
		}
		totalBytes += entry.UncompressedSize64
		if totalBytes > maxSnapshotTotalBytes {
			return nil, fmt.Errorf("snapshot exceeds the total uncompressed size limit")
		}
		if _, err := resolveSnapshotPath(root, rel); err != nil {
			return nil, fmt.Errorf("snapshot entry %q: %w", rel, err)
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, maxSnapshotFileBytes+1))
		_ = reader.Close()
		if readErr != nil {
			return nil, readErr
		}
		if int64(len(data)) > maxSnapshotFileBytes || uint64(len(data)) != entry.UncompressedSize64 {
			return nil, fmt.Errorf("snapshot entry %q has an invalid or excessive uncompressed size", rel)
		}
		pending = append(pending, pendingRestore{rel: rel, data: data})
	}

	restored := make([]string, 0, len(pending))
	for _, item := range pending {
		if err := restoreSnapshotFile(root, item.rel, item.data); err != nil {
			return restored, fmt.Errorf("restore %s: %w", item.rel, err)
		}
		restored = append(restored, item.rel)
	}
	return restored, nil
}

func restoreSnapshotFile(root, rel string, data []byte) error {
	target, err := resolveSnapshotPath(root, rel)
	if err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	if err := rejectSnapshotSymlinkComponents(root, target); err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if existing, err := os.Lstat(target); err == nil {
		if existing.Mode()&os.ModeSymlink != 0 || !existing.Mode().IsRegular() {
			return fmt.Errorf("restore target is not a regular non-symlink file")
		}
		mode = existing.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(parent, ".fuze-restore-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := rejectSnapshotSymlinkComponents(root, target); err != nil {
		return err
	}
	renameErr := os.Rename(tmpPath, target)
	if renameErr != nil && runtime.GOOS == "windows" {
		if existing, statErr := os.Lstat(target); statErr == nil && existing.Mode().IsRegular() && existing.Mode()&os.ModeSymlink == 0 {
			if removeErr := os.Remove(target); removeErr == nil {
				renameErr = os.Rename(tmpPath, target)
			}
		}
	}
	return renameErr
}

func resolveSnapshotPath(root, rel string) (string, error) {
	normalized := normalizeSnapshotPath(rel)
	if normalized == "" {
		return "", fmt.Errorf("unsafe snapshot path %q", rel)
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	target, err := filepath.Abs(filepath.Join(base, filepath.FromSlash(normalized)))
	if err != nil {
		return "", err
	}
	relBack, err := filepath.Rel(base, target)
	if err != nil || relBack == ".." || strings.HasPrefix(relBack, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("snapshot path escapes workspace")
	}
	if err := rejectSnapshotSymlinkComponents(base, target); err != nil {
		return "", err
	}
	return target, nil
}

func rejectSnapshotSymlinkComponents(root, target string) error {
	base, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("snapshot path escapes workspace")
	}
	current := base
	if rel == "." {
		return nil
	}
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if os.IsNotExist(statErr) {
			continue
		}
		if statErr != nil {
			return statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic links are not allowed in snapshots")
		}
	}
	return nil
}

func normalizeSnapshotPath(value string) string {
	portable := strings.ReplaceAll(value, "\\", "/")
	if strings.TrimSpace(portable) == "" || strings.ContainsRune(portable, 0) || strings.ContainsAny(portable, ":<>\"|?*") || strings.HasPrefix(portable, "/") || hasSnapshotWindowsVolumePrefix(portable) {
		return ""
	}
	for _, part := range strings.Split(portable, "/") {
		if part == ".." {
			return ""
		}
	}
	clean := path.Clean(portable)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	return clean
}

func hasSnapshotWindowsVolumePrefix(value string) bool {
	return len(value) >= 2 &&
		((value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= 'a' && value[0] <= 'z')) &&
		value[1] == ':'
}
