package provider

import "context"

type Capabilities struct {
	Streaming         bool `json:"streaming"`
	StructuredOutput  bool `json:"structured_output"`
	StructuredJSON    bool `json:"structured_json,omitempty"`
	JSONSchema        bool `json:"json_schema"`
	Tools             bool `json:"tools"`
	ToolCalling       bool `json:"tool_calling,omitempty"`
	Vision            bool `json:"vision"`
	Audio             bool `json:"audio"`
	Reasoning         bool `json:"reasoning"`
	Embeddings        bool `json:"embeddings"`
	ModelListing      bool `json:"model_listing"`
	ListModels        bool `json:"list_models,omitempty"`
	PromptCaching     bool `json:"prompt_caching"`
	ContextCaching    bool `json:"context_caching"`
	ParallelToolCalls bool `json:"parallel_tool_calls"`
	MaxInputChars     int  `json:"max_input_chars"`
	MaxOutputTokens   int  `json:"max_output_tokens"`
	JSONOutputTokens  int  `json:"json_output_tokens"`
}

type CapabilityProvider interface {
	Capabilities() Capabilities
}

func NormalizeCapabilities(cap Capabilities) Capabilities {
	cap.StructuredOutput = cap.StructuredOutput || cap.StructuredJSON
	cap.StructuredJSON = cap.StructuredJSON || cap.StructuredOutput
	cap.Tools = cap.Tools || cap.ToolCalling
	cap.ToolCalling = cap.ToolCalling || cap.Tools
	cap.ModelListing = cap.ModelListing || cap.ListModels
	cap.ListModels = cap.ListModels || cap.ModelListing
	return cap
}

func CapabilitiesOf(p Provider) Capabilities {
	if capable, ok := p.(CapabilityProvider); ok {
		return NormalizeCapabilities(capable.Capabilities())
	}
	profile := ProviderPolicy(p.Name()).Capabilities
	if profile == (Capabilities{}) {
		profile = Capabilities{
			Streaming: true,
			StructuredOutput: true,
			StructuredJSON: true,
			ModelListing: true,
			ListModels: true,
		}
	}
	return NormalizeCapabilities(profile)
}

func SupportsRequest(cap Capabilities, opts RequestOptions) bool {
	cap = NormalizeCapabilities(cap)
	if opts.JSONMode && !cap.StructuredOutput {
		return false
	}
	if opts.RequireJSONSchema && !cap.JSONSchema {
		return false
	}
	if opts.RequireToolCalling && !cap.Tools {
		return false
	}
	if opts.RequireVision && !cap.Vision {
		return false
	}
	if opts.RequireAudio && !cap.Audio {
		return false
	}
	if opts.RequireReasoning && !cap.Reasoning {
		return false
	}
	if opts.RequireEmbeddings && !cap.Embeddings {
		return false
	}
	if opts.RequireParallelToolCalls && !cap.ParallelToolCalls {
		return false
	}
	if opts.RequirePromptCaching && !cap.PromptCaching {
		return false
	}
	if opts.RequireContextCaching && !cap.ContextCaching {
		return false
	}
	return true
}

type HealthChecker interface {
	Health(context.Context) (HealthStatus, error)
}

type RequestEstimator interface {
	Estimate([]Message, RequestOptions) (RequestEstimate, error)
}

type ErrorNormalizer interface {
	NormalizeError(error) error
}

type ModelCapabilityProvider interface {
	ModelCapabilities(context.Context, string) (Capabilities, error)
}
