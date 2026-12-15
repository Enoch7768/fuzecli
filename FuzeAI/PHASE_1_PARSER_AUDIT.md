# FuzeAI — Phase 1 parser and integration audit

**Status:** parser-contract fixes are implemented and verified by GitHub Actions. The full training-dataset audit and live-model baselines remain outstanding.

## Scope inspected

- `internal/generation/chat_json.go`
- `internal/generation/chat_response.go`
- `internal/generation/protocol.go`
- `internal/generation/generation.go`
- `internal/generation/planner.go`
- `internal/generation/chat_response_test.go`
- `internal/generation/protocol_test.go`
- `internal/generation/json_test.go`
- `internal/generation/generation_fuzz_test.go`
- `docs/ARCHITECTURE.md`
- `docs/QUALITY_GATES.md`
- `evals/README.md`

## Findings

### Existing contracts to reuse

1. `internal/provider` already provides the provider boundary; FuzeAI should be a provider/backend choice, not a parallel request pipeline.
2. `internal/generation` owns response parsing and the `fuze-response-v1` protocol. Training examples should mirror these contracts rather than inventing a new response format.
3. `ParseChatResponse` supports normal chat, edit responses, fenced JSON, common envelope aliases, and plain-text fallback. It preserves file plans for combined chat-plus-edit responses.
4. `ToPlan` validates file-change metadata and rejects unsafe path forms before a plan can be applied. `Resolve` additionally checks workspace containment and symlink escapes.
5. The existing eval guidance already defines fixture-based functional and safety assertions. The FuzeAI evaluation set should extend those fixtures, not replace the safety gates.

### Issues to track before fine-tuning

- **Whitespace-only and traversal paths — addressed:** `validateChatFile` rejects whitespace-only paths, absolute/volume paths, NUL bytes, and every `..` path component after normalizing Windows separators. Regression cases cover nested traversal and UNC paths. `Resolve` independently enforces workspace containment and symlink checks.
- **Protocol/type mismatch — addressed at the chat boundary:** `ChatResponseSchema` now advertises only `chat` and `edit`. Known chat/edit aliases are normalized, while explicit `command`, `analysis`, `error`, `progress`, and unknown types are rejected rather than silently converted to chat. The broader `fuze-response-v1` protocol remains a separate contract and is not implicitly accepted by the chat parser.
- **Validation layers differ:** `ValidateProtocolResponse` checks required fields and edit actions but does not validate workspace paths. It must not be treated as a substitute for `ToPlan`, `Resolve`, or the existing transactional apply path.
- **Schema compatibility:** `ChatResponseSchema` now requires the top-level response `type` and each file entry's `path`. Additional properties remain allowed for provider/model compatibility, and unknown fields are ignored by the Go decoder. The schema is therefore stricter about essential structure but is not a closed-world schema.
- **Data-quality risk:** prior Git-history edit candidates were structurally valid, but their explanations were generic. Structural validity alone is not a quality label. Do not treat those examples as verified demonstrations until each candidate has meaningful task context and, where possible, a test/verification result.

## Phase 1 decision

Keep the model behind the current provider interface and preserve all deterministic safety logic. Train the model to produce either:

- ordinary chat with a non-empty `response` or `message`; or
- a complete edit response with explicit relative paths, full file contents, and valid `create`, `modify`, or `delete` actions.

Do not train it to authorize shell execution, bypass verification, choose arbitrary paths, or decide whether an operation is permitted. Those remain application responsibilities.

## Required next actions

1. [x] Add regression tests for whitespace-only paths, traversal paths, supported response types, and schema requirements. Verified by the essential CI run for commit `6d078b5b00b4af38dfb3cc3c45ec272bc5eb9988` (run [49576800456](https://github.com/Enoch7768/fuzecli/actions/runs/49576800456)).
2. [x] Extend the dataset validator to inspect structured assistant chat/edit targets, required response text and file contents, edit actions, safe relative paths, conversation ordering, exact duplicates, exact overlap against supplied validation/test splits, and scenario-group overlap when the actual metadata field is supplied. Remaining: semantic near-duplicate detection and benchmark-answer leakage review.
3. [x] Commit a deterministic scenario-group-separated split generator that refuses duplicate conversations, missing group IDs, invalid records, fewer than three scenario groups, and accidental output overwrite. [ ] Run it against the real Drive/Kaggle dataset using its actual scenario-family/cluster metadata field, archive the manifest and split hashes, and keep the test split untouched.
4. [ ] Run the same deterministic evaluation tasks against the base model and each adapter checkpoint.
5. [ ] Begin QLoRA only after the full dataset validator and baseline evaluation are reproducible.

## Baseline reference

The previously recorded baseline report is named `FuzeAI/evals/fuzecli_baseline_20261016_174625_UTC.json` in the working project history. It is not currently present on the repository's `main` branch, so this audit does not link to it or claim that it is committed.
