package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/app"
	"github.com/Enoch7768/fuzecli/internal/workspace"
)

func TestRequireExternalToken(t *testing.T) {
	if err := RequireExternalToken("127.0.0.1:8787", ""); err != nil {
		t.Fatalf("loopback without token should be allowed: %v", err)
	}
	if err := RequireExternalToken("0.0.0.0:8787", ""); err == nil {
		t.Fatal("non-loopback without token should be rejected")
	}
	if err := RequireExternalToken("0.0.0.0:8787", "secret"); err != nil {
		t.Fatalf("non-loopback with token should be allowed: %v", err)
	}
}

func TestSecurityHeaders(t *testing.T) {
	server := NewServer(nil, "")
	handler := server.securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	for _, name := range []string{
		"Content-Security-Policy",
		"X-Frame-Options",
		"X-Content-Type-Options",
		"Referrer-Policy",
		"Permissions-Policy",
	} {
		if rec.Header().Get(name) == "" {
			t.Fatalf("missing security header %s", name)
		}
	}
}


func TestOriginMiddlewareRejectsLookalikeHosts(t *testing.T) {
	server := &Server{}
	handler := server.origin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	cases := []struct {
		origin      string
		requestHost string
		want        int
	}{
		{origin: "http://localhost:8787", requestHost: "localhost:8787", want: http.StatusNoContent},
		{origin: "http://127.0.0.1:8787", requestHost: "127.0.0.1:8787", want: http.StatusNoContent},
		{origin: "http://[::1]:8787", requestHost: "[::1]:8787", want: http.StatusNoContent},
		{origin: "http://localhost:8787", requestHost: "127.0.0.1:8787", want: http.StatusForbidden},
		{origin: "http://localhost:8787", requestHost: "localhost:8788", want: http.StatusForbidden},
		{origin: "http://localhost.evil:8787", requestHost: "localhost.evil:8787", want: http.StatusForbidden},
		{origin: "http://127.0.0.1.evil:8787", requestHost: "127.0.0.1.evil:8787", want: http.StatusForbidden},
		{origin: "http://localhost:8787.evil", requestHost: "localhost:8787.evil", want: http.StatusForbidden},
		{origin: "https://localhost:8787", requestHost: "localhost:8787", want: http.StatusForbidden},
		{origin: "http://user@localhost:8787", requestHost: "localhost:8787", want: http.StatusForbidden},
		{origin: "http://localhost:8787/path", requestHost: "localhost:8787", want: http.StatusForbidden},
		{origin: "http://localhost:70000", requestHost: "localhost:70000", want: http.StatusForbidden},
		{origin: "http://localhost:8787?", requestHost: "localhost:8787", want: http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.origin+"@"+tc.requestHost, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://"+tc.requestHost+"/v1/config", nil)
			request.Header.Set("Origin", tc.origin)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("origin %q with Host %q status = %d, want %d", tc.origin, tc.requestHost, response.Code, tc.want)
			}
		})
	}
}

func TestSecurityPolicyKeepsInlineScriptsDisabled(t *testing.T) {
	server := &Server{}
	handler := server.securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	policy := response.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "style-src-attr 'unsafe-inline'") {
		t.Fatal("CSP must explicitly permit the Studio's dynamic style attributes")
	}
	if strings.Contains(policy, "script-src 'self' 'unsafe-inline'") {
		t.Fatal("CSP must not enable inline scripts")
	}
}

func TestGitHubStatusSubrouteIsRegistered(t *testing.T) {
	root := t.TempDir()
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	server := NewServer(NewService(&app.App{Store: store}), "")
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/v1/github/status", nil)
	request.RemoteAddr = "127.0.0.1:4000"
	request.AddCookie(&http.Cookie{Name: "fuzecli_ui", Value: server.uiSession})
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("GET /v1/github/status status = %d, want %d; body: %s", response.Code, http.StatusOK, response.Body.String())
	}
}

