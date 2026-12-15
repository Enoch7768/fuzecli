package provider

import (
	"context"
	"errors"
	"testing"
)

type conformanceProvider struct {
	name string
}

func (p conformanceProvider) Name() string {
	return p.name
}

func (p conformanceProvider) Send(ctx context.Context, messages []Message, opts RequestOptions) (*Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Response{
		Content:      "ok",
		Model:        opts.Model,
		ProviderName: p.name,
		Usage:        Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
	}, nil
}

func (p conformanceProvider) Stream(ctx context.Context, messages []Message, opts RequestOptions) (<-chan StreamChunk, error) {
	out := make(chan StreamChunk, 2)
	go func() {
		defer close(out)
		select {
		case out <- StreamChunk{Delta: "ok"}:
		case <-ctx.Done():
			out <- StreamChunk{Error: ctx.Err()}
			return
		}
		out <- StreamChunk{Done: true}
	}()
	return out, nil
}

func (p conformanceProvider) ListModels(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []string{"test-model"}, nil
}

func TestProviderConformance(t *testing.T) {
	ctx := context.Background()
	p := conformanceProvider{name: "test"}

	if p.Name() == "" {
		t.Fatal("provider name must not be empty")
	}

	response, err := p.Send(ctx, []Message{{Role: "user", Content: "hello"}}, RequestOptions{Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	if response == nil || response.Content == "" {
		t.Fatal("provider returned an empty response")
	}
	if response.ProviderName != p.Name() {
		t.Fatalf("provider name = %q, want %q", response.ProviderName, p.Name())
	}

	stream, err := p.Stream(ctx, []Message{{Role: "user", Content: "hello"}}, RequestOptions{Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	var delta string
	done := false
	for chunk := range stream {
		if chunk.Error != nil {
			t.Fatal(chunk.Error)
		}
		delta += chunk.Delta
		done = done || chunk.Done
	}
	if delta == "" || !done {
		t.Fatalf("stream contract failed: delta=%q done=%v", delta, done)
	}

	models, err := p.ListModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) == 0 || models[0] == "" {
		t.Fatal("ListModels must return at least one non-empty model")
	}
}

func TestProviderErrorClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{
			name: "rate limit",
			err:  &ProviderError{Kind: ErrorRateLimited, Provider: "test", Message: "slow down"},
			want: ErrRateLimited,
		},
		{
			name: "unauthorized",
			err:  &ProviderError{Kind: ErrorUnauthorized, Provider: "test", Message: "invalid key"},
			want: ErrUnauthorized,
		},
		{
			name: "unavailable",
			err:  &ProviderError{Kind: ErrorOverloaded, Provider: "test", Message: "busy"},
			want: ErrProviderUnavailable,
		},
		{
			name: "request too large",
			err:  &ProviderError{Kind: ErrorBadRequest, Provider: "test", Message: "too large", Err: ErrRequestTooLarge},
			want: ErrRequestTooLarge,
		},
		{
			name: "model missing",
			err:  &ProviderError{Kind: ErrorModelNotFound, Provider: "test", Message: "missing"},
			want: ErrModelNotFound,
		},
		{
			name: "quota exceeded",
			err:  &ProviderError{Kind: ErrorQuotaExceeded, Provider: "test", Message: "quota exceeded"},
			want: ErrQuotaExceeded,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !errors.Is(tc.err, tc.want) {
				t.Fatalf("errors.Is(%v, %v) = false", tc.err, tc.want)
			}
		})
	}
}

