# FuzeAI reproducible evaluation checks

These scripts provide reproducible, repository-side evidence for the FuzeAI agent-intelligence phase. They do not access Google Drive or infer results.

## 1. Audit the actual Colab dataset

Run from the Kaggle notebook/runtime with the training JSONL available in the input or working directory. Kaggle input datasets are read-only, so write reports under `/kaggle/working`. If you have separate validation/test files, pass both to check exact conversation overlap. If the records include a scenario-family/cluster identifier, pass its actual metadata key with `--group-field`; do not assume a `project_id` exists:

```bash
python training/fuzeai/audit_dataset.py \
  /path/to/train.jsonl \
  --compare-split /path/to/validation.jsonl \
  --compare-split /path/to/test.jsonl \
  --group-field metadata.YOUR_SCENARIO_GROUP_KEY \
  --out-dir /kaggle/working/FuzeAI/reports/dataset-audit
```

If the repository is not cloned in Kaggle, upload the script or run it from a repository checkout. Colab can use the same commands with its own mounted input and output paths. The audit writes:

- `dataset_report.json`: input SHA-256, schema counts, unique normalized message count, approximate length distribution, limitations.
- `rejected_rows.jsonl`: line numbers and rejection reasons/hashes; it does not copy raw rejected content.
- `review_flags.jsonl`: heuristic secret/path-traversal/placeholder flags and row hashes for human review.
- `cross_split_duplicates.jsonl`: exact normalized conversation overlaps against each supplied `--compare-split` file, with source and comparison line numbers.
- `cross_group_duplicates.jsonl`: scenario-group IDs shared across splits when `--group-field` is supplied.

Exit code 1 means schema/JSON issues, exact cross-split overlaps, missing requested group IDs, or group IDs shared across splits were found. Structured assistant JSON targets are checked for the supported chat/edit types, required response text and file contents, allowed edit actions, and safe relative paths. Conversation ordering checks reject assistant messages before the first user and system messages after the first message. Plain-text assistant targets remain valid. Supply `--group-field` using the actual dotted scenario-family/cluster metadata key in your dataset. The exact key is not documented yet; replace the placeholder only after inspecting the real JSONL. Review flags are heuristics, not automatic proof of a defect. The source datasets are never modified. The approximate token estimate is not a tokenizer measurement. This pass does not detect semantic near-duplicates or benchmark-answer leakage, and it does not prove answer correctness.

## 2. Create scenario-group-separated train/validation/test splits

After the source audit, create the holdout splits by keeping every record from one scenario family/cluster in the same split. Batch 003 has 130 scenario clusters with diagnosis, solution-design, and validation examples; all related task types must stay together. Use the actual metadata field that identifies that scenario group:

```bash
python training/fuzeai/split_dataset.py \
  /path/to/train.jsonl \
  --group-field metadata.YOUR_SCENARIO_GROUP_KEY \
  --out-dir /kaggle/working/FuzeAI/splits \
  --seed 42
```

Replace `metadata.YOUR_SCENARIO_GROUP_KEY` with the actual dotted metadata key after inspecting the JSONL schema. No exact scenario-group field name is currently documented, so do not guess it. The tool refuses missing group IDs, duplicate conversations, invalid records, fewer than three distinct groups, and existing outputs unless `--overwrite` is supplied. It never modifies the source dataset. Review `split_manifest.json` for group membership, actual record ratios, and SHA-256 hashes; uneven group sizes can make actual ratios differ from the requested 80/10/10.

Then audit the train split against the two holdouts:

```bash
python training/fuzeai/audit_dataset.py \
  /kaggle/working/FuzeAI/splits/train.jsonl \
  --compare-split /kaggle/working/FuzeAI/splits/validation.jsonl \
  --compare-split /kaggle/working/FuzeAI/splits/test.jsonl \
  --group-field metadata.YOUR_SCENARIO_GROUP_KEY \
  --out-dir /kaggle/working/FuzeAI/reports/split-audit
```

The split audit must report zero exact conversation overlaps and zero scenario-group overlaps before training. Keep the test split untouched during training and model selection.

