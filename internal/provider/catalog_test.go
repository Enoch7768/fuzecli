package provider_test

import (
	"testing"

	"github.com/Enoch7768/fuzecli/internal/config"
	"github.com/Enoch7768/fuzecli/internal/provider"
	"github.com/Enoch7768/fuzecli/internal/providerfactory"
)

func TestCompatibleCatalogHasAtLeastFiftyProviders(t *testing.T) {
	if len(provider.CompatibleProviderNames()) < 50 {
		t.Fatalf("expected at least 50 compatible providers, got %d", len(provider.CompatibleProviderNames()))
	}
}

func TestAzureOpenAIIsRemovedFromCatalog(t *testing.T) {
	for _, name := range provider.CompatibleProviderNames() {
		if name == "azure-openai" {
			t.Fatal("azure-openai must not be present in the compatible provider catalog")
		}
	}
}

func TestDynamicCompatibleProviderRegistration(t *testing.T) {
	c := config.Default()
	providers := providerfactory.New(c)
	if len(providers) < 50 {
		t.Fatalf("expected at least 50 provider implementations, got %d", len(providers))
	}

	r := provider.NewRegistry(nil, map[string]string{"openrouter": "test-model"}, providers...)
	p, err := r.Get("openrouter")
	if err != nil {
		t.Fatalf("Get(openrouter): %v", err)
	}
	if p.Name() != "openrouter" {
		t.Fatalf("expected provider name openrouter, got %s", p.Name())
	}
}

func TestCatalogExposesDefaultLocalEndpoints(t *testing.T) {
	cases := map[string]string{
		"ollama": "http://127.0.0.1:11434/v1",
		"vllm": "http://127.0.0.1:8000/v1",
		"text-generation-inference": "http://127.0.0.1:8080/v1",
		"lmstudio": "http://127.0.0.1:1234/v1",
		"jan": "http://127.0.0.1:1337/v1",
		"litellm": "http://127.0.0.1:4000/v1",
	}
	for name, want := range cases {
		if got := provider.DefaultBaseURL(name); got != want {
			t.Errorf("%s default URL = %q, want %q", name, got, want)
		}
	}
}