func TestRegistryUsesProviderContract(t *testing.T) {
	p := conformanceProvider{name: "llamacpp"}
	registry := NewRegistry([]string{"llamacpp"}, map[string]string{"llamacpp": "test-model"}, p)

	response, err := registry.Send(context.Background(), "llamacpp", []Message{{Role: "user", Content: "hello"}}, RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if response.ProviderName != "llamacpp" || response.Model != "test-model" {
		t.Fatalf("response metadata = %#v", response)
	}

	stream, err := registry.Stream(context.Background(), "llamacpp", []Message{{Role: "user", Content: "hello"}}, RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	var done bool
	for chunk := range stream {
		if chunk.Error != nil {
			t.Fatal(chunk.Error)
		}
		got += chunk.Delta
		done = done || chunk.Done
	}
	if got != "ok" || !done {
		t.Fatalf("registry stream = %q done=%v", got, done)
	}
}

func TestProviderConformanceCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := conformanceProvider{name: "test"}
	if _, err := p.Send(ctx, []Message{{Role: "user", Content: "hello"}}, RequestOptions{Model: "test-model"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Send cancellation error = %v", err)
	}
	if _, err := p.ListModels(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("ListModels cancellation error = %v", err)
	}
}

type extendedConformanceProvider struct {
	conformanceProvider
}

func (p extendedConformanceProvider) Health(ctx context.Context) (HealthStatus, error) {
	if err := ctx.Err(); err != nil {
		return HealthStatus{}, err
	}
	return HealthStatus{Provider: p.name, Healthy: true, ModelCount: 1, Message: "test health"}, nil
}

func (p extendedConformanceProvider) Estimate(messages []Message, opts RequestOptions) (RequestEstimate, error) {
	return RequestEstimate{InputTokens: 12, MaxOutputTokens: opts.MaxTokens, TotalTokens: 12 + opts.MaxTokens, Estimated: false, Method: "provider"}, nil
}

func (p extendedConformanceProvider) NormalizeError(err error) error {
	return &ProviderError{Kind: ErrorQuotaExceeded, Provider: p.name, Message: "normalized provider error", Err: err}
}

func TestRegistryOptionalProviderCapabilities(t *testing.T) {
	p := extendedConformanceProvider{conformanceProvider{name: "extended"}}
	registry := NewRegistry(nil, nil, p)

	health, err := registry.Health(context.Background(), p.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !health.Healthy || health.Provider != p.Name() || health.ModelCount != 1 {
		t.Fatalf("unexpected health result: %#v", health)
	}

	estimate, err := registry.Estimate(p.Name(), []Message{{Role: "user", Content: "hello"}}, RequestOptions{MaxTokens: 64})
	if err != nil {
		t.Fatal(err)
	}
	if estimate.InputTokens != 12 || estimate.MaxOutputTokens != 64 || estimate.TotalTokens != 76 || estimate.Method != "provider" {
		t.Fatalf("unexpected provider estimate: %#v", estimate)
	}

	normalized := registry.NormalizeError(p.Name(), errors.New("raw provider failure"))
	if !errors.Is(normalized, ErrQuotaExceeded) {
		t.Fatalf("provider error was not normalized: %v", normalized)
	}
}

func TestRegistryFallbackHealthAndEstimate(t *testing.T) {
	p := conformanceProvider{name: "basic"}
	registry := NewRegistry(nil, nil, p)

	health, err := registry.Health(context.Background(), p.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !health.Healthy || health.ModelCount != 1 {
		t.Fatalf("unexpected fallback health result: %#v", health)
	}

	estimate, err := registry.Estimate(p.Name(), []Message{{Role: "user", Content: "hello world"}}, RequestOptions{MaxTokens: 20})
	if err != nil {
		t.Fatal(err)
	}
	if !estimate.Estimated || estimate.InputTokens <= 0 || estimate.TotalTokens != estimate.InputTokens+20 {
		t.Fatalf("unexpected fallback estimate: %#v", estimate)
	}
}

func TestRegistryStreamEventsEmitsNormalizedLifecycle(t *testing.T) {
	p := conformanceProvider{name: "llamacpp"}
	registry := NewRegistry(nil, nil, p)
	events, err := registry.StreamEvents(context.Background(), p.Name(), []Message{{Role: "user", Content: "hello"}}, RequestOptions{Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	var got []StreamEventType
	var content string
	for event := range events {
		got = append(got, event.Type)
		content += event.Delta
		if event.RequestID == "" || event.Provider != p.Name() || event.Model != "test-model" || event.Time.IsZero() {
			t.Fatalf("stream event is missing request metadata: %#v", event)
		}
		if event.Error != nil {
			t.Fatal(event.Error)
		}
	}
	want := []StreamEventType{EventMessageStart, EventContentDelta, EventUsage, EventMessageDone}
	if len(got) != len(want) {
		t.Fatalf("event sequence = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event sequence = %#v, want %#v", got, want)
		}
	}
	if content != "ok" {
		t.Fatalf("stream content = %q, want ok", content)
	}
}

type modelProfileConformanceProvider struct {
	conformanceProvider
}

func (p modelProfileConformanceProvider) ModelCapabilities(ctx context.Context, model string) (Capabilities, error) {
	if err := ctx.Err(); err != nil {
		return Capabilities{}, err
	}
	if model == "text-only" {
		return Capabilities{Streaming: true, StructuredJSON: false, ListModels: true, MaxInputChars: 1000, MaxOutputTokens: 100}, nil
	}
	return Capabilities{Streaming: true, StructuredJSON: true, ListModels: true, MaxInputChars: 2000, MaxOutputTokens: 200}, nil
}

func TestRegistryUsesModelSpecificCapabilityProfiles(t *testing.T) {
	p := modelProfileConformanceProvider{conformanceProvider{name: "profiled"}}
	registry := NewRegistry(nil, map[string]string{"profiled": "json-model"}, p)

	textCapabilities, err := registry.ModelCapabilities(context.Background(), p.Name(), "text-only")
	if err != nil {
		t.Fatal(err)
	}
	if textCapabilities.StructuredJSON || textCapabilities.MaxOutputTokens != 100 {
		t.Fatalf("unexpected text-only profile: %#v", textCapabilities)
	}

	jsonCapabilities, err := registry.ModelCapabilities(context.Background(), p.Name(), "json-model")
	if err != nil {
		t.Fatal(err)
	}
	if !jsonCapabilities.StructuredJSON || jsonCapabilities.MaxOutputTokens != 200 {
		t.Fatalf("unexpected JSON model profile: %#v", jsonCapabilities)
	}

	_, err = registry.Send(context.Background(), p.Name(), []Message{{Role: "user", Content: "return JSON"}}, RequestOptions{Model: "text-only", JSONMode: true})
	if err == nil {
		t.Fatal("expected JSON request to be rejected for text-only model")
	}
}

type failingStreamConformanceProvider struct {
	conformanceProvider
}

func (p failingStreamConformanceProvider) Stream(ctx context.Context, messages []Message, opts RequestOptions) (<-chan StreamChunk, error) {
	out := make(chan StreamChunk, 1)
	out <- StreamChunk{Error: &ProviderError{Kind: ErrorUnauthorized, Provider: p.name, Message: "invalid provider credential"}}
	close(out)
	return out, nil
}

func TestRegistryStreamEventsSurfacesNormalizedErrors(t *testing.T) {
	p := failingStreamConformanceProvider{conformanceProvider{name: "llamacpp"}}
	registry := NewRegistry(nil, nil, p)
	events, err := registry.StreamEvents(context.Background(), p.Name(), []Message{{Role: "user", Content: "hello"}}, RequestOptions{Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	var got []StreamEventType
	var streamErr error
	for event := range events {
		got = append(got, event.Type)
		if event.Error != nil {
			streamErr = event.Error
		}
	}
	if len(got) != 2 || got[0] != EventMessageStart || got[1] != EventStreamError {
		t.Fatalf("error event sequence = %#v", got)
	}
	if !errors.Is(streamErr, ErrUnauthorized) {
		t.Fatalf("stream error was not normalized: %v", streamErr)
	}
}
