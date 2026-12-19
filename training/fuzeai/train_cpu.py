#!/usr/bin/env python3
"""CPU-only supervised causal-LM training for FuzeAI.

Input is audited JSONL with messages[]. Only assistant message tokens contribute
to loss. The tokenizer must be a FuzeAI byte-level BPE tokenizer created by
train_tokenizer.py. This script never selects CUDA or another accelerator.
"""
from __future__ import annotations

import argparse
from array import array
import hashlib
import json
import math
import os
from pathlib import Path
import random
import time
from typing import Any

import numpy as np
import torch
from torch import Tensor

from model import FuzeAIConfig, FuzeAIModel

ROLE_TOKENS = {"system": "<|system|>", "user": "<|user|>", "assistant": "<|assistant|>"}
IGNORE_INDEX = -100


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def load_jsonl(path: Path):
    with path.open("r", encoding="utf-8-sig") as stream:
        for line_number, raw in enumerate(stream, 1):
            if not raw.strip():
                continue
            try:
                record = json.loads(raw)
            except json.JSONDecodeError as exc:
                raise ValueError(f"{path}:{line_number}: invalid JSON: {exc}") from exc
            messages = record.get("messages") if isinstance(record, dict) else None
            if not isinstance(messages, list) or not messages:
                raise ValueError(f"{path}:{line_number}: messages must be a non-empty array")
            if not any(isinstance(m, dict) and m.get("role") == "assistant" for m in messages):
                raise ValueError(f"{path}:{line_number}: no assistant target")
            yield line_number, messages


def prepare_token_cache(source: Path, tokenizer_path: Path, cache_dir: Path, tokenizer) -> tuple[Path, Path, int]:
    cache_dir.mkdir(parents=True, exist_ok=True)
    token_path = cache_dir / "tokens.u32"
    label_path = cache_dir / "labels.i32"
    manifest_path = cache_dir / "manifest.json"
    source_hash = sha256(source)
    tokenizer_hash = sha256(tokenizer_path)
    expected = {"source_sha256": source_hash, "tokenizer_sha256": tokenizer_hash, "format_version": 1}
    if token_path.exists() and label_path.exists() and manifest_path.exists():
        existing = json.loads(manifest_path.read_text(encoding="utf-8"))
        if all(existing.get(key) == value for key, value in expected.items()):
            count = int(existing["token_count"])
            if token_path.stat().st_size == count * 4 and label_path.stat().st_size == count * 4:
                return token_path, label_path, count

    for path in (token_path, label_path, manifest_path):
        if path.exists():
            path.unlink()

    if array("I").itemsize != 4 or array("i").itemsize != 4:
        raise RuntimeError("FuzeAI token cache requires 32-bit C integer arrays on this platform")

    special = {name: tokenizer.token_to_id(token) for name, token in {
        "pad": "<|pad|>", "unk": "<|unk|>", "bos": "<|bos|>", "end": "<|end|>",
        **{role: marker for role, marker in ROLE_TOKENS.items()},
    }.items()}
    missing = [name for name, token_id in special.items() if token_id is None]
    if missing:
        raise ValueError(f"tokenizer is missing required special tokens: {', '.join(missing)}")

    count = 0
    with token_path.open("wb") as token_file, label_path.open("wb") as label_file:
        for line_number, messages in load_jsonl(source):
            ids = array("I", [int(special["bos"])])
            labels = array("i", [IGNORE_INDEX])
            for index, message in enumerate(messages):
                if not isinstance(message, dict) or message.get("role") not in ROLE_TOKENS:
                    raise ValueError(f"{source}:{line_number}: unsupported message at index {index}")
                content = message.get("content")
                if not isinstance(content, str) or not content.strip():
                    raise ValueError(f"{source}:{line_number}: empty message at index {index}")
                role = message["role"]
                ids.append(int(special[role]))
                labels.append(IGNORE_INDEX)
                content_ids = tokenizer.encode(content).ids
                ids.extend(content_ids)
                labels.extend(content_ids if role == "assistant" else [IGNORE_INDEX] * len(content_ids))
                ids.append(int(special["end"]))
                labels.append(int(special["end"]) if role == "assistant" else IGNORE_INDEX)
            ids.append(int(special["end"]))
            labels.append(IGNORE_INDEX)
            if not any(label != IGNORE_INDEX for label in labels):
                raise ValueError(f"{source}:{line_number}: conversation has no supervised assistant tokens")
            ids.tofile(token_file)
            labels.tofile(label_file)
            count += len(ids)

    manifest = expected | {"token_count": count, "token_dtype": "uint32", "label_dtype": "int32"}
    manifest_path.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    return token_path, label_path, count


