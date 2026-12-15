package catalogruntime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/provider"
)

func TestStreamConsumesSSEChunks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("test server does not support flushing")
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello \"}}]}\n\n"))
		flusher.Flush()
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"world\"}}]}\n\n"))
		flusher.Flush()
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		flusher.Flush()
	}))
	defer server.Close()

	p := New("test", "", server.URL, "", 10000, 1000, 500)
	stream, err := p.Stream(context.Background(), []provider.Message{{Role: "user", Content: "hi"}}, provider.RequestOptions{Model: "test"})
	if err != nil {
		t.Fatal(err)
	}

	var content string
	var done bool
	for chunk := range stream {
		if chunk.Error != nil {
			t.Fatal(chunk.Error)
		}
		content += chunk.Delta
		done = done || chunk.Done
	}
	if content != "hello world" {
		t.Fatalf("content = %q", content)
	}
	if !done {
		t.Fatal("expected stream completion")
	}
}

func TestReadLimitedBodyRejectsOversizedResponse(t *testing.T) {
	body, err := readLimitedBody(strings.NewReader("12345"), 4)
	if err == nil {
		t.Fatal("expected oversized body to be rejected")
	}
	if body != nil {
		t.Fatalf("body should be nil on limit failure, got %q", body)
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReadLimitedBodyAcceptsBodyAtLimit(t *testing.T) {
	body, err := readLimitedBody(strings.NewReader("1234"), 4)
	if err != nil {
		t.Fatalf("body at the limit should be accepted: %v", err)
	}
	if string(body) != "1234" {
		t.Fatalf("body = %q", body)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("simulated body read failure")
}

func TestReadLimitedBodyPropagatesReadErrors(t *testing.T) {
	_, err := readLimitedBody(failingReader{}, 16)
	if err == nil || !strings.Contains(err.Error(), "simulated body read failure") {
		t.Fatalf("expected underlying read error, got %v", err)
	}
}

func TestReadLimitedBodyAllowsEmptyBody(t *testing.T) {
	body, err := readLimitedBody(io.LimitReader(strings.NewReader(""), 1), 0)
	if err != nil {
		t.Fatalf("empty body should be accepted: %v", err)
	}
	if len(body) != 0 {
		t.Fatalf("expected empty body, got %q", body)
	}
}

func TestStreamRejectsMissingDoneMarker(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
	}))
	defer server.Close()

	p := New("test", "", server.URL, "", 10000, 1000, 500)
	stream, err := p.Stream(context.Background(), []provider.Message{{Role: "user", Content: "hi"}}, provider.RequestOptions{Model: "test"})
	if err != nil {
		t.Fatal(err)
	}
	var content string
	var streamErr error
	for chunk := range stream {
		content += chunk.Delta
		if chunk.Error != nil {
			streamErr = chunk.Error
		}
	}
	if content != "partial" {
		t.Fatalf("content = %q, want partial", content)
	}
	if streamErr == nil || !strings.Contains(streamErr.Error(), "completion marker") {
		t.Fatalf("expected missing completion marker error, got %v", streamErr)
	}
}

func TestJSONModeWithoutSchemaUsesJSONObject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		format, ok := request["response_format"].(map[string]any)
		if !ok || format["type"] != "json_object" {
			t.Errorf("response_format = %#v, want json_object", request["response_format"])
		}
		if _, exists := format["json_schema"]; exists {
			t.Error("request unexpectedly contains a JSON schema")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test","choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer server.Close()

	p := New("test", "", server.URL, "", 10000, 1000, 500)
	if _, err := p.Send(context.Background(), []provider.Message{{Role: "user", Content: "return json"}}, provider.RequestOptions{Model: "test", JSONMode: true}); err != nil {
		t.Fatal(err)
	}
}

func TestLocalProviderUsesCatalogBudgets(t *testing.T) {
	p := New("ollama", "", "", "OLLAMA_API_KEY", 10000, 2200, 1800)
	caps := provider.CapabilitiesOf(p)
	if caps.MaxInputChars != 240000 || caps.MaxOutputTokens != 32768 || caps.JSONOutputTokens != 32768 {
		t.Fatalf("ollama capabilities = %+v, want catalog context and output budgets", caps)
	}
}
