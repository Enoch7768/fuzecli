# FuzeCLI Architecture

## Runtime boundaries

FuzeCLI is organized around explicit boundaries:

~~~text
CLI / Web / MCP
      |
      v
Application orchestration
      |
  +---+-----------------------------+
  |                                 |
  v                                 v
Context / repository          Provider registry
intelligence                 routing + telemetry
  |                                 |
  +---------------+-----------------+
                  v
             Generation
                  |
                  v
          Transactional workspace
                  |
                  v
             Verification
             /          \
          commit       rollback
~~~

The workspace is the source of truth. Model output is untrusted input and must pass structured parsing and path validation before it can mutate files.

## Current module responsibilities

- internal/app: command orchestration and user-facing workflows.
- internal/agent: bounded execution and repair lifecycle.
- internal/generation: model contracts, plans, parsing, snapshots, and file changes.
- internal/provider: provider contracts, routing, retries, capabilities, telemetry, and compatibility backends.
- internal/repository: repository-level file, import, symbol, and relevance indexing.
- internal/intelligence: focused source search and lightweight symbol discovery.
- internal/workspace: persistent state, history, ignore policy, and workspace access.
- internal/verify: allowlisted verification commands and structured diagnostics.
- internal/api: local HTTP surface, authentication, origin checks, rate limiting, uploads, and web integration.

## Provider architecture

The required provider contract is deliberately small: `Name`, `Send`, `Stream`, and `ListModels`. Optional interfaces add capabilities without forcing every provider to implement features it does not support:

- `CapabilityProvider` describes streaming, structured output, JSON Schema, tools, vision, audio, reasoning, embeddings, model listing, prompt/context caching, parallel tool calls, and provider limits.
- `ModelCapabilityProvider` can return a different capability profile for each model. The registry checks the selected model before sending, streaming, or routing.
- `HealthChecker` supplies a provider-specific health probe; otherwise the registry checks health through model discovery.
- `RequestEstimator` supplies provider-aware input and output estimates; otherwise the registry uses a marked character-based estimate.
- `ErrorNormalizer` converts provider-specific failures into shared error categories.

The registry exposes `Health`, `Estimate`, and `NormalizeError` so callers do not need to know which optional interfaces a provider implements. Capability aliases preserve compatibility with older provider implementations. Profiles advertise only features the current request contract can actually express: structured JSON and JSON Schema are enabled only for adapters that encode them, while tools, vision, audio, reasoning controls, embeddings, caching, and parallel tool calls remain disabled until their request payloads and response handling are implemented. Unknown providers receive an empty capability profile rather than optimistic defaults. A structured JSON request may still use the provider compatibility fallback, while callers can explicitly require strict JSON Schema support. `StreamEvents` adapts native stream chunks into a consistent lifecycle: message start, content delta, usage, completion, or error. The lower-level `Stream` API remains available for callers that need raw chunks.

Native adapters handle providers with distinct protocols, including OpenAI, Gemini, Groq, Anthropic, and llama.cpp. The catalog runtime is used for OpenAI-compatible services; each catalog entry still supplies its own endpoint, environment key, authentication configuration, and request limits. All provider instances are constructed through `internal/providerfactory`, including initial application startup and provider reloads.

## Architectural guardrails

1. Model-generated commands remain informational unless an explicit, separately authorized execution path exists.
2. File paths are always resolved inside the active workspace.
3. Verification failures must not leave an uncommitted failed transaction behind.
4. Provider routing must remain deterministic and observable from telemetry.
5. API request limits must protect local services from accidental request storms.
6. Sensitive files must remain excluded from repository context.
7. New features should prefer narrow services over adding more responsibilities to internal/app.App.

## Next semantic-index evolution

The repository index already uses Go's AST for Go source and lightweight parsers for other languages. The next safe evolution is a language-aware semantic graph:

~~~text
source files
    -> language parser
    -> definitions / references / imports
    -> symbol graph
    -> relevance retrieval
    -> bounded model context
~~~

This should be introduced behind the existing repository-index interface rather than replacing it wholesale. AST/LSP support should be incremental and independently testable.

## Evaluation-first development

Agent behavior should be measured with repository fixtures rather than judged only by whether a provider returns text. See evals/README.md.
