package providerfactory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/config"
)

func TestFactoryRegistersCompatibleProviders(t *testing.T) {
	providers := New(config.Default())
	seen := map[string]bool{}
	for _, p := range providers {
		seen[p.Name()] = true
	}
	for _, name := range []string{"openrouter", "together", "fireworks", "inference-net", "custom-1", "custom-2", "custom-3"} {
		if !seen[name] {
			t.Fatalf("provider factory did not register %q", name)
		}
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
