package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRequestLimiterEnforcesWindow(t *testing.T) {
	l := newRequestLimiter()
	if !l.allow("client", 2, time.Minute) {
		t.Fatal("first request should be allowed")
	}
	if !l.allow("client", 2, time.Minute) {
		t.Fatal("second request should be allowed")
	}
	if l.allow("client", 2, time.Minute) {
		t.Fatal("third request should be rejected")
	}
}

func TestRequestLimitForPath(t *testing.T) {
	if got, _ := requestLimitForPath("/v1/chat", "POST"); got != 12 {
		t.Fatalf("chat limit = %d, want 12", got)
	}
	if got, _ := requestLimitForPath("/v1/upload", "POST"); got != 20 {
		t.Fatalf("upload limit = %d, want 20", got)
	}
	if got, _ := requestLimitForPath("/v1/file", "POST"); got != 60 {
		t.Fatalf("file limit = %d, want 60", got)
	}
}

func TestRequestClientKeyUsesRemoteHost(t *testing.T) {
	r := httptest.NewRequest("GET", "http://127.0.0.1/", nil)
	r.RemoteAddr = "127.0.0.1:8787"
	if got := requestClientKey(r); got != "127.0.0.1" {
		t.Fatalf("client key = %q, want 127.0.0.1", got)
	}
}


func TestUnauthorizedRequestsAreRateLimited(t *testing.T) {
	server := &Server{limiter: newRequestLimiter()}
	handler := server.Handler()
	for i := 0; i < 120; i++ {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8787/v1/history", nil)
		req.RemoteAddr = "192.0.2.10:12345"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != 401 {
			t.Fatalf("request %d status = %d, want 401 before limit", i+1, response.Code)
		}
	}
	req := httptest.NewRequest("GET", "http://127.0.0.1:8787/v1/history", nil)
	req.RemoteAddr = "192.0.2.10:12345"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != 429 {
		t.Fatalf("request 121 status = %d, want 429", response.Code)
	}
}

func TestStaticAssetsDoNotConsumeAPIRateLimit(t *testing.T) {
	server := &Server{limiter: newRequestLimiter()}
	handler := server.rateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for i := 0; i < 130; i++ {
		req := httptest.NewRequest("GET", "http://127.0.0.1/assets/app.js", nil)
		req.RemoteAddr = "192.0.2.11:12345"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusNoContent {
			t.Fatalf("static request %d status = %d, want 204", i+1, response.Code)
		}
	}
}
