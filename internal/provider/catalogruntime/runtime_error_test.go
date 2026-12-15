package catalogruntime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/provider"
)

func TestHTTPErrorClassification(t *testing.T) {
	tests := []struct {
		status int
		kind provider.ErrorKind
	}{
		{http.StatusUnauthorized, provider.ErrorUnauthorized},
		{http.StatusPaymentRequired, provider.ErrorQuotaExceeded},
		{http.StatusForbidden, provider.ErrorUnauthorized},
		{http.StatusNotFound, provider.ErrorModelNotFound},
		{http.StatusTooManyRequests, provider.ErrorRateLimited},
		{http.StatusRequestTimeout, provider.ErrorRateLimited},
		{http.StatusConflict, provider.ErrorOverloaded},
		{http.StatusUnprocessableEntity, provider.ErrorBadRequest},
		{http.StatusBadRequest, provider.ErrorBadRequest},
		{http.StatusInternalServerError, provider.ErrorProviderUnavailable},
		{http.StatusBadGateway, provider.ErrorProviderUnavailable},
		{http.StatusServiceUnavailable, provider.ErrorProviderUnavailable},
	}
	for _, test := range tests {
		err := classifyHTTPError("test", test.status, http.Header{"Retry-After": []string{"7"}}, []byte("provider error"))
		if err.Kind != test.kind {
			t.Fatalf("status %d: kind = %q, want %q", test.status, err.Kind, test.kind)
		}
		if err.RetryAfter != 7 {
			t.Fatalf("status %d: retry-after = %d, want 7", test.status, err.RetryAfter)
		}
	}
}

func TestHTTPErrorClassificationRecognizesQuotaAndBillingMessages(t *testing.T) {
	for _, body := range []string{`{"error":{"code":"insufficient_quota"}}`, "Your quota has been exceeded", "Billing hard limit reached"} {
		err := classifyHTTPError("test", http.StatusBadRequest, http.Header{}, []byte(body))
		if err.Kind != provider.ErrorQuotaExceeded {
			t.Fatalf("body %q: kind = %q, want quota_exceeded", body, err.Kind)
		}
		if !errors.Is(provider.ClassifyError(err), provider.ErrQuotaExceeded) {
			t.Fatalf("body %q: classified error should match ErrQuotaExceeded", body)
		}
	}
}

func TestListModelsFiltersUnsafeAndDuplicateIDs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"default"},{"id":"auto"},{"id":" real-model "},{"id":"real-model"},{"id":""}]}`))
	}))
	defer server.Close()

	p := New("test", "", server.URL, "", 10000, 1000, 500)
	models, err := p.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0] != "real-model" {
		t.Fatalf("models = %#v, want [real-model]", models)
	}
}

func TestCatalogRuntimeProviderArchitectureHooks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a"},{"id":"model-b"}]}`))
	}))
	defer server.Close()

	p := New("catalog-test", "", server.URL, "", 10000, 1000, 500)
	health, err := p.(provider.HealthChecker).Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !health.Healthy || health.ModelCount != 2 || health.Provider != "catalog-test" {
		t.Fatalf("unexpected health result: %#v", health)
	}

	estimate, err := p.(provider.RequestEstimator).Estimate([]provider.Message{{Role: "user", Content: "hello world"}}, provider.RequestOptions{MaxTokens: 400})
	if err != nil {
		t.Fatal(err)
	}
	if !estimate.Estimated || estimate.InputTokens <= 0 || estimate.MaxOutputTokens != 400 || estimate.Method != "provider capability profile" {
		t.Fatalf("unexpected estimate: %#v", estimate)
	}

	normalized := p.(provider.ErrorNormalizer).NormalizeError(&provider.ProviderError{Kind: provider.ErrorRateLimited, Provider: "catalog-test", Message: "slow down"})
	if !errors.Is(normalized, provider.ErrRateLimited) {
		t.Fatalf("provider error was not normalized: %v", normalized)
	}
}
