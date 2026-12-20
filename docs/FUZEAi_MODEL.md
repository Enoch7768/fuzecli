# FuzeAI model architecture

## Model identity

FuzeAI is a decoder-only, causal language model being developed as a coding specialist. The model learns to understand and generate code, reason about repository changes, explain failures, and follow structured coding workflows. It does **not** own operating-system permissions or execute tools itself.

FuzeCLI remains the trusted agent runtime. It supplies the current registered tool schemas, validates arguments, enforces capabilities and approvals, executes calls, returns real results, applies validated edits, and verifies changes.

## Architecture v1

The initial architecture implementation is in `training/fuzeai/model.py`:

- decoder-only Transformer;
- learned token embeddings with tied output embeddings;
- multi-head causal self-attention;
- rotary positional embeddings (RoPE);
- RMSNorm;
- SwiGLU feed-forward blocks;
- residual connections;
- PyTorch scaled-dot-product attention;
- optional dropout (disabled by default).

No absolute position embedding table is used. Sequence length is bounded by the configured context length. The implementation is intentionally small and dependency-light: PyTorch is the only runtime dependency for the model module.

### Presets

| Preset | Layers | Hidden | Heads | FFN | Purpose |
|---|---:|---:|---:|---:|---|
| pilot | 8 | 512 | 8 | 1,376 | Architecture and training-loop smoke tests |
| medium | 16 | 1,024 | 16 | 2,736 | Intermediate optimization and data experiments |
| 600m | 20 | 1,536 | 16 | 4,096 | Target-scale architecture |

The 600m preset uses a 32,000-token vocabulary and tied embeddings. Its exact parameter count is computed by the model implementation; the name is a target-size label, not a claim about trained capability.

## CPU-first policy

The training path must remain CPU-only unless the project owner explicitly changes that constraint. Do not silently select CUDA, MPS, or a remote GPU. CPU feasibility must be measured on the actual runtime.

A successful forward pass, synthetic-token benchmark, or low loss on a tiny sample is not evidence of coding ability. Measure tokens/second, peak resident memory, checkpoint size, and end-to-end step time on the actual CPU before committing to a long run.

A 600M-parameter model is an architecture target, not a promise that the available CPU can train it to useful coding quality within a practical time or dataset budget. Begin with the pilot preset and real-data pipeline; promote model size only after measuring throughput and validating data quality.

## Training-data principles

- Keep train, validation, and final test splits grouped by source/task family to prevent leakage.
- Keep the frozen coding evaluation set out of training.
- Preserve language and task diversity: code completion, bug fixing, debugging, tests, refactoring, secure coding, API use, UI implementation, and technical explanations.
- Prefer complete, verifiable solutions over shallow volume.
- Separate tool-call planning from execution-trace learning. Synthetic, schema-validated examples may teach tool selection and argument construction, but must be labelled as synthetic and must not include invented execution results. Result interpretation, error recovery, and claims of successful execution must be trained from genuine captured FuzeCLI traces containing the actual registered tool call, actual runtime result/error, and subsequent model decision.
- Never train the model to claim a test, build, command, or tool ran when no execution evidence exists.
- Filter credentials and private material before training.

## Initial verification

Run the architecture unit tests from the repository root:

```bash
python -m unittest discover -s training/fuzeai -p 'test_model.py' -v
```

These tests check tensor shapes, finite causal loss, causal masking, tied weights, context bounds, and the approximate target parameter count. They are CPU unit tests; they do not train a model or establish coding quality.
