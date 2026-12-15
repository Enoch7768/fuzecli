package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

type compatibleProvider struct {
	name    string
	apiKey  string
	baseURL string
	http    *http.Client
	env     string
}

func newCompatibleProvider(spec compatibleSpec, cfg configuredProvider) *compatibleProvider {
	return &compatibleProvider{
		name:    spec.Name,
		apiKey:  cfg.APIKey,
		baseURL: strings.TrimRight(firstNonEmpty(cfg.BaseURL, spec.BaseURL), "/"),
		http:    http.DefaultClient,
		env:     spec.EnvKey,
	}
}

func (p *compatibleProvider) Name() string { return p.name }

type compatibleRequest struct {
	Model          string    `json:"model"`
	Messages       []Message `json:"messages"`
	Temperature    float64   `json:"temperature,omitempty"`
	MaxTokens      int       `json:"max_tokens,omitempty"`
	Stream         bool      `json:"stream,omitempty"`
	StreamOptions  any       `json:"stream_options,omitempty"`
	ResponseFormat any       `json:"response_format,omitempty"`
}

type compatibleResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
}

func (p *compatibleProvider) Send(ctx context.Context, messages []Message, opts RequestOptions) (*Response, error) {
	model := opts.Model
	if model == "" || strings.EqualFold(model, "auto") {
		models, err := p.ListModels(ctx)
		if err != nil {
			return nil, err
		}
		if len(models) == 0 {
			return nil, fmt.Errorf("%s: no model available; configure default_model", p.name)
		}
		model = models[0]
	}

	req := compatibleRequest{Model: model, Messages: messages, Temperature: opts.Temperature, MaxTokens: opts.MaxTokens}
	if opts.JSONMode {
		if opts.JSONSchema != nil {
			req.ResponseFormat = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "fuzecli_response", "strict": opts.JSONSchemaStrict, "schema": opts.JSONSchema}}
		} else {
			req.ResponseFormat = map[string]any{"type": "json_object"}
		}
	}

	var out compatibleResponse
	headers := p.headers()
	if err := DoJSON(ctx, p.http, http.MethodPost, p.baseURL+"/chat/completions", headers, req, &out, p.name); err != nil {
		return nil, err
	}
	if len(out.Choices) == 0 {
		return nil, fmt.Errorf("%s: response contained no choices", p.name)
	}
	return &Response{Content: out.Choices[0].Message.Content, Model: firstNonEmpty(out.Model, model), ProviderName: p.name, FinishReason: out.Choices[0].FinishReason, Usage: out.Usage}, nil
}

func (p *compatibleProvider) Stream(ctx context.Context, messages []Message, opts RequestOptions) (<-chan StreamChunk, error) {
	// Cloudflare Quick Tunnels do not support Server-Sent Events. For a remote
	// llamacpp endpoint, use the compatible non-streaming response and emit it
	// as one chunk so FuzeCLI chat still works over a temporary tunnel.
	if p.name == "llamacpp" && isRemoteEndpoint(p.baseURL) {
		response, err := p.Send(ctx, messages, opts)
		if err != nil {
			return nil, err
		}
		out := make(chan StreamChunk, 2)
		if response.Content != "" {
			out <- StreamChunk{Delta: response.Content}
		}
		out <- StreamChunk{Done: true, Usage: response.Usage}
		close(out)
		return out, nil
	}
	model := opts.Model
	if model == "" || strings.EqualFold(model, "auto") {
		models, err := p.ListModels(ctx)
		if err != nil {
			return nil, err
		}
		if len(models) == 0 {
			return nil, fmt.Errorf("%s: no model available; configure default_model", p.name)
		}
		model = models[0]
	}

	body := compatibleRequest{Model: model, Messages: messages, Temperature: opts.Temperature, MaxTokens: opts.MaxTokens, Stream: true, StreamOptions: map[string]any{"include_usage": true}}
	if opts.JSONMode {
		if opts.JSONSchema != nil {
			body.ResponseFormat = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "fuzecli_response", "strict": true, "schema": opts.JSONSchema}}
		} else {
			body.ResponseFormat = map[string]any{"type": "json_object"}
		}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", strings.NewReader(string(data)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range p.headers() {
		req.Header.Set(k, v)
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, &ProviderError{Kind: ErrorProviderUnavailable, Provider: p.name, Message: "request failed", Err: err}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, ParseHTTPResponseError(resp, p.name)
	}

	out := make(chan StreamChunk)
	go func() {
		defer close(out)
		seenDone := false
		err := ReadSSE(ctx, resp, func(data string) error {
			if data == "[DONE]" {
				seenDone = true
				out <- StreamChunk{Done: true}
				return nil
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
					FinishReason string `json:"finish_reason"`
				} `json:"choices"`
				Usage Usage `json:"usage"`
				Cost float64 `json:"cost,omitempty"`
			}
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				return err
			}
			if chunk.Usage.TotalTokens > 0 || chunk.Usage.PromptTokens > 0 || chunk.Usage.CompletionTokens > 0 || chunk.Usage.CostUSD > 0 {
				if chunk.Usage.CostUSD == 0 { chunk.Usage.CostUSD = chunk.Cost }
				out <- StreamChunk{Usage: chunk.Usage}
			}
			if len(chunk.Choices) > 0 && (chunk.Choices[0].Delta.Content != "" || chunk.Choices[0].FinishReason != "") {
				out <- StreamChunk{Delta: chunk.Choices[0].Delta.Content, FinishReason: chunk.Choices[0].FinishReason}
			}
			return nil
		})
		if err != nil {
			out <- StreamChunk{Error: err}
			return
		}
		if !seenDone {
			out <- StreamChunk{Error: fmt.Errorf("%s: stream ended before [DONE]", p.name)}
		}
	}()
	return out, nil
}

func (p *compatibleProvider) ListModels(ctx context.Context) ([]string, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := DoJSON(ctx, p.http, http.MethodGet, p.baseURL+"/models", p.headers(), nil, &out, p.name); err != nil {
		return nil, err
	}
	models := make([]string, 0, len(out.Data))
	for _, item := range out.Data {
		if item.ID != "" {
			models = append(models, item.ID)
		}
	}
	return models, nil
}

func (p *compatibleProvider) headers() map[string]string {
	headers := map[string]string{}
	if p.apiKey != "" {
		headers["Authorization"] = "Bearer " + p.apiKey
	}
	return headers
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func isRemoteEndpoint(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
