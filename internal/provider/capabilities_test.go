package provider

import (
	"context"
	"testing"
)

type capabilityTestProvider struct{}

func (capabilityTestProvider) Name() string { return "capability-test" }
func (capabilityTestProvider) Send(context.Context, []Message, RequestOptions) (*Response, error) {
	return &Response{Content: "ok"}, nil
}
func (capabilityTestProvider) Stream(context.Context, []Message, RequestOptions) (<-chan StreamChunk, error) {
	ch := make(chan StreamChunk, 1)
	ch <- StreamChunk{Done: true}
	close(ch)
	return ch, nil
}
func (capabilityTestProvider) ListModels(context.Context) ([]string, error) {
	return []string{"test"}, nil
}
func (capabilityTestProvider) Capabilities() Capabilities {
	return Capabilities{
		Streaming: true,
		StructuredJSON: true,
		ListModels: true,
		ToolCalling: true,
		Vision: true,
		MaxInputChars: 20000,
		MaxOutputTokens: 8000,
		JSONOutputTokens: 4000,
	}
}

func TestCapabilitiesOf(t *testing.T) {
	p := capabilityTestProvider{}
	got := CapabilitiesOf(p)
	if !got.Streaming || !got.StructuredJSON || !got.StructuredOutput || !got.ListModels || !got.ModelListing || !got.ToolCalling || !got.Tools || !got.Vision {
		t.Fatalf("capabilities = %#v", got)
	}
	if got.MaxInputChars != 20000 || got.MaxOutputTokens != 8000 || got.JSONOutputTokens != 4000 {
		t.Fatalf("limits = %#v", got)
	}
}

func TestCapabilitiesOfLegacyProvider(t *testing.T) {
	p := conformanceProvider{name: "legacy"}
	got := CapabilitiesOf(p)
	if !got.Streaming || !got.StructuredOutput || !got.ListModels || !got.ModelListing {
		t.Fatalf("legacy baseline defaults = %#v", got)
	}
	if got.JSONSchema || got.Tools || got.Vision || got.Audio || got.Reasoning || got.Embeddings || got.PromptCaching || got.ContextCaching || got.ParallelToolCalls {
		t.Fatalf("legacy provider advertised advanced capabilities without a profile: %#v", got)
	}
}

func TestSupportsRequest(t *testing.T) {
	if !SupportsRequest(Capabilities{StructuredJSON: true}, RequestOptions{JSONMode: true}) {
		t.Fatal("structured JSON should be supported")
	}
	if SupportsRequest(Capabilities{StructuredJSON: false}, RequestOptions{JSONMode: true}) {
		t.Fatal("structured JSON should be rejected")
	}
	if !SupportsRequest(Capabilities{}, RequestOptions{}) {
		t.Fatal("ordinary request should be supported")
	}
}

func TestNativeProviderCapabilityProfiles(t *testing.T) {
	for _, name := range []string{"gemini", "openai", "groq", "llamacpp"} {
		capabilities := CapabilitiesOf(conformanceProvider{name: name})
		if !capabilities.Streaming || !capabilities.StructuredOutput || !capabilities.JSONSchema || !capabilities.ModelListing {
			t.Fatalf("%s profile is missing wired capabilities: %#v", name, capabilities)
		}
		if capabilities.Tools || capabilities.Vision || capabilities.Audio || capabilities.Reasoning || capabilities.Embeddings || capabilities.PromptCaching || capabilities.ContextCaching || capabilities.ParallelToolCalls {
			t.Fatalf("%s advertised a feature not represented by the current request contract: %#v", name, capabilities)
		}
	}
	anthropic := CapabilitiesOf(conformanceProvider{name: "anthropic"})
	if anthropic.StructuredOutput || anthropic.JSONSchema || anthropic.Tools || anthropic.Vision || anthropic.Audio || anthropic.Embeddings {
		t.Fatalf("Anthropic profile advertised unsupported request features: %#v", anthropic)
	}
}

func TestUnknownProviderCapabilitiesAreConservative(t *testing.T) {
	capabilities := CapabilitiesOf(conformanceProvider{name: "unknown-custom-provider"})
	if !capabilities.Streaming || !capabilities.StructuredOutput || !capabilities.ModelListing {
		t.Fatalf("unknown legacy provider is missing compatibility baseline: %#v", capabilities)
	}
	if capabilities.JSONSchema || capabilities.Tools || capabilities.Vision || capabilities.Audio || capabilities.Reasoning || capabilities.Embeddings || capabilities.PromptCaching || capabilities.ContextCaching || capabilities.ParallelToolCalls {
		t.Fatalf("unknown provider advertised unverified advanced capabilities: %#v", capabilities)
	}
}

func TestSupportsRequestAllowsSchemaCompatibilityFallback(t *testing.T) {
	capabilities := Capabilities{StructuredOutput: true, JSONSchema: false}
	opts := RequestOptions{JSONMode: true, JSONSchema: map[string]any{"type": "object"}}
	if !SupportsRequest(capabilities, opts) {
		t.Fatal("structured JSON request should be allowed so provider compatibility fallback can run")
	}
	opts.RequireJSONSchema = true
	if SupportsRequest(capabilities, opts) {
		t.Fatal("strict JSON schema requirement should be rejected when unsupported")
	}
}

func TestSupportsRequestCapabilityRequirements(t *testing.T) {
	full := Capabilities{
		Streaming: true, StructuredOutput: true, JSONSchema: true, Tools: true,
		Vision: true, Audio: true, Reasoning: true, Embeddings: true,
		ParallelToolCalls: true, PromptCaching: true, ContextCaching: true,
	}
	opts := RequestOptions{
		JSONMode: true, JSONSchema: map[string]any{"type": "object"},
		RequireToolCalling: true, RequireJSONSchema: true, RequireVision: true,
		RequireAudio: true, RequireReasoning: true, RequireEmbeddings: true,
		RequireParallelToolCalls: true, RequirePromptCaching: true, RequireContextCaching: true,
	}
	if !SupportsRequest(full, opts) {
		t.Fatal("provider with every requested capability should be accepted")
	}
	for name, unsupported := range map[string]Capabilities{
		"JSON schema": {StructuredOutput: true},
		"tools": {StructuredOutput: true, JSONSchema: true, Vision: true, Audio: true, Reasoning: true, Embeddings: true, ParallelToolCalls: true, PromptCaching: true, ContextCaching: true},
		"vision": {StructuredOutput: true, JSONSchema: true, Tools: true, Audio: true, Reasoning: true, Embeddings: true, ParallelToolCalls: true, PromptCaching: true, ContextCaching: true},
		"audio": {StructuredOutput: true, JSONSchema: true, Tools: true, Vision: true, Reasoning: true, Embeddings: true, ParallelToolCalls: true, PromptCaching: true, ContextCaching: true},
	} {
		if SupportsRequest(unsupported, opts) {
			t.Fatalf("provider missing %s was incorrectly accepted", name)
		}
	}
}
