package provider_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/provider"
	"github.com/Enoch7768/fuzecli/internal/provider/anthropic"
	"github.com/Enoch7768/fuzecli/internal/provider/gemini"
	"github.com/Enoch7768/fuzecli/internal/provider/groq"
	"github.com/Enoch7768/fuzecli/internal/provider/llamacpp"
	"github.com/Enoch7768/fuzecli/internal/provider/openai"
)

func TestOpenAISend(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("missing auth")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test","choices":[{"message":{"content":"hello"}}]}`))
	}))
	defer s.Close()
	p := openai.New("secret", s.URL)
	got, err := p.Send(context.Background(), []provider.Message{{Role: "user", Content: "hi"}}, provider.RequestOptions{Model: "test"})
	if err != nil || got.Content != "hello" {
		t.Fatalf("send failed: %#v %v", got, err)
	}
}

func TestGroqUsesOpenAICompatibleEndpoint(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test","choices":[{"message":{"content":"groq"}}]}`))
	}))
	defer s.Close()
	p := groq.New("k", s.URL)
	got, err := p.Send(context.Background(), nil, provider.RequestOptions{Model: "test"})
	if err != nil || got.ProviderName != "groq" {
		t.Fatalf("send failed: %#v %v", got, err)
	}
}

func TestGeminiSend(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "k" {
			t.Fatalf("missing key header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"gemini"}]}}]}`))
	}))
	defer s.Close()
	p := gemini.New("k", s.URL)
	got, err := p.Send(context.Background(), []provider.Message{{Role: "user", Content: "hi"}}, provider.RequestOptions{Model: "model"})
	if err != nil || got.Content != "gemini" {
		t.Fatalf("send failed: %#v %v", got, err)
	}
}

func TestAnthropicSend(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "k" {
			t.Fatalf("missing key header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test","content":[{"type":"text","text":"anthropic"}]}`))
	}))
	defer s.Close()
	p := anthropic.New("k", s.URL)
	got, err := p.Send(context.Background(), []provider.Message{{Role: "user", Content: "hi"}}, provider.RequestOptions{Model: "test"})
	if err != nil || got.Content != "anthropic" {
		t.Fatalf("send failed: %#v %v", got, err)
	}
}

func TestLlamaCppSend(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"local","choices":[{"message":{"content":"local"}}]}`))
	}))
	defer s.Close()
	p := llamacpp.New(s.URL)
	got, err := p.Send(context.Background(), nil, provider.RequestOptions{Model: "local"})
	if err != nil || got.Content != "local" {
		t.Fatalf("send failed: %#v %v", got, err)
	}
}

func TestRateLimitClassification(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer s.Close()
	p := openai.New("k", s.URL)
	_, err := p.Send(context.Background(), nil, provider.RequestOptions{Model: "test"})
	if !isRateLimited(err) {
		t.Fatalf("expected typed rate limit, got %v", err)
	}
}
func isRateLimited(err error) bool { return errors.Is(err, provider.ErrRateLimited) }

func TestLlamaCppSendsConfiguredBearerToken(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer remote-token" {
			t.Errorf("authorization = %q, want configured bearer token", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"remote","choices":[{"message":{"content":"authenticated"}}]}`))
	}))
	defer s.Close()
	p := llamacpp.NewWithAPIKey("remote-token", s.URL)
	got, err := p.Send(context.Background(), nil, provider.RequestOptions{Model: "remote"})
	if err != nil || got.Content != "authenticated" {
		t.Fatalf("authenticated remote send failed: %#v %v", got, err)
	}
}


func TestOpenAIRegistryContinuesTokenLimitedCompletion(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		content, reason := "The first response looks complete.", "length"
		if calls > 1 {
			content, reason = " The continuation is complete.", "stop"
		}
		_, _ = fmt.Fprintf(w, `{"model":"test","choices":[{"message":{"content":%q},"finish_reason":%q}]}`, content, reason)
	}))
	defer server.Close()

	p := openai.New("secret", server.URL)
	registry := provider.NewRegistry([]string{"openai"}, map[string]string{"openai": "test"}, p)
	response, err := registry.Send(context.Background(), "openai", []provider.Message{{Role: "user", Content: "write a file"}}, provider.RequestOptions{Model: "test", MaxTokens: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("provider calls = %d, want 2", calls)
	}
	if response.Content != "The first response looks complete. The continuation is complete." {
		t.Fatalf("response = %q", response.Content)
	}
}

func TestOpenAIStreamContinuesTokenLimitedCompletion(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		content, reason := "The first response looks complete.", "length"
		if calls > 1 {
			content, reason = " The continuation is complete.", "stop"
		}
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":%q}]}\n\n", content, reason)
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	p := openai.New("secret", server.URL)
	registry := provider.NewRegistry([]string{"openai"}, map[string]string{"openai": "test"}, p)
	stream, err := registry.Stream(context.Background(), "openai", []provider.Message{{Role: "user", Content: "write a file"}}, provider.RequestOptions{Model: "test", MaxTokens: 1000})
	if err != nil {
		t.Fatal(err)
	}
	var content string
	var done bool
	for chunk := range stream {
		if chunk.Error != nil { t.Fatal(chunk.Error) }
		content += chunk.Delta
		done = done || chunk.Done
	}
	if calls != 2 {
		t.Fatalf("provider stream calls = %d, want 2", calls)
	}
	if !done || content != "The first response looks complete. The continuation is complete." {
		t.Fatalf("stream content=%q done=%t", content, done)
	}
}
