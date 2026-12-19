#!/usr/bin/env python3
"""Train a byte-level BPE tokenizer from FuzeAI training JSONL.

Only the training split should be supplied. Validation/test data must never be
used to fit the tokenizer.
"""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
from typing import Iterator

from tokenizers import Tokenizer, decoders, models, pre_tokenizers, trainers

SPECIAL_TOKENS = [
    "<|pad|>", "<|unk|>", "<|bos|>", "<|end|>",
    "<|system|>", "<|user|>", "<|assistant|>",
    "<|tool|>", "<|tool_call|>", "<|tool_result|>",
]


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def iter_training_text(path: Path) -> Iterator[str]:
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
                raise ValueError(f"{path}:{line_number}: missing non-empty messages array")
            for index, message in enumerate(messages):
                if not isinstance(message, dict) or message.get("role") not in {"system", "user", "assistant"}:
                    raise ValueError(f"{path}:{line_number}: unsupported message at index {index}")
                content = message.get("content")
                if not isinstance(content, str) or not content.strip():
                    raise ValueError(f"{path}:{line_number}: empty message at index {index}")
                yield content


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--train", required=True, type=Path, help="Audited training-split JSONL")
    parser.add_argument("--output", required=True, type=Path, help="Output tokenizer.json path")
    parser.add_argument("--vocab-size", type=int, default=32_000)
    parser.add_argument("--min-frequency", type=int, default=2)
    args = parser.parse_args()

    if not args.train.is_file():
        parser.error(f"training file does not exist: {args.train}")
    if args.vocab_size < len(SPECIAL_TOKENS) + 256:
        parser.error("vocab-size must leave room for byte-level symbols and special tokens")
    if args.min_frequency < 1:
        parser.error("min-frequency must be positive")
    if args.output.exists():
        parser.error(f"refusing to overwrite tokenizer: {args.output}")

    tokenizer = Tokenizer(models.BPE(unk_token="<|unk|>"))
    tokenizer.pre_tokenizer = pre_tokenizers.ByteLevel(add_prefix_space=False)
    tokenizer.decoder = decoders.ByteLevel()
    trainer = trainers.BpeTrainer(
        vocab_size=args.vocab_size,
        min_frequency=args.min_frequency,
        special_tokens=SPECIAL_TOKENS,
        initial_alphabet=pre_tokenizers.ByteLevel.alphabet(),
        show_progress=True,
    )
    tokenizer.train_from_iterator(iter_training_text(args.train), trainer=trainer)
    args.output.parent.mkdir(parents=True, exist_ok=True)
    tokenizer.save(str(args.output))
    manifest = {
        "tokenizer_file": str(args.output.resolve()),
        "tokenizer_sha256": sha256(args.output),
        "training_file": str(args.train.resolve()),
        "training_file_sha256": sha256(args.train),
        "vocab_size": tokenizer.get_vocab_size(),
        "requested_vocab_size": args.vocab_size,
        "special_tokens": {token: tokenizer.token_to_id(token) for token in SPECIAL_TOKENS},
        "normalizer": None,
        "pre_tokenizer": "ByteLevel(add_prefix_space=false)",
        "training_split_only": True,
    }
    manifest_path = args.output.with_suffix(args.output.suffix + ".manifest.json")
    manifest_path.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(manifest, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
