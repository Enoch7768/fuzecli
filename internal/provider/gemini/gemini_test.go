package gemini

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/provider"
)

func TestConvertKeepsUserContent(t *testing.T) {
	contents, system := convert([]provider.Message{
		{Role: "system", Content: "system instructions"},
		{Role: "user", Content: "hello"},
	})
	if system == nil {
		t.Fatal("expected system instruction")
	}
	if len(contents) != 1 {
		t.Fatalf("expected one content entry, got %d", len(contents))
	}
	if contents[0].Role != "user" || len(contents[0].Parts) != 1 || contents[0].Parts[0].Text != "hello" {
		t.Fatal("user content was not converted correctly")
	}
}

func TestConvertNeverReturnsEmptyContents(t *testing.T) {
	contents, _ := convert([]provider.Message{
		{Role: "system", Content: "system instructions"},
		{Role: "user", Content: ""},
	})
	if len(contents) == 0 {
		t.Fatal("expected a non-empty Gemini contents payload")
	}
	if len(contents[0].Parts) == 0 || contents[0].Parts[0].Text == "" {
		t.Fatal("expected non-empty fallback user content")
	}
}

func TestStreamRequiresGeminiFinishReason(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		wantError bool
	}{
		{name: "complete", body: "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hello\"}]},\"finishReason\":\"STOP\"}]}\n\n"},
		{name: "truncated", body: "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"partial\"}]}}]}\n\n", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			p := New("test-key", server.URL)
			p.HTTPClient = server.Client()
			stream, err := p.Stream(context.Background(), []provider.Message{{Role: "user", Content: "hello"}}, provider.RequestOptions{Model: "test-model", MaxTokens: 100})
			if err != nil {
				t.Fatal(err)
			}
			var content string
			var streamErr error
			var done bool
			for chunk := range stream {
				content += chunk.Delta
				if chunk.Error != nil { streamErr = chunk.Error }
				done = done || chunk.Done
			}
			if tc.wantError && streamErr == nil {
				t.Fatal("expected incomplete Gemini stream error")
			}
			if !tc.wantError && (!done || streamErr != nil || content != "hello") {
				t.Fatalf("complete stream content=%q done=%t err=%v", content, done, streamErr)
			}
		})
	}
}
