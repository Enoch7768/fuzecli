package provider

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type RoutingRequest struct {
	Options           RequestOptions
	RequireStreaming         bool
	RequireToolCalling       bool
	RequireJSONSchema        bool
	RequireVision            bool
	RequireAudio             bool
	RequireReasoning         bool
	RequireEmbeddings        bool
	RequireParallelToolCalls bool
	RequirePromptCaching     bool
	RequireContextCaching    bool
	PreferredProvider string
	PreferredModel    string
	Candidates        []string
}

type RoutingCandidate struct {
	Provider     string
	Model        string
	Capabilities Capabilities
	Score        int
	Ready        bool
}

type RoutingDecision struct {
	Provider string
	Model    string
	Candidates []RoutingCandidate
}

func (r *Registry) Route(ctx context.Context, messages []Message, request RoutingRequest) (RoutingDecision, error) {
	names := request.Candidates
	if len(names) == 0 {
		names = r.fallback
	}
	if len(names) == 0 {
		return RoutingDecision{}, errors.New("no providers configured for routing")
	}

	candidates := make([]RoutingCandidate, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || name == "auto" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}

		options := request.Options
		options.RequireToolCalling = options.RequireToolCalling || request.RequireToolCalling
		options.RequireJSONSchema = options.RequireJSONSchema || request.RequireJSONSchema
		options.RequireVision = options.RequireVision || request.RequireVision
		options.RequireAudio = options.RequireAudio || request.RequireAudio
		options.RequireReasoning = options.RequireReasoning || request.RequireReasoning
		options.RequireEmbeddings = options.RequireEmbeddings || request.RequireEmbeddings
		options.RequireParallelToolCalls = options.RequireParallelToolCalls || request.RequireParallelToolCalls
		options.RequirePromptCaching = options.RequirePromptCaching || request.RequirePromptCaching
		options.RequireContextCaching = options.RequireContextCaching || request.RequireContextCaching
		if request.PreferredModel != "" {
			options.Model = request.PreferredModel
		}
		options.Model = r.model(name, options.Model)
		if options.Model == "" {
			continue
		}
		capabilities, capabilityErr := r.ModelCapabilities(ctx, name, options.Model)
		if capabilityErr != nil {
			continue
		}
		if request.RequireStreaming && !capabilities.Streaming {
			continue
		}
		if !SupportsRequest(capabilities, options) {
			continue
		}
		routedMessages, routedOptions := adaptRequest(name, messages, options)
		if err := validateRequestBudget(name, routedMessages, routedOptions); err != nil {
			continue
		}
		if !r.ready(name) {
			continue
		}

		score := r.routeScore(name, capabilities, request)
		candidates = append(candidates, RoutingCandidate{
			Provider: name,
			Model: options.Model,
			Capabilities: capabilities,
			Score: score,
			Ready: true,
		})
	}

	if len(candidates) == 0 {
		return RoutingDecision{}, fmt.Errorf("no provider satisfies the requested capabilities and request budget")
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].Provider < candidates[j].Provider
	})

	return RoutingDecision{
		Provider: candidates[0].Provider,
		Model: candidates[0].Model,
		Candidates: candidates,
	}, nil
}

func (r *Registry) routeScore(name string, capabilities Capabilities, request RoutingRequest) int {
	score := 0
	if strings.EqualFold(name, request.PreferredProvider) {
		score += 1000
	}
	if request.RequireStreaming && capabilities.Streaming {
		score += 200
	}
	if request.RequireToolCalling && capabilities.ToolCalling {
		score += 200
	}
	if request.RequireVision && capabilities.Vision {
		score += 200
	}
	if request.Options.JSONMode && capabilities.StructuredJSON {
		score += 150
	}
	score += minInt(capabilities.MaxOutputTokens/1000, 20) * 5
	score += minInt(capabilities.MaxInputChars/10000, 20) * 2

	if telemetry, ok := r.telemetry.Provider(name); ok && telemetry.Requests > 0 {
		successRate := float64(telemetry.Successes) / float64(telemetry.Requests)
		score += int(successRate * 250)
		if telemetry.Failures > 0 {
			score -= minInt(int(telemetry.Failures)*10, 150)
		}
		if telemetry.LastLatency > 0 {
			latencyMs := telemetry.LastLatency.Milliseconds()
			score -= minInt(int(latencyMs/100), 100)
		}
	}
	return score
}

func (r *Registry) ready(name string) bool {
	r.limitMu.Lock()
	defer r.limitMu.Unlock()
	return !r.retryUntil[name].After(time.Now())
}
