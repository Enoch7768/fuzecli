package providerfactory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/config"\n\t"github.com/Enoch7768/fuzecli/internal/provider"
)

func TestFactoryRegistersEveryCatalogAndNativeProviderExactlyOnce(t *testing.T) {
	providers := New(config.Default())
	seen := make(map[string]bool, len(providers))
	for _, p := range providers {
		if p == nil {
			t.Fatal("provider factory returned a nil provider")
		}
		if seen[p.Name()] {
			t.Fatalf("provider factory registered %q more than once", p.Name())
		}
		seen[p.Name()] = true
	}
	for _, name := range []string{"openai", "gemini", "groq", "anthropic", "llamacpp"} {
		if !seen[name] {
			t.Fatalf("provider factory did not register native provider %q", name)
		}
	}
	for _, name := range provider.CompatibleProviderNames() {
		if !seen[name] {
			t.Fatalf("provider factory did not register catalog provider %q", name)
		}
	}
	if len(seen) != len(provider.CompatibleProviderNames())+5 {
		t.Fatalf("registered %d providers; want %d", len(seen), len(provider.CompatibleProviderNames())+5)
	}
	if seen["azure-openai"] {
		t.Fatal("provider factory must not register azure-openai")
	}
}

func TestFactoryReadsHyphenatedProviderConfigKeys(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer provider-secret" {
			t.Errorf("authorization = %q, want configured provider key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]string{"id": "configured-model"}}})
	}))
	defer server.Close()

	c := config.Default()
	for _, name := range []string{"text-generation-inference", "openai-compatible", "custom-1"} {
		c.Providers[name] = config.ProviderConfig{APIKey: "provider-secret", BaseURL: server.URL}
	}
	for _, name := range []string{"text-generation-inference", "openai-compatible", "custom-1"} {
		var selected interface{ Name() string; ListModels(context.Context) ([]string, error) }
		for _, candidate := range New(c) {
			if candidate.Name() == name {
				selected = candidate
				break
			}
		}
		if selected == nil {
			t.Fatalf("provider %q was not registered", name)
		}
		models, err := selected.ListModels(context.Background())
		if err != nil {
			t.Fatalf("%s ListModels: %v", name, err)
		}
		if len(models) != 1 || models[0] != "configured-model" {
			t.Fatalf("%s models = %#v", name, models)
		}
	}
}
