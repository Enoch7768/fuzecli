package workspace

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTestSnapshot(t *testing.T, entries map[string][]byte) string {
	t.Helper()
	archive, err := os.CreateTemp(t.TempDir(), "snapshot-*.zip")
	if err != nil { t.Fatal(err) }
	writer := zip.NewWriter(archive)
	for name, data := range entries {
		entry, err := writer.Create(name)
		if err != nil { t.Fatal(err) }
		if _, err := entry.Write(data); err != nil { t.Fatal(err) }
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }
	if err := archive.Close(); err != nil { t.Fatal(err) }
	return archive.Name()
}

func writeOrderedTestSnapshot(t *testing.T, entries []struct {
	name string
	data []byte
}) string {
	t.Helper()
	archive, err := os.CreateTemp(t.TempDir(), "snapshot-ordered-*.zip")
	if err != nil { t.Fatal(err) }
	writer := zip.NewWriter(archive)
	for _, item := range entries {
		entry, err := writer.Create(item.name)
		if err != nil { t.Fatal(err) }
		if _, err := entry.Write(item.data); err != nil { t.Fatal(err) }
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }
	if err := archive.Close(); err != nil { t.Fatal(err) }
	return archive.Name()
}

func TestCreateAndRestoreSnapshotRoundTrip(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "src", "main.go")
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(file, []byte("original"), 0640); err != nil { t.Fatal(err) }
	store := &Store{Root: root}
	snapshot, err := store.CreateSnapshot([]string{"src/main.go"})
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(file, []byte("changed"), 0644); err != nil { t.Fatal(err) }
	restored, err := store.RestoreSnapshot(snapshot)
	if err != nil { t.Fatal(err) }
	if len(restored) != 1 || restored[0] != "src/main.go" { t.Fatalf("restored paths = %#v", restored) }
	data, err := os.ReadFile(file)
	if err != nil { t.Fatal(err) }
	if string(data) != "original" { t.Fatalf("restored content = %q", data) }
	info, err := os.Stat(file)
	if err != nil { t.Fatal(err) }
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0640 {
		t.Fatalf("restored mode = %o, want 640", info.Mode().Perm())
	}
}

func TestCreateSnapshotRejectsSymlinkedFilesAndParents(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("outside-secret"), 0600); err != nil { t.Fatal(err) }
	fileLink := filepath.Join(root, "secret-link.txt")
	if err := os.Symlink(secret, fileLink); err != nil { t.Skipf("symlinks unavailable: %v", err) }
	dirLink := filepath.Join(root, "outside")
	if err := os.Symlink(outside, dirLink); err != nil { t.Skipf("directory symlinks unavailable: %v", err) }
	store := &Store{Root: root}
	for _, rel := range []string{"secret-link.txt", "outside/secret.txt"} {
		if _, err := store.CreateSnapshot([]string{rel}); err == nil {
			t.Errorf("snapshot accepted symlink path %q", rel)
		}
	}
}

func TestSnapshotStorageRejectsSymlinkedSnapshotDirectory(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".aicli"), 0700); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(root, ".aicli", "snapshots")); err != nil { t.Skipf("directory symlinks unavailable: %v", err) }
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main"), 0644); err != nil { t.Fatal(err) }
	store := &Store{Root: root}
	if _, err := store.CreateSnapshot([]string{"main.go"}); err == nil {
		t.Fatal("snapshot creation followed a symlinked snapshot directory")
	}
	if _, err := store.LatestSnapshot(); err == nil {
		t.Fatal("latest snapshot lookup followed a symlinked snapshot directory")
	}
	entries, err := os.ReadDir(outside)
	if err != nil { t.Fatal(err) }
	if len(entries) != 0 { t.Fatalf("snapshot storage wrote outside workspace: %#v", entries) }
}

func TestRestoreSnapshotRejectsTraversalAndSymlinkParents(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	store := &Store{Root: root}
	for _, name := range []string{"../escape.txt", "..\\..\\escape.txt"} {
		archive := writeTestSnapshot(t, map[string][]byte{name: []byte("escape")})
		if _, err := store.RestoreSnapshot(archive); err == nil {
			t.Errorf("restore accepted traversal path %q", name)
		}
	}
	link := filepath.Join(root, "outside")
	if err := os.Symlink(outside, link); err != nil { t.Skipf("directory symlinks unavailable: %v", err) }
	archive := writeTestSnapshot(t, map[string][]byte{"outside/owned.txt": []byte("not-written")})
	if _, err := store.RestoreSnapshot(archive); err == nil {
		t.Fatal("restore accepted a symlinked parent directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "owned.txt")); !os.IsNotExist(err) {
		t.Fatalf("restore wrote outside the workspace: %v", err)
	}
}

func TestRestoreSnapshotValidatesWholeArchiveBeforeWriting(t *testing.T) {
	root := t.TempDir()
	store := &Store{Root: root}
	archive := writeOrderedTestSnapshot(t, []struct {
		name string
		data []byte
	}{
		{name: "safe.txt", data: []byte("would-be-partial")},
		{name: "../escape.txt", data: []byte("escape")},
	})
	if _, err := store.RestoreSnapshot(archive); err == nil {
		t.Fatal("restore accepted archive containing a traversal entry")
	}
	if _, err := os.Stat(filepath.Join(root, "safe.txt")); !os.IsNotExist(err) {
		t.Fatalf("restore wrote an earlier entry before validating the unsafe entry: %v", err)
	}
}

func TestRestoreSnapshotRejectsOversizedEntries(t *testing.T) {
	root := t.TempDir()
	store := &Store{Root: root}
	archive := writeTestSnapshot(t, map[string][]byte{"large.bin": []byte(strings.Repeat("x", maxSnapshotFileBytes+1))})
	if _, err := store.RestoreSnapshot(archive); err == nil {
		t.Fatal("restore accepted an oversized uncompressed entry")
	}
}

func TestCreateSnapshotRejectsOversizedFiles(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "large.bin")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil { t.Fatal(err) }
	if err := os.Truncate(file, maxSnapshotFileBytes+1); err != nil { t.Fatal(err) }
	store := &Store{Root: root}
	if _, err := store.CreateSnapshot([]string{"large.bin"}); err == nil {
		t.Fatal("snapshot accepted an oversized file")
	}
}

func TestSnapshotRetentionIsBounded(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".aicli", "snapshots")
	if err := os.MkdirAll(dir, 0700); err != nil { t.Fatal(err) }
	for i := 0; i < maxRetainedSnapshots+5; i++ {
		name := filepath.Join(dir, fmt.Sprintf("%03d.zip", i))
		if err := os.WriteFile(name, []byte("snapshot"), 0600); err != nil { t.Fatal(err) }
	}
	if err := pruneSnapshots(dir); err != nil { t.Fatal(err) }
	entries, err := os.ReadDir(dir)
	if err != nil { t.Fatal(err) }
	if len(entries) != maxRetainedSnapshots {
		t.Fatalf("retained %d snapshots, want %d", len(entries), maxRetainedSnapshots)
	}
	if _, err := os.Stat(filepath.Join(dir, "000.zip")); !os.IsNotExist(err) {
		t.Fatal("oldest snapshot was not pruned")
	}
}

func TestNormalizeSnapshotPathRejectsWindowsTraversal(t *testing.T) {
	for _, value := range []string{"..\\secret.txt", "C:\\secret.txt", "file.txt:secret", "\\\\server\\share\\file.txt", "src/../secret.txt"} {
		if got := normalizeSnapshotPath(value); got != "" {
			t.Errorf("normalizeSnapshotPath(%q) = %q, want rejection", value, got)
		}
	}
}
