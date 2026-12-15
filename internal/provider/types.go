package provider

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type RequestOptions struct {
	RequestID          string
	Model             string
	Temperature       float64
	MaxTokens         int
	JSONMode          bool
	JSONSchema        map[string]any
	JSONSchemaStrict         bool
	RequireToolCalling       bool
	RequireJSONSchema        bool
	RequireVision            bool
	RequireAudio             bool
	RequireReasoning         bool
	RequireEmbeddings        bool
	RequireParallelToolCalls bool
	RequirePromptCaching     bool
	RequireContextCaching    bool
	RequestTokenLimit        int
	BillingMode              string
}

type Response struct {
	Content      string
	Model        string
	ProviderName string
	FinishReason string
	Usage        Usage
}

type Usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	CostUSD          float64 `json:"cost"`
	Estimated        bool    `json:"estimated,omitempty"`
}

type HealthStatus struct {
	Provider   string        `json:"provider"`
	Healthy    bool          `json:"healthy"`
	CheckedAt  time.Time     `json:"checked_at"`
	Latency    time.Duration `json:"latency"`
	ModelCount int           `json:"model_count,omitempty"`
	Message    string        `json:"message,omitempty"`
}

type RequestEstimate struct {
	InputTokens     int    `json:"input_tokens"`
	MaxOutputTokens int    `json:"max_output_tokens"`
	TotalTokens     int    `json:"total_tokens"`
	Estimated       bool   `json:"estimated"`
	Method          string `json:"method"`
}

type StreamChunk struct {
	Delta string
	Done         bool
	Error        error
	FinishReason string
	Usage        Usage
}

type StreamEventType string

const (
	EventMessageStart  StreamEventType = "message_start"
	EventContentDelta  StreamEventType = "content_delta"
	EventUsage         StreamEventType = "usage"
	EventMessageDone   StreamEventType = "message_done"
	EventStreamError   StreamEventType = "error"
)

type StreamEvent struct {
	Type         StreamEventType `json:"type"`
	RequestID    string          `json:"request_id,omitempty"`
	Provider     string          `json:"provider,omitempty"`
	Model        string          `json:"model,omitempty"`
	Delta        string          `json:"delta,omitempty"`
	FinishReason string          `json:"finish_reason,omitempty"`
	Usage        Usage           `json:"usage,omitempty"`
	Error        error           `json:"-"`
	Time         time.Time       `json:"time"`
}

type Provider interface {
	Send(ctx context.Context, messages []Message, opts RequestOptions) (*Response, error)
	Stream(ctx context.Context, messages []Message, opts RequestOptions) (<-chan StreamChunk, error)
	ListModels(ctx context.Context) ([]string, error)
	Name() string
}

type ErrorKind string

const (
	ErrorRateLimited         ErrorKind = "rate_limited"
	ErrorQuotaExceeded       ErrorKind = "quota_exceeded"
	ErrorUnauthorized        ErrorKind = "unauthorized"
	ErrorProviderUnavailable ErrorKind = "provider_unavailable"
	ErrorBadRequest          ErrorKind = "bad_request"
	ErrorOverloaded          ErrorKind = "overloaded"
	ErrorModelNotFound       ErrorKind = "model_not_found"
	ErrorUnknown             ErrorKind = "unknown"
)

type ProviderError struct {
	Kind       ErrorKind
	Provider   string
	StatusCode int
	Message    string
	RetryAfter int
	Err        error
}

func (e *ProviderError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Provider, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Provider, e.Message)
}

func (e *ProviderError) Unwrap() error {
	return e.Err
}

func (e *ProviderError) Is(target error) bool {
	switch {
	case target == ErrRateLimited:
		return e.Kind == ErrorRateLimited
	case target == ErrUnauthorized:
		return e.Kind == ErrorUnauthorized
	case target == ErrProviderUnavailable:
		return e.Kind == ErrorProviderUnavailable || e.Kind == ErrorOverloaded
	case target == ErrRequestTooLarge:
		return errors.Is(e.Err, ErrRequestTooLarge)
	case target == ErrModelNotFound:
		return e.Kind == ErrorModelNotFound
	case target == ErrQuotaExceeded:
		return e.Kind == ErrorQuotaExceeded
	default:
		return false
	}
}

var (
	ErrRateLimited         = errors.New("provider rate limited")
	ErrUnauthorized        = errors.New("provider unauthorized")
	ErrProviderUnavailable = errors.New("provider unavailable")
	ErrRequestTooLarge     = errors.New("provider request too large")
	ErrModelNotFound       = errors.New("provider model not found")
	ErrQuotaExceeded       = errors.New("provider quota exceeded")
)

func ClassifyError(err error) error {
	var providerErr *ProviderError
	if errors.As(err, &providerErr) {
		switch providerErr.Kind {
		case ErrorRateLimited:
			return fmt.Errorf("%w: %v", ErrRateLimited, err)
		case ErrorUnauthorized:
			return fmt.Errorf("%w: %v", ErrUnauthorized, err)
		case ErrorQuotaExceeded:
			return fmt.Errorf("%w: %v", ErrQuotaExceeded, err)
		case ErrorProviderUnavailable, ErrorOverloaded:
			return fmt.Errorf("%w: %v", ErrProviderUnavailable, err)
		}
	}
	return err
}