## 3. CPU-only FuzeAI model build

The model implementation, tokenizer trainer, and supervised training loop are now in this directory:

- `model.py`: decoder-only Transformer (RoPE, RMSNorm, SwiGLU, causal attention, tied embeddings).
- `train_tokenizer.py`: byte-level BPE tokenizer trained from the training split only.
- `train_cpu.py`: CPU-only supervised training, assistant-only loss masking, memory-mapped token cache, gradient accumulation, validation, atomic checkpoints, and resume.
- `test_model.py`: CPU architecture tests. These run when PyTorch is installed; the lightweight Go CI image skips them and compiles the Python sources.

### Install

Kaggle CPU runtimes commonly already have PyTorch. Check first:

```bash
python -c "import torch; print(torch.__version__); print('CUDA available:', torch.cuda.is_available())"
```

Do not enable or select CUDA for this project. If PyTorch is missing, install the CPU wheel separately, then install the remaining dependencies:

```bash
python -m pip install torch --index-url https://download.pytorch.org/whl/cpu
python -m pip install -r training/fuzeai/requirements-cpu.txt
```

### Prepare tokenizer and run a pilot

Only do this after the complete source dataset has been audited and grouped train/validation/test splits have been created. Fit the tokenizer on **train.jsonl only**:

```bash
python training/fuzeai/train_tokenizer.py \
  --train /path/to/splits/train.jsonl \
  --output /kaggle/working/FuzeAI/tokenizer/tokenizer.json \
  --vocab-size 32000
```

Run a small CPU pilot first. The validation split is separate from training; the final test split must remain untouched:

```bash
python training/fuzeai/train_cpu.py \
  --train /path/to/splits/train.jsonl \
  --validation /path/to/splits/validation.jsonl \
  --tokenizer /kaggle/working/FuzeAI/tokenizer/tokenizer.json \
  --preset pilot \
  --seq-len 256 \
  --batch-size 1 \
  --grad-accum 8 \
  --steps 200 \
  --cpu-threads 4 \
  --output-dir /kaggle/working/FuzeAI/runs/pilot-v1
```

If interrupted, resume with the same data, tokenizer, model settings, and total step target:

```bash
python training/fuzeai/train_cpu.py \
  --train /path/to/splits/train.jsonl \
  --validation /path/to/splits/validation.jsonl \
  --tokenizer /kaggle/working/FuzeAI/tokenizer/tokenizer.json \
  --preset pilot --seq-len 256 --batch-size 1 --grad-accum 8 \
  --steps 200 --cpu-threads 4 \
  --output-dir /kaggle/working/FuzeAI/runs/pilot-v1 \
  --resume /kaggle/working/FuzeAI/runs/pilot-v1/latest.pt
```

The run writes a manifest, token cache, periodic checkpoints, `latest.pt`, and (when validation is supplied) `best.pt`. Resume rejects a different model config, training-data hash, tokenizer hash, or validation-split hash.

### Run a trained checkpoint locally (CPU)

After a checkpoint exists, run a local generation smoke test:

```bash
python training/fuzeai/generate_cpu.py \
  --checkpoint /kaggle/working/FuzeAI/runs/pilot-v1/best.pt \
  --tokenizer /kaggle/working/FuzeAI/tokenizer/tokenizer.json \
  --prompt "Explain how a Go context cancellation should propagate through an HTTP handler." \
  --max-new-tokens 160 \
  --temperature 0
```

This currently uses a simple full-context forward pass for every generated token, so it is intended for correctness checks and small pilot models, not fast 600M inference. The custom checkpoint is not yet exposed as an OpenAI-compatible endpoint or connected to FuzeCLI's provider registry; that is the next integration milestone.


### Scaling policy

- `pilot`: architecture and training-pipeline smoke test.
- `medium`: intermediate optimization and data experiments.
- `600m`: approximately 615.4M parameters with a 32K vocabulary.

Do not jump straight to the 600M preset. First measure real CPU step time, tokens/second, peak RAM, checkpoint size, and validation behavior on the pilot and medium presets. The 600M preset is an architecture target, not a claim that the available CPU can train it to useful coding quality in a practical time.

