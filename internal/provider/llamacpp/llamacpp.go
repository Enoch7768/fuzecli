package llamacpp

import (
	"context"
	"github.com/Enoch7768/fuzecli/internal/provider"
	"github.com/Enoch7768/fuzecli/internal/provider/openai"
	"strings"
)

type Provider struct{ inner *openai.Provider }

func New(baseURL string) *Provider {
	return NewWithAPIKey("", baseURL)
}

func NewWithAPIKey(apiKey, baseURL string) *Provider {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	// Configurations may already include /v1. Appending it unconditionally
	// creates /v1/v1/chat/completions, which most local inference servers reject
	// with a misleading 404.
	if !strings.HasSuffix(baseURL, "/v1") {
		baseURL += "/v1"
	}
	return &Provider{inner: openai.New(apiKey, baseURL)}
}
func (p *Provider) Name() string { return "llamacpp" }
func (p *Provider) Send(ctx context.Context, m []provider.Message, o provider.RequestOptions) (*provider.Response, error) {
	r, e := p.inner.Send(ctx, m, o)
	if r != nil {
		r.ProviderName = p.Name()
	}
	return r, e
}
func (p *Provider) Stream(ctx context.Context, m []provider.Message, o provider.RequestOptions) (<-chan provider.StreamChunk, error) {
	return p.inner.Stream(ctx, m, o)
}
func (p *Provider) ListModels(ctx context.Context) ([]string, error) { return p.inner.ListModels(ctx) }
