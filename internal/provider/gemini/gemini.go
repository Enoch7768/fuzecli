package gemini

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Enoch7768/fuzecli/internal/provider"
)

type Provider struct {
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client
}

func New(apiKey string, baseURL string) *Provider {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			NextProtos: []string{"http/1.1"},
		},
	}
	return &Provider{
		APIKey:  apiKey,
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTPClient: &http.Client{
			Transport: transport,
			Timeout:   120 * time.Second,
		},
	}
}

func (p *Provider) Name() string { return "gemini" }

type part struct {
	Text string `json:"text,omitempty"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type requestBody struct {
	Contents          []content      `json:"contents"`
	SystemInstruction *content       `json:"systemInstruction,omitempty"`
	GenerationConfig  map[string]any `json:"generationConfig,omitempty"`
}

type responseBody struct {
	Candidates []struct {
		Content      content `json:"content"`
		FinishReason string  `json:"finishReason"`
	} `json:"candidates"`
}

type modelInfo struct {
	Name             string   `json:"name"`
	DisplayName      string   `json:"displayName"`
	SupportedMethods []string `json:"supportedGenerationMethods"`
}

type modelsResponse struct {
	Models        []modelInfo `json:"models"`
	NextPageToken string      `json:"nextPageToken"`
}

func buildJSONOnlyConfig(opts provider.RequestOptions) map[string]any {
	return map[string]any{
		"temperature":      opts.Temperature,
		"maxOutputTokens":  opts.MaxTokens,
		"responseMimeType": "application/json",
	}
}

func isSchemaCompatibilityError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{
		"response_schema",
		"responsejsonschema",
		"response json schema",
		"property is not defined",
		"unknown name",
		"cannot find field",
		"invalid schema",
		"requires unspecified property",
		"required property",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func generationJSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"files": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":    map[string]any{"type": "string"},
						"content": map[string]any{"type": "string"},
						"action":  map[string]any{"type": "string", "enum": []string{"create", "modify", "delete"}},
					},
					"required":         []string{"path", "content", "action"},
					"propertyOrdering": []string{"path", "content", "action"},
				},
			},
			"explanation": map[string]any{"type": "string"},
			"commands":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
		"required":         []string{"files", "explanation", "commands"},
		"propertyOrdering": []string{"files", "explanation", "commands"},
	}
}

func buildGenerationConfig(opts provider.RequestOptions) map[string]any {
	config := map[string]any{"temperature": opts.Temperature, "maxOutputTokens": opts.MaxTokens}
	if opts.JSONMode {
		schema := opts.JSONSchema
		if schema == nil {
			schema = generationJSONSchema()
		}
		config["responseMimeType"] = "application/json"
		config["responseJsonSchema"] = sanitizeJSONSchemaForGemini(schema)
	}
	return config
}
func sanitizeJSONSchemaForGemini(value any) any {
	return sanitizeJSONSchema(value)
}

func sanitizeJSONSchema(value any) any {
	switch schema := value.(type) {
	case map[string]any:
		allowed := map[string]bool{
			"type": true, "format": true, "title": true, "description": true,
			"nullable": true, "enum": true, "properties": true, "required": true,
			"items": true, "propertyOrdering": true, "minItems": true, "maxItems": true,
			"minProperties": true, "maxProperties": true, "minimum": true, "maximum": true,
			"pattern": true,
		}
		out := make(map[string]any, len(schema))
		for key, item := range schema {
			if !allowed[key] {
				continue
			}
			out[key] = sanitizeJSONSchema(item)
		}
		return out
	case []any:
		out := make([]any, len(schema))
		for i, item := range schema {
			out[i] = sanitizeJSONSchema(item)
		}
		return out
	default:
		return value
	}
}

func convert(messages []provider.Message) ([]content, *content) {
	var system *content
	contents := make([]content, 0, len(messages))
	for _, message := range messages {
		text := strings.TrimSpace(message.Content)
		if text == "" {
			continue
		}
		switch message.Role {
		case "system":
			value := content{Parts: []part{{Text: message.Content}}}
			system = &value
		case "assistant":
			contents = append(contents, content{Role: "model", Parts: []part{{Text: message.Content}}})
		default:
			contents = append(contents, content{Role: "user", Parts: []part{{Text: message.Content}}})
		}
	}
	if len(contents) == 0 {
		contents = append(contents, content{Role: "user", Parts: []part{{Text: "Please respond to the user's request."}}})
	}
	return contents, system
}

func (p *Provider) Send(ctx context.Context, messages []provider.Message, opts provider.RequestOptions) (*provider.Response, error) {
	if strings.TrimSpace(opts.Model) == "" {
		return nil, fmt.Errorf("gemini: model is required")
	}
	contents, system := convert(messages)
	payload := requestBody{Contents: contents, SystemInstruction: system, GenerationConfig: buildGenerationConfig(opts)}
	var result responseBody
	endpoint := p.BaseURL + "/models/" + url.PathEscape(opts.Model) + ":generateContent"
	err := provider.DoJSON(ctx, p.HTTPClient, http.MethodPost, endpoint, map[string]string{"x-goog-api-key": p.APIKey}, payload, &result, p.Name())
	if err != nil && opts.JSONMode && opts.JSONSchema != nil && isSchemaCompatibilityError(err) {
		fallback := requestBody{Contents: contents, SystemInstruction: system, GenerationConfig: buildJSONOnlyConfig(opts)}
		result = responseBody{}
		err = provider.DoJSON(ctx, p.HTTPClient, http.MethodPost, endpoint, map[string]string{"x-goog-api-key": p.APIKey}, fallback, &result, p.Name())
	}
	if err != nil {
		return nil, err
	}
	if len(result.Candidates) == 0 {
		return nil, fmt.Errorf("gemini: response contained no candidates")
	}
	if len(result.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("gemini: response contained no text parts")
	}
	return &provider.Response{Content: result.Candidates[0].Content.Parts[0].Text, Model: opts.Model, ProviderName: p.Name(), FinishReason: result.Candidates[0].FinishReason}, nil
}

func (p *Provider) Stream(ctx context.Context, messages []provider.Message, opts provider.RequestOptions) (<-chan provider.StreamChunk, error) {
	if strings.TrimSpace(opts.Model) == "" {
		return nil, fmt.Errorf("gemini: model is required")
	}
	contents, system := convert(messages)
	payload := requestBody{Contents: contents, SystemInstruction: system, GenerationConfig: buildGenerationConfig(opts)}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode gemini stream request: %w", err)
	}
	endpoint := p.BaseURL + "/models/" + url.PathEscape(opts.Model) + ":streamGenerateContent?alt=sse"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(data)))
	if err != nil {
		return nil, fmt.Errorf("create gemini stream request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", p.APIKey)
	request.Header.Set("Accept", "text/event-stream")
	streamClient := *p.HTTPClient
	streamClient.Timeout = 0
	response, err := streamClient.Do(request)
	if err != nil {
		return nil, &provider.ProviderError{Kind: provider.ErrorProviderUnavailable, Provider: p.Name(), Message: "request failed", Err: err}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		err := provider.ParseHTTPResponseError(response, p.Name())
		_ = response.Body.Close()
		return nil, err
	}
	stream := make(chan provider.StreamChunk)
	go func() {
		defer close(stream)
		defer response.Body.Close()
		scanner := bufio.NewScanner(response.Body)
		scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
		finished := false
		for scanner.Scan() {
			select {
			case <-ctx.Done():
				stream <- provider.StreamChunk{Error: ctx.Err()}
				return
			default:
			}
			line := strings.TrimSpace(scanner.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" {
				continue
			}
			if data == "[DONE]" {
				finished = true
				break
			}
			var result responseBody
			if err := json.Unmarshal([]byte(data), &result); err != nil {
				stream <- provider.StreamChunk{Error: fmt.Errorf("gemini: invalid stream event: %w", err)}
				return
			}
			if len(result.Candidates) == 0 {
				continue
			}
			candidate := result.Candidates[0]
			if candidate.FinishReason != "" {
				finished = true
			}
			if len(candidate.Content.Parts) > 0 {
				delta := candidate.Content.Parts[0].Text
				if delta != "" || candidate.FinishReason != "" {
					stream <- provider.StreamChunk{Delta: delta, FinishReason: candidate.FinishReason}
				}
			} else if candidate.FinishReason != "" {
				stream <- provider.StreamChunk{FinishReason: candidate.FinishReason}
			}
			if finished {
				break
			}
		}
		if err := scanner.Err(); err != nil {
			stream <- provider.StreamChunk{Error: fmt.Errorf("gemini stream read failed: %w", err)}
			return
		}
		if !finished {
			stream <- provider.StreamChunk{Error: fmt.Errorf("gemini stream ended without a finish reason")}
			return
		}
		stream <- provider.StreamChunk{Done: true}
	}()
	return stream, nil
}

func (p *Provider) ListModels(ctx context.Context) ([]string, error) {
	var result []string
	nextPageToken := ""
	for {
		endpoint := p.BaseURL + "/models"
		if nextPageToken != "" {
			endpoint += "?pageToken=" + url.QueryEscape(nextPageToken)
		}
		var response modelsResponse
		if err := provider.DoJSON(ctx, p.HTTPClient, http.MethodGet, endpoint, map[string]string{"x-goog-api-key": p.APIKey}, nil, &response, p.Name()); err != nil {
			return nil, err
		}
		for _, model := range response.Models {
			for _, method := range model.SupportedMethods {
				if method == "generateContent" {
					result = append(result, strings.TrimPrefix(model.Name, "models/"))
					break
				}
			}
		}
		if response.NextPageToken == "" {
			break
		}
		nextPageToken = response.NextPageToken
	}
	return result, nil
}
