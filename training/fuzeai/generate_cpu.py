#!/usr/bin/env python3
"""Run local CPU-only inference with a FuzeAI training checkpoint."""
from __future__ import annotations

import argparse
import hashlib
from pathlib import Path

import torch

from model import FuzeAIConfig, FuzeAIModel


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def sample_next_token(logits: torch.Tensor, temperature: float, top_p: float, generator: torch.Generator) -> torch.Tensor:
    if temperature <= 0:
        return torch.argmax(logits, dim=-1, keepdim=True)
    logits = logits / temperature
    if top_p < 1.0:
        sorted_logits, sorted_indices = torch.sort(logits, descending=True, dim=-1)
        sorted_probs = torch.softmax(sorted_logits, dim=-1)
        cumulative = torch.cumsum(sorted_probs, dim=-1)
        remove = cumulative - sorted_probs >= top_p
        sorted_logits = sorted_logits.masked_fill(remove, float("-inf"))
        filtered = torch.full_like(logits, float("-inf"))
        logits = filtered.scatter(-1, sorted_indices, sorted_logits)
    probabilities = torch.softmax(logits, dim=-1)
    return torch.multinomial(probabilities, num_samples=1, generator=generator)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--checkpoint", required=True, type=Path, help="latest.pt, best.pt, or a step checkpoint")
    parser.add_argument("--tokenizer", required=True, type=Path, help="The exact tokenizer.json used during training")
    parser.add_argument("--prompt", help="User prompt; omitted means read one line from stdin")
    parser.add_argument("--system", default="You are FuzeAI, a careful coding specialist. Be accurate, secure, and honest about what has and has not been executed.")
    parser.add_argument("--max-new-tokens", type=int, default=256)
    parser.add_argument("--temperature", type=float, default=0.2)
    parser.add_argument("--top-p", type=float, default=0.9)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--cpu-threads", type=int, default=max(1, min(4, torch.get_num_threads())))
    args = parser.parse_args()

    if not args.checkpoint.is_file() or not args.tokenizer.is_file():
        parser.error("checkpoint and tokenizer files must exist")
    if args.max_new_tokens < 1 or args.temperature < 0 or not 0 < args.top_p <= 1 or args.cpu_threads < 1:
        parser.error("invalid generation settings")

    try:
        from tokenizers import Tokenizer
    except ImportError as exc:
        raise SystemExit("Install tokenizers with: pip install tokenizers") from exc

    torch.set_num_threads(args.cpu_threads)
    checkpoint = torch.load(args.checkpoint, map_location="cpu", weights_only=False)
    tokenizer_hash = sha256(args.tokenizer)
    if checkpoint.get("tokenizer_sha256") != tokenizer_hash:
        raise SystemExit("tokenizer SHA-256 does not match the checkpoint; use the exact training tokenizer")
    tokenizer = Tokenizer.from_file(str(args.tokenizer))
    config = FuzeAIConfig(**checkpoint["config"])
    if tokenizer.get_vocab_size() != config.vocab_size:
        raise SystemExit("tokenizer vocabulary size does not match the model configuration")

    special = {
        "bos": tokenizer.token_to_id("<|bos|>"),
        "end": tokenizer.token_to_id("<|end|>"),
        "system": tokenizer.token_to_id("<|system|>"),
        "user": tokenizer.token_to_id("<|user|>"),
        "assistant": tokenizer.token_to_id("<|assistant|>"),
    }
    if any(value is None for value in special.values()):
        raise SystemExit("tokenizer is missing required FuzeAI conversation tokens")

    prompt = args.prompt if args.prompt is not None else input("You: ")
    if not prompt.strip():
        parser.error("prompt must not be empty")
    ids = [int(special["bos"]), int(special["system"])]
    ids.extend(tokenizer.encode(args.system).ids)
    ids.extend((int(special["end"]), int(special["user"])))
    ids.extend(tokenizer.encode(prompt).ids)
    ids.extend((int(special["end"]), int(special["assistant"])))

    model = FuzeAIModel(config).cpu()
    model.load_state_dict(checkpoint["model"])
    model.eval()
    generator = torch.Generator(device="cpu").manual_seed(args.seed)
    generated: list[int] = []
    end_id = int(special["end"])

    with torch.inference_mode():
        for _ in range(args.max_new_tokens):
            context = ids[-config.max_seq_len:]
            input_ids = torch.tensor([context], dtype=torch.long, device="cpu")
            logits = model(input_ids)["logits"][0, -1]
            next_token = int(sample_next_token(logits, args.temperature, args.top_p, generator).item())
            if next_token == end_id:
                break
            ids.append(next_token)
            generated.append(next_token)

    print(tokenizer.decode(generated, skip_special_tokens=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
