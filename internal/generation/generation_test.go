package generation

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParsePlanAcceptsFencesAndUnknownFields(t *testing.T) {
	raw := "```json\n{\"files\":[{\"path\":\"x.go\",\"content\":\"package x\",\"action\":\"create\"}],\"explanation\":\"x\",\"commands\":[],\"extra\":1}\n```"
	plan, err := ParsePlan(raw)
	if err != nil {
		t.Fatalf("compatible JSON should be accepted: %v", err)
	}
	if len(plan.Files) != 1 || plan.Files[0].Path != "x.go" {
		t.Fatalf("unexpected plan: %#v", plan)
	}
}

func TestResolveRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{
		"../x.txt",
		"foo/../../x",
		"foo/..",
		"foo/bar/..",
		"foo\\..",
		"foo\\bar\\..",
		"foo\\..\\secret",
		`/absolute.txt`,
		`C:\outside.txt`,
		"file\x00name.txt",
	} {
		t.Run(p, func(t *testing.T) {
			if _, err := Resolve(root, p); err == nil {
				t.Fatalf("expected rejection for %q", p)
			}
		})
	}
}

func TestApplyCreatesAndDeletes(t *testing.T) {
	root := t.TempDir()
	plan := Plan{Files: []FileChange{{Path: "src/main.go", Content: "package main\n", Action: "create"}}}
	if _, err := Apply(root, plan); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "src", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "package main\n" {
		t.Fatalf("content = %q", string(b))
	}
	if _, err := Apply(root, Plan{Files: []FileChange{{Path: "src/main.go", Action: "delete"}}}); err != nil {
		t.Fatal(err)
	}
}

func TestApplyPreventsPartialChanges(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "existing.txt")
	if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	plan := Plan{Files: []FileChange{
		{Path: "existing.txt", Content: "changed", Action: "modify"},
		{Path: "existing.txt", Content: "again", Action: "modify"},
	}}
	if _, err := Apply(root, plan); err == nil {
		t.Fatal("expected duplicate plan to fail")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "original" {
		t.Fatalf("partial change was applied: %q", string(b))
	}
}

 
func TestResolveRejectsSymlinkInAnyAncestor(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation unavailable on this platform: %v", err)
	}
	for _, rel := range []string{
		filepath.Join("linked", "existing.txt"),
		filepath.Join("linked", "nested", "new.txt"),
	} {
		t.Run(rel, func(t *testing.T) {
			if _, err := Resolve(root, rel); err == nil {
				t.Fatalf("expected symlink ancestor to be rejected for %q", rel)
			}
		})
	}
}

func TestApplyUsesExclusiveTemporaryFiles(t *testing.T) {
	root := t.TempDir()
	if _, err := Apply(root, Plan{Files: []FileChange{
		{Path: "nested/new.txt", Content: "safe", Action: "create"},
	}}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "nested", "new.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "safe" {
		t.Fatalf("unexpected file contents: %q", got)
	}
	entries, err := os.ReadDir(filepath.Join(root, "nested"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "new.txt" {
		t.Fatalf("unexpected staging artifacts remain: %#v", entries)
	}
}
