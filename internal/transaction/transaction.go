package transaction

import (
	"fmt"
	"os"
	"path/filepath"
)

type Snapshot struct {
	Path    string
	Exists  bool
	Content []byte
	Mode    os.FileMode
}

type Transaction struct {
	snapshots map[string]Snapshot
	changed   []string
	closed    bool
}

func New() *Transaction {
	return &Transaction{snapshots: make(map[string]Snapshot)}
}

func (t *Transaction) Capture(path string) error {
	if t.closed {
		return fmt.Errorf("transaction is closed")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, ok := t.snapshots[path]; ok {
		return nil
	}

	info, err := os.Stat(path)
	if err == nil {
		if info.IsDir() {
			return fmt.Errorf("cannot capture directory: %s", path)
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return fmt.Errorf("capture %s: %w", path, readErr)
		}
		t.snapshots[path] = Snapshot{
			Path:    path,
			Exists:  true,
			Content: content,
			Mode:    info.Mode(),
		}
		return nil
	}
	if os.IsNotExist(err) {
		t.snapshots[path] = Snapshot{Path: path}
		return nil
	}
	return fmt.Errorf("inspect %s: %w", path, err)
}

func (t *Transaction) Write(path string, content []byte, mode os.FileMode) error {
	if err := t.Capture(path); err != nil {
		return err
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}
	if err := writeFileAtomically(path, content, mode); err != nil {
		return fmt.Errorf("stage %s: %w", path, err)
	}
	t.changed = append(t.changed, path)
	return nil
}

func (t *Transaction) Delete(path string) error {
	if err := t.Capture(path); err != nil {
		return err
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete %s: %w", path, err)
	}
	t.changed = append(t.changed, path)
	return nil
}

func (t *Transaction) Rollback() error {
	if t.closed {
		return fmt.Errorf("transaction is closed")
	}
	var firstErr error
	for i := len(t.changed) - 1; i >= 0; i-- {
		path := t.changed[i]
		snapshot, ok := t.snapshots[path]
		if !ok {
			continue
		}
		if snapshot.Exists {
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if err := writeFileAtomically(path, snapshot.Content, snapshot.Mode); err != nil {
				if firstErr == nil {
					firstErr = err
				}
			}
		} else if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	t.closed = true
	return firstErr
}

func (t *Transaction) Commit() {
	t.closed = true
	t.snapshots = nil
	t.changed = nil
}


// writeFileAtomically stages data in a uniquely-created file beside the target.
// CreateTemp prevents an attacker from pre-creating a predictable symlink at the
// staging path and redirecting writes outside the workspace.
func writeFileAtomically(path string, content []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".fuzetx-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(mode.Perm()); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