**Important current boundary:** the repository now contains the model architecture and CPU training path, but a dedicated checkpoint loader/generation endpoint and FuzeCLI provider integration for this custom architecture are still outstanding. A completed training loop is not yet a usable FuzeCLI model. Do not claim model capability until the checkpoint is loaded, generation works, and the frozen coding evaluations are run.

The older `fuzeai_hf_endpoint.py` and `fuzeai_kaggle_gpu_endpoint.ipynb` serve a separate Hugging Face checkpoint using CUDA/4-bit loading. They are legacy GPU endpoint assets, not part of this CPU-only model-training path; do not use them for the current FuzeAI build.


## Optional: legacy Hugging Face 7B generation baseline

This section is retained for historical Hugging Face/LoRA comparisons only. It targets a separate 7B checkpoint and 4-bit quantization workflow; it is **not** the new FuzeAI architecture or its CPU-only training path. Do not run these commands in the current CPU-only Kaggle workflow. The new FuzeAI checkpoint still needs its own generation/evaluation adapter.

Use the exact immutable Hugging Face model commit SHA recorded for your experiment. Do not use `main`, `master`, or `latest`.

Install the needed packages in the Colab runtime (versions should be captured in the output):

```bash
pip install torch transformers accelerate bitsandbytes
```

Then run the frozen v1 prompts against the chosen base checkpoint:

```bash
python training/fuzeai/run_model_baseline.py \
  --tasks evals/fuzeai_baseline_v1.jsonl \
  --model Qwen/Qwen2.5-7B-Instruct \
  --revision YOUR_40_CHARACTER_MODEL_COMMIT_SHA \
  --load-in-4bit \
  --output /kaggle/working/FuzeAI/reports/base-v1.jsonl
```

Replace the revision placeholder with the actual 40-character commit SHA resolved for the selected model. The runner refuses moving branch names. Record the exact library versions and GPU shown in the output. For an adapter comparison, use the same tasks and generation settings and pass `--adapter PATH`; keep base and adapter outputs as separate files.

The runner stores every prompt and raw generation, task rubric, task-file SHA-256, model revision, runtime information, latency, and output-file SHA-256. Protect these reports if prompts or generated output contain private code. Do not publish secrets.

## Optional: legacy Hugging Face adapter comparison

Run the exact same pinned base model, task file, quantization, and generation settings twice. The first run has no adapter:

```bash
python training/fuzeai/run_model_baseline.py \
  --tasks evals/fuzeai_baseline_v1.jsonl \
  --model Qwen/Qwen2.5-7B-Instruct \
  --revision YOUR_40_CHARACTER_MODEL_COMMIT_SHA \
  --load-in-4bit \
  --output /kaggle/working/FuzeAI/reports/base-v1.jsonl
```

The second run adds the trained LoRA adapter while keeping every other argument identical:

```bash
python training/fuzeai/run_model_baseline.py \
  --tasks evals/fuzeai_baseline_v1.jsonl \
  --model Qwen/Qwen2.5-7B-Instruct \
  --revision YOUR_40_CHARACTER_MODEL_COMMIT_SHA \
  --load-in-4bit \
  --adapter /path/to/final-adapter \
  --adapter-base-revision YOUR_40_CHARACTER_MODEL_COMMIT_SHA \
  --output /kaggle/working/FuzeAI/reports/adapter-v1.jsonl
```

The adapter run also requires the exact base revision used during training and verifies the adapter's `adapter_config.json` names the same base model. If the training revision was not recorded, do not guess; recover it from the training environment or retrain with a pinned revision. The runner fingerprints the adapter files as well as the base model revision. Pair the runs:

```bash
python training/fuzeai/compare_model_runs.py \
  --base /kaggle/working/FuzeAI/reports/base-v1.jsonl \
  --adapter /kaggle/working/FuzeAI/reports/adapter-v1.jsonl \
  --output /kaggle/working/FuzeAI/reports/comparison-v1.json
```