def sample_batch(tokens: np.memmap, labels: np.memmap, seq_len: int, batch_size: int, rng: np.random.Generator) -> tuple[Tensor, Tensor]:
    max_start = len(tokens) - seq_len - 1
    if max_start <= 0:
        raise ValueError(f"tokenized dataset needs more than {seq_len + 1} tokens; found {len(tokens)}")
    for _ in range(100):
        starts = rng.integers(0, max_start, size=batch_size)
        x = np.stack([tokens[start:start + seq_len] for start in starts]).astype(np.int64, copy=False)
        y = np.stack([labels[start:start + seq_len] for start in starts]).astype(np.int64, copy=False)
        if np.any(y[:, 1:] != IGNORE_INDEX):
            return torch.from_numpy(x.copy()), torch.from_numpy(y.copy())
    raise ValueError("could not sample a batch containing supervised assistant targets")


def evaluate(model: FuzeAIModel, tokens: np.memmap, labels: np.memmap, seq_len: int, batches: int, rng: np.random.Generator) -> float:
    model.eval()
    losses = []
    with torch.inference_mode():
        for _ in range(batches):
            x, y = sample_batch(tokens, labels, seq_len, 1, rng)
            losses.append(float(model(x, labels=y)["loss"].item()))
    model.train()
    return sum(losses) / len(losses)


