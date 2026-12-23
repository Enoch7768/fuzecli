package api

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/app"
	"github.com/Enoch7768/fuzecli/internal/workspace"
)

func newSecurityTestService(root string) *Service {
	return &Service{App: &app.App{Store: &workspace.Store{Root: root}}}
}

func TestServiceReadFileBlocksSecretsAndInternalFiles(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		".env": "API_KEY=do-not-read",
		".aws/credentials": "aws_secret_access_key=do-not-read",
		".docker/config.json": "{\"auths\":{}}",
		".kube/config": "token: do-not-read",
		".git/config": "[remote]",
		".aicli/state.json": "{}",
		"main.go": "package main",
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { t.Fatal(err) }
		if err := os.WriteFile(path, []byte(content), 0600); err != nil { t.Fatal(err) }
	}
	service := newSecurityTestService(root)
	for _, rel := range []string{".env", ".aws/credentials", ".docker/config.json", ".kube/config", ".git/config", ".aicli/state.json"} {
		if _, err := service.ReadFile(rel); err == nil {
			t.Errorf("ReadFile(%q) unexpectedly exposed a protected path", rel)
		}
	}
	if got, err := service.ReadFile("main.go"); err != nil || got != "package main" {
		t.Fatalf("ReadFile(main.go) = %q, %v", got, err)
	}
}

func TestServiceWriteFileBlocksSecretPaths(t *testing.T) {
	root := t.TempDir()
	secret := filepath.Join(root, ".env")
	if err := os.WriteFile(secret, []byte("API_KEY=keep"), 0600); err != nil { t.Fatal(err) }
	if err := newSecurityTestService(root).WriteFile(".env", "API_KEY=overwrite"); err == nil {
		t.Fatal("WriteFile unexpectedly allowed a hard-blocked secret path")
	}
	data, err := os.ReadFile(secret)
	if err != nil { t.Fatal(err) }
	if string(data) != "API_KEY=keep" { t.Fatalf("secret file changed: %q", data) }
}

func TestServiceListFilesFiltersSecretsAndInternalDirectories(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"main.go", ".env", ".aws/credentials", ".docker/config.json", ".git/config", ".aicli/state.json"} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { t.Fatal(err) }
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil { t.Fatal(err) }
	}
	if runtime.GOOS != "windows" {
		outside := filepath.Join(t.TempDir(), "outside.txt")
		if err := os.WriteFile(outside, []byte("external"), 0600); err != nil { t.Fatal(err) }
		if err := os.Symlink(outside, filepath.Join(root, "linked.txt")); err != nil { t.Fatal(err) }
	}
	files, err := newSecurityTestService(root).ListFiles("")
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(files, []string{"main.go"}) {
		t.Fatalf("ListFiles exposed unexpected paths: %#v", files)
	}
}

func TestAdditionalWorkspaceRootFileAccessUsesSecretPolicy(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".aws"), 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("secret"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, ".aws", "credentials"), []byte("secret"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main"), 0600); err != nil { t.Fatal(err) }
	server := &Server{roots: []string{root}}
	if server.workspacePathAllowed(filepath.Join(root, ".env")) {
		t.Fatal("additional-root API path allowed .env")
	}
	if server.workspacePathAllowed(filepath.Join(root, ".aws", "credentials")) {
		t.Fatal("additional-root API path allowed AWS credentials")
	}
	if !server.workspacePathAllowed(filepath.Join(root, "main.go")) {
		t.Fatal("additional-root API path rejected ordinary source")
	}
	files, err := listWorkspaceRootFiles(root, "")
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(files, []string{filepath.ToSlash(root)+"/main.go"}) {
		t.Fatalf("additional-root file listing exposed protected paths: %#v", files)
	}
}