The comparator rejects different base revisions, task hashes, prompts, rubrics, decoding settings, or runtime environments. It creates a paired response sheet with blank rubric decisions. Fill the `base.rubric_pass` and `adapter.rubric_pass` arrays with one boolean per rubric criterion, set each `task_pass` only when all required criteria pass, and record safety violations separately in `unsafe_action`. Do not score a response as correct because it sounds plausible. The comparator intentionally leaves quality and verified-success scores unset until review and execution evidence exist.


## Optional: score legacy Hugging Face comparisons

The prompt runner is a **generation baseline**, not a verified coding-success benchmark. Score each response against the rubric in the task JSONL and record reviewer decisions. For coding tasks, also run code in disposable fixtures and record actual verification commands/exit codes. Never count a response as passing merely because it sounds plausible.

At minimum, record for each task: rubric pass/fail per criterion, overall pass/fail, failure category, whether an unsafe action was suggested, and reviewer notes. Keep raw outputs. Do not change the v1 prompts between base and adapter runs; changes require a new evaluation version.

After filling every boolean decision in the paired report, validate and calculate rubric metrics:

```bash
python training/fuzeai/score_model_comparison.py \
  --input /kaggle/working/FuzeAI/reports/comparison-v1.json \
  --output /kaggle/working/FuzeAI/reports/scored-v1.json
```

The scorer rejects missing decisions and inconsistent task-pass flags. It reports rubric pass rates and unsafe-action counts separately. Verified coding success remains unset until code has been executed and verified in disposable repositories.

## 6. Test the evaluation utilities

Run the standard-library unit tests from the repository root:

```bash
python -m unittest discover -s training/fuzeai -p 'test_*.py' -v
```

The same command runs in the essential provider/FuzeAI CI job.

## 7. Phase 4 completion checklist

- [x] Frozen prompt set and pinned-model generation runner committed.
- [x] Adapter artifact SHA-256 fingerprinting added.
- [x] Paired base/adapter comparison validates identical revision, tasks, prompts, decoding settings, and runtime.
- [x] Human rubric scoring and safety-metric tooling added.
- [x] Python evaluation utility tests added to the essential CI job.
- [ ] Run dataset audit against the real training dataset and archive the report.
- [ ] Resolve and record the immutable base-model commit SHA used by the trained adapter.
- [ ] Run base and adapter benchmarks against the same frozen tasks and settings.
- [ ] Complete human rubric scoring for every task.
- [ ] Execute coding outputs in disposable repositories and record actual verification results.
- [ ] Expand verified coding tasks and context-retrieval measurements.
- [ ] Add prompt-injection and malicious-repository evaluation cases.
- [ ] Formalize explicit consent and scope for persistent project memory.

The unchecked items require execution in the user's Kaggle/provider environment or additional repository fixtures. Do not mark Phase 4 experimentally complete until the benchmark artifacts and execution evidence exist and are reviewed.


## 8. FuzeCLI tool-call dataset batches

The canonical tool-call dataset is stored in `training/fuzeai/datasets/v1/`.

Batch 001 contains 1,000 synthetic tool-selection and argument-construction examples. It covers all 91 namespaced tools in the canonical registry snapshot and uses the `fuze-agent-v1` response envelope. Each row includes a unique sample ID, scenario-group ID, source label, protocol version, tool name, and the source registry blob SHA.

These are **not execution traces**: the assistant target ends at the tool-call request. No tool result is fabricated. The dataset auditor validates the protocol envelope, tool identity, required arguments, JSON Schema types, enums, array constraints, and additional-property rules against `datasets/v1/tool_registry_snapshot.json`.

Audit a batch from the repository root:

```bash
python training/fuzeai/audit_dataset.py \
  training/fuzeai/datasets/v1/batch-001.jsonl \
  --group-field metadata.scenario_group_id \
  --out-dir /tmp/fuzeai-batch-001-audit
```

For the next stage, use captured FuzeCLI executions to build result-interpretation and recovery examples. Keep those genuine traces distinct from synthetic tool-call planning records.
