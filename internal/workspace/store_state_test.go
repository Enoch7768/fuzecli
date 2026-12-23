package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveStateDoesNotFollowPredictableTemporarySymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks may require elevated privileges on Windows")
	}
	root := t.TempDir()
	dir := filepath.Join(root, ".aicli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("keep-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "state.json.tmp")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	store := &Store{Root: root}
	state := State{FileHashes: map[string]string{"main.go": "abc123"}}
	if err := store.SaveState(state); err != nil {
		t.Fatal(err)
	}
	outsideData, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(outsideData) != "keep-secret" {
		t.Fatalf("outside symlink target changed: %q", outsideData)
	}
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got State
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.FileHashes["main.go"] != "abc123" {
		t.Fatalf("saved state = %+v", got)
	}
}