func TestAttachmentLimitsAndDeduplication(t *testing.T) {
	root := t.TempDir()
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	svc := NewService(&app.App{Store: store})

	data := bytes.Repeat([]byte("x"), 100<<10)
	if err := os.WriteFile(filepath.Join(root, "large.txt"), data, 0600); err != nil {
		t.Fatal(err)
	}
	attachments, err := svc.ReadAttachments([]string{"large.txt", "large.txt"})
	if err != nil {
		t.Fatalf("attachment read failed: %v", err)
	}
	if len(attachments) != 1 {
		t.Fatalf("expected duplicate attachment to be removed, got %d", len(attachments))
	}
	if attachments[0].SizeBytes != int64(len(data)) {
		t.Fatalf("attachment size = %d, want %d", attachments[0].SizeBytes, len(data))
	}

	tooLarge := bytes.Repeat([]byte("x"), MaxAttachmentBytes+1)
	if err := os.WriteFile(filepath.Join(root, "too-large.txt"), tooLarge, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadAttachments([]string{"too-large.txt"}); err == nil {
		t.Fatal("expected per-file attachment limit error")
	}

	parts := make([]string, 0, 5)
	for i := 0; i < 5; i++ {
		name := fmt.Sprintf("part-%d.txt", i)
		if err := os.WriteFile(filepath.Join(root, name), bytes.Repeat([]byte("y"), 2<<20), 0600); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, name)
	}
	if _, err := svc.ReadAttachments(parts); err == nil {
		t.Fatal("expected total attachment limit error")
	}
}


func TestResolveWorkspaceRootPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "outside")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	server := &Server{roots: []string{root}}
	if _, ok := server.resolveWorkspaceRootPath(filepath.Join(link, "secret.txt")); ok {
		t.Fatal("workspace path resolver accepted a symlink that escapes the workspace")
	}
}

func TestResolveWorkspaceRootPathAllowsNormalNestedFile(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "src")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(nested, "main.go")
	if err := os.WriteFile(file, []byte("package main"), 0600); err != nil {
		t.Fatal(err)
	}
	server := &Server{roots: []string{root}}
	got, ok := server.resolveWorkspaceRootPath(file)
	if !ok {
		t.Fatal("workspace path resolver rejected a normal nested file")
	}
	if !samePath(got, file) {
		t.Fatalf("resolved path = %q, want %q", got, file)
	}
}


func TestRuntimePreviewShutdownIsLocalOnly(t *testing.T) {
	server := &Server{runtimePreview: &runtimePreviewManager{}}
	request := httptest.NewRequest(http.MethodDelete, "http://example.test/v1/preview/runtime", nil)
	request.RemoteAddr = "192.0.2.10:4000"
	response := httptest.NewRecorder()
	server.runtimePreviewHandler(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("remote shutdown status = %d, want %d", response.Code, http.StatusForbidden)
	}

	request = httptest.NewRequest(http.MethodDelete, "http://127.0.0.1/v1/preview/runtime", nil)
	request.RemoteAddr = "127.0.0.1:4000"
	response = httptest.NewRecorder()
	server.runtimePreviewHandler(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("local shutdown status = %d, want %d", response.Code, http.StatusOK)
	}
}


func TestResolveTerminalRootRequiresRegisteredWorkspace(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	server := &Server{roots: []string{root}}
	got, err := server.resolveTerminalRoot(root)
	if err != nil {
		t.Fatalf("registered root rejected: %v", err)
	}
	if !samePath(got, root) {
		t.Fatalf("terminal root = %q, want %q", got, root)
	}
	if _, err := server.resolveTerminalRoot(other); err == nil {
		t.Fatal("unregistered terminal root was accepted")
	}
	if _, err := server.resolveTerminalRoot(filepath.Join(root, "..", filepath.Base(other))); err == nil {
		t.Fatal("path inside a workspace was accepted as a terminal root")
	}
}