def atomic_checkpoint(path: Path, payload: dict[str, Any]) -> None:
    temporary = path.with_suffix(path.suffix + ".tmp")
    torch.save(payload, temporary)
    os.replace(temporary, path)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--train", required=True, type=Path, help="Audited training-split JSONL only")
    parser.add_argument("--validation", type=Path, help="Separate validation-split JSONL; never use the final test split here")
    parser.add_argument("--tokenizer", required=True, type=Path, help="FuzeAI tokenizer.json")
    parser.add_argument("--output-dir", required=True, type=Path)
    parser.add_argument("--preset", choices=("pilot", "medium", "600m"), default="pilot")
    parser.add_argument("--seq-len", type=int, default=512)
    parser.add_argument("--batch-size", type=int, default=1)
    parser.add_argument("--grad-accum", type=int, default=8)
    parser.add_argument("--steps", type=int, default=1000)
    parser.add_argument("--learning-rate", type=float, default=3e-4)
    parser.add_argument("--min-learning-rate", type=float, default=3e-5)
    parser.add_argument("--weight-decay", type=float, default=0.1)
    parser.add_argument("--warmup-steps", type=int, default=50)
    parser.add_argument("--gradient-clip", type=float, default=1.0)
    parser.add_argument("--checkpoint-every", type=int, default=100)
    parser.add_argument("--log-every", type=int, default=10)
    parser.add_argument("--eval-every", type=int, default=100)
    parser.add_argument("--eval-batches", type=int, default=20)
    parser.add_argument("--cpu-threads", type=int, default=max(1, min(4, os.cpu_count() or 1)))
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--resume", type=Path)
    parser.add_argument("--rebuild-cache", action="store_true")
    args = parser.parse_args()

    if not args.train.is_file() or not args.tokenizer.is_file():
        parser.error("training JSONL and tokenizer files must exist")
    if args.validation and not args.validation.is_file():
        parser.error(f"validation file does not exist: {args.validation}")
    if args.validation and args.validation.resolve() == args.train.resolve():
        parser.error("training and validation files must be separate")
    if args.seq_len < 8 or args.batch_size < 1 or args.grad_accum < 1 or args.steps < 1:
        parser.error("seq-len must be >=8; batch-size, grad-accum, and steps must be positive")
    if args.learning_rate <= 0 or args.min_learning_rate < 0 or args.min_learning_rate > args.learning_rate:
        parser.error("invalid learning-rate range")
    if args.warmup_steps < 0 or args.checkpoint_every < 1 or args.log_every < 1 or args.eval_every < 0:
        parser.error("invalid schedule or logging interval")
    if args.cpu_threads < 1:
        parser.error("cpu-threads must be positive")

    # Explicitly CPU-only. No CUDA/MPS auto-selection is performed.
    torch.set_num_threads(args.cpu_threads)
    try:
        torch.set_num_interop_threads(1)
    except RuntimeError:
        pass
    random.seed(args.seed)
    np_rng = np.random.default_rng(args.seed)
    torch.manual_seed(args.seed)

    try:
        from tokenizers import Tokenizer
    except ImportError as exc:
        raise SystemExit("Install the CPU training dependencies: pip install -r training/fuzeai/requirements-cpu.txt") from exc

    tokenizer = Tokenizer.from_file(str(args.tokenizer))
    vocab_size = tokenizer.get_vocab_size()
    # The target architecture is selected by the requested preset, never by available accelerator hardware.
    config = FuzeAIConfig.preset(args.preset, vocab_size=vocab_size, max_seq_len=args.seq_len)

    args.output_dir.mkdir(parents=True, exist_ok=True)
    run_manifest_path = args.output_dir / "run_manifest.json"
    run_identity = {
        "preset": args.preset,
        "config": config.to_dict(),
        "train_sha256": sha256(args.train),
        "tokenizer_sha256": sha256(args.tokenizer),
        "validation_sha256": sha256(args.validation) if args.validation else None,
        "sequence_length": args.seq_len,
        "batch_size": args.batch_size,
        "gradient_accumulation": args.grad_accum,
        "steps": args.steps,
        "learning_rate": args.learning_rate,
        "min_learning_rate": args.min_learning_rate,
        "weight_decay": args.weight_decay,
        "warmup_steps": args.warmup_steps,
        "gradient_clip": args.gradient_clip,
        "seed": args.seed,
    }
    if run_manifest_path.exists():
        existing_manifest = json.loads(run_manifest_path.read_text(encoding="utf-8"))
        existing_identity = {key: existing_manifest.get(key) for key in run_identity}
        if existing_identity != run_identity:
            raise SystemExit("output directory belongs to a different run; choose a new --output-dir")
        if not args.resume and (args.output_dir / "latest.pt").exists():
            raise SystemExit("a checkpoint already exists in this output directory; pass --resume or choose a new --output-dir")
    elif (args.output_dir / "latest.pt").exists() and not args.resume:
        raise SystemExit("output directory contains an untracked checkpoint; choose a new --output-dir or provide --resume")
    cache_dir = args.output_dir / "cache"
    if args.rebuild_cache and cache_dir.exists():
        for child in cache_dir.iterdir():
            if child.is_file():
                child.unlink()
    token_path, label_path, token_count = prepare_token_cache(args.train, args.tokenizer, cache_dir, tokenizer)
    if token_count <= args.seq_len + 1:
        raise SystemExit(f"not enough tokens for sequence length {args.seq_len}: found {token_count}")

    tokens = np.memmap(token_path, dtype=np.uint32, mode="r")
    labels = np.memmap(label_path, dtype=np.int32, mode="r")
    validation_tokens = validation_labels = None
    validation_sha256 = None
    if args.validation:
        validation_cache = args.output_dir / "validation-cache"
        val_token_path, val_label_path, val_count = prepare_token_cache(args.validation, args.tokenizer, validation_cache, tokenizer)
        if val_count <= args.seq_len + 1:
            raise SystemExit(f"not enough validation tokens for sequence length {args.seq_len}: found {val_count}")
        validation_tokens = np.memmap(val_token_path, dtype=np.uint32, mode="r")
        validation_labels = np.memmap(val_label_path, dtype=np.int32, mode="r")
        validation_sha256 = sha256(args.validation)
    model = FuzeAIModel(config).to(device="cpu")
    optimizer = torch.optim.AdamW(model.parameters(), lr=args.learning_rate, weight_decay=args.weight_decay, betas=(0.9, 0.95), foreach=False)
    start_step = 0
    best_eval = math.inf
    training_settings = {
        "steps": args.steps,
        "learning_rate": args.learning_rate,
        "min_learning_rate": args.min_learning_rate,
        "weight_decay": args.weight_decay,
        "warmup_steps": args.warmup_steps,
        "gradient_clip": args.gradient_clip,
        "batch_size": args.batch_size,
        "grad_accum": args.grad_accum,
        "seed": args.seed,
    }

    def lr_factor(step: int) -> float:
        if args.warmup_steps and step < args.warmup_steps:
            return max(1e-8, (step + 1) / args.warmup_steps)
        decay_steps = max(1, args.steps - args.warmup_steps)
        progress = min(1.0, max(0.0, (step - args.warmup_steps) / decay_steps))
        cosine = 0.5 * (1.0 + math.cos(math.pi * progress))
        floor = args.min_learning_rate / args.learning_rate
        return floor + (1.0 - floor) * cosine

    scheduler = torch.optim.lr_scheduler.LambdaLR(optimizer, lr_factor)
    if args.resume:
        checkpoint = torch.load(args.resume, map_location="cpu", weights_only=False)
        if checkpoint.get("config") != config.to_dict():
            raise SystemExit("resume checkpoint model config does not match requested preset/tokenizer/sequence length")
        if checkpoint.get("train_sha256") != sha256(args.train) or checkpoint.get("tokenizer_sha256") != sha256(args.tokenizer):
            raise SystemExit("resume checkpoint data or tokenizer hash does not match current inputs")
        if checkpoint.get("validation_sha256") != validation_sha256:
            raise SystemExit("resume checkpoint validation split does not match current inputs")
        if checkpoint.get("training_settings") != training_settings:
            raise SystemExit("resume checkpoint training settings differ; resume with the original schedule and batch settings")
        model.load_state_dict(checkpoint["model"])
        optimizer.load_state_dict(checkpoint["optimizer"])
        scheduler.load_state_dict(checkpoint["scheduler"])
        start_step = int(checkpoint["step"])
        best_eval = float(checkpoint.get("best_eval_loss", math.inf))
        torch.set_rng_state(checkpoint["torch_rng_state"])
        np_rng.bit_generator.state = checkpoint["numpy_rng_state"]
        random.setstate(checkpoint["python_rng_state"])

    manifest = {
        "model": "FuzeAI",
        **run_identity,
        "parameter_count": model.parameter_count(),
        "device": "cpu",
        "cpu_threads": args.cpu_threads,
        "train_path": str(args.train.resolve()),
        "tokenizer_path": str(args.tokenizer.resolve()),
        "token_count": token_count,
        "validation_path": str(args.validation.resolve()) if args.validation else None,
    }
    run_manifest_path.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(manifest, indent=2))

    model.train()
    started = time.perf_counter()
    running_loss = 0.0
    for step in range(start_step, args.steps):
        optimizer.zero_grad(set_to_none=True)
        micro_losses = []
        for _ in range(args.grad_accum):
            x, y = sample_batch(tokens, labels, args.seq_len, args.batch_size, np_rng)
            output = model(x, labels=y)
            loss = output["loss"]
            if not torch.isfinite(loss):
                raise RuntimeError(f"non-finite training loss at step {step + 1}")
            (loss / args.grad_accum).backward()
            micro_losses.append(float(loss.detach().item()))
        torch.nn.utils.clip_grad_norm_(model.parameters(), args.gradient_clip)
        optimizer.step()
        scheduler.step()
        step_number = step + 1
        mean_loss = sum(micro_losses) / len(micro_losses)
        running_loss += mean_loss

        if step_number % args.log_every == 0:
            elapsed = time.perf_counter() - started
            print(json.dumps({
                "step": step_number,
                "loss": round(mean_loss, 6),
                "mean_recent_loss": round(running_loss / args.log_every, 6),
                "learning_rate": scheduler.get_last_lr()[0],
                "elapsed_seconds": round(elapsed, 2),
                "tokens_per_step": args.batch_size * args.grad_accum * args.seq_len,
                "device": "cpu",
            }))
            running_loss = 0.0

        eval_loss = None
        if validation_tokens is not None and validation_labels is not None and args.eval_every and step_number % args.eval_every == 0:
            eval_loss = evaluate(model, validation_tokens, validation_labels, args.seq_len, args.eval_batches, np_rng)
            print(json.dumps({"step": step_number, "validation_loss": round(eval_loss, 6)}))
            if eval_loss < best_eval:
                best_eval = eval_loss
                atomic_checkpoint(args.output_dir / "best.pt", {
                    "step": step_number, "config": config.to_dict(), "model": model.state_dict(),
                    "optimizer": optimizer.state_dict(), "scheduler": scheduler.state_dict(),
                    "best_eval_loss": best_eval, "train_sha256": sha256(args.train),
                    "validation_sha256": validation_sha256, "training_settings": training_settings, "tokenizer_sha256": sha256(args.tokenizer), "torch_rng_state": torch.get_rng_state(),
                    "numpy_rng_state": np_rng.bit_generator.state, "python_rng_state": random.getstate(),
                })

        if step_number % args.checkpoint_every == 0 or step_number == args.steps:
            payload = {
                "step": step_number, "config": config.to_dict(), "model": model.state_dict(),
                "optimizer": optimizer.state_dict(), "scheduler": scheduler.state_dict(),
                "best_eval_loss": best_eval, "train_sha256": sha256(args.train),
                "validation_sha256": validation_sha256, "tokenizer_sha256": sha256(args.tokenizer), "torch_rng_state": torch.get_rng_state(),
                "numpy_rng_state": np_rng.bit_generator.state, "python_rng_state": random.getstate(),
            }
            atomic_checkpoint(args.output_dir / f"checkpoint-step-{step_number:08d}.pt", payload)
            atomic_checkpoint(args.output_dir / "latest.pt", payload)

    print(json.dumps({
        "status": "training_steps_completed",
        "completed_steps": args.steps,
        "best_eval_loss": None if math.isinf(best_eval) else best_eval,
        "latest_checkpoint": str((args.output_dir / "latest.pt").resolve()),
        "elapsed_seconds": round(time.perf_counter() - started, 2),
        "warning": "This is not evidence of coding quality. Run the frozen coding evaluation and executable fixture checks.",
    }, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
