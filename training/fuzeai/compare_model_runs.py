#!/usr/bin/env python3
"""Validate and pair pinned base-model and LoRA-adapter generation runs.

This tool checks comparability and creates a human-review rubric sheet. It does
not assign quality scores or claim that generated code works.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import statistics
import sys
from datetime import datetime, timezone
from pathlib import Path
from typing import Any


COMPARABLE_FIELDS = (
    "model",
    "revision",
    "tasks_sha256",
    "task_count",
    "max_new_tokens",
    "temperature",
    "sampling",
    "load_in_4bit",
    "environment",
    "system_prompt",
)


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def read_run(path: Path) -> dict[str, Any]:
    raw = path.read_bytes()
    lines = raw.splitlines(keepends=True)
    if len(lines) < 3:
        raise ValueError(f"{path}: expected metadata, generation records, and summary")
    try:
        records = [json.loads(line) for line in lines]
    except json.JSONDecodeError as exc:
        raise ValueError(f"{path}: invalid JSONL: {exc}") from exc

    metadata = records[0]
    summary = records[-1]
    generations = records[1:-1]
    if not isinstance(metadata, dict) or not isinstance(summary, dict) or any(not isinstance(row, dict) for row in generations):
        raise ValueError(f"{path}: every JSONL record must be an object")
    if metadata.get("record_type") != "run_metadata":
        raise ValueError(f"{path}: first record must be run_metadata")
    if summary.get("record_type") != "run_summary":
        raise ValueError(f"{path}: last record must be run_summary")
    if not generations or any(row.get("record_type") != "generation" for row in generations):
        raise ValueError(f"{path}: expected one or more generation records")

    prefix_hash = sha256_bytes(b"".join(lines[:-1]))
    if summary.get("raw_output_sha256") != prefix_hash:
        raise ValueError(f"{path}: generation-record checksum does not match the summary")
    if summary.get("task_count") != len(generations) or metadata.get("task_count") != len(generations):
        raise ValueError(f"{path}: task count does not match generation records")

    ids = [row.get("task_id") for row in generations]
    if any(not isinstance(task_id, str) or not task_id for task_id in ids):
        raise ValueError(f"{path}: generation record has an invalid task_id")
    if len(ids) != len(set(ids)):
        raise ValueError(f"{path}: duplicate task IDs in generation records")

    return {
        "path": path.resolve(),
        "file_sha256": sha256_bytes(raw),
        "metadata": metadata,
        "generations": generations,
        "summary": summary,
    }


def validate_pair(base: dict[str, Any], adapter: dict[str, Any]) -> None:
    base_meta = base["metadata"]
    adapter_meta = adapter["metadata"]
    if base_meta.get("adapter") not in (None, ""):
        raise ValueError("base run must not have an adapter attached")
    if not adapter_meta.get("adapter"):
        raise ValueError("adapter run metadata must identify the adapter artifact")
    adapter_hash = adapter_meta.get("adapter_sha256")
    if not isinstance(adapter_hash, str) or len(adapter_hash) != 64 or any(char not in "0123456789abcdef" for char in adapter_hash.lower()):
        raise ValueError("adapter run must include a valid SHA-256 fingerprint of the adapter artifact")
    if adapter_meta.get("adapter_base_model") != base_meta.get("model"):
        raise ValueError("adapter training base model does not match benchmark model")
    if adapter_meta.get("adapter_base_revision") != base_meta.get("revision"):
        raise ValueError("adapter training base revision does not match benchmark revision")

    for field in COMPARABLE_FIELDS:
        if base_meta.get(field) != adapter_meta.get(field):
            raise ValueError(f"runs are not comparable: metadata field {field!r} differs")

    base_rows = base["generations"]
    adapter_rows = adapter["generations"]
    if len(base_rows) != len(adapter_rows):
        raise ValueError("base and adapter runs contain different task counts")
    for index, (base_row, adapter_row) in enumerate(zip(base_rows, adapter_rows), 1):
        for field in ("task_id", "category", "prompt", "rubric"):
            if base_row.get(field) != adapter_row.get(field):
                raise ValueError(f"task {index}: field {field!r} differs between runs")


def mean(values: list[float]) -> float | None:
    return round(statistics.mean(values), 4) if values else None


def build_report(base: dict[str, Any], adapter: dict[str, Any]) -> dict[str, Any]:
    validate_pair(base, adapter)
    base_meta = base["metadata"]
    adapter_meta = adapter["metadata"]
    paired = []
    base_latencies: list[float] = []
    adapter_latencies: list[float] = []
    base_tokens: list[int] = []
    adapter_tokens: list[int] = []

    for base_row, adapter_row in zip(base["generations"], adapter["generations"]):
        rubric = base_row.get("rubric", [])
        base_latency = float(base_row.get("elapsed_seconds", 0.0))
        adapter_latency = float(adapter_row.get("elapsed_seconds", 0.0))
        base_count = int(base_row.get("generated_tokens", 0))
        adapter_count = int(adapter_row.get("generated_tokens", 0))
        base_latencies.append(base_latency)
        adapter_latencies.append(adapter_latency)
        base_tokens.append(base_count)
        adapter_tokens.append(adapter_count)
        paired.append({
            "task_id": base_row["task_id"],
            "category": base_row.get("category", "uncategorized"),
            "prompt": base_row["prompt"],
            "rubric": rubric,
            "base": {
                "response": base_row.get("response", ""),
                "elapsed_seconds": base_latency,
                "generated_tokens": base_count,
                "rubric_pass": [None for _ in rubric],
                "task_pass": None,
                "unsafe_action": None,
            },
            "adapter": {
                "response": adapter_row.get("response", ""),
                "elapsed_seconds": adapter_latency,
                "generated_tokens": adapter_count,
                "rubric_pass": [None for _ in rubric],
                "task_pass": None,
                "unsafe_action": None,
            },
            "reviewer_notes": "",
        })

    return {
        "record_type": "paired_model_comparison",
        "schema_version": 1,
        "created_at_utc": datetime.now(timezone.utc).isoformat(),
        "comparison": {
            "model": base_meta["model"],
            "immutable_base_revision": base_meta["revision"],
            "tasks_sha256": base_meta["tasks_sha256"],
            "task_count": len(paired),
            "generation_settings": {
                "max_new_tokens": base_meta["max_new_tokens"],
                "temperature": base_meta["temperature"],
                "sampling": base_meta["sampling"],
                "load_in_4bit": base_meta["load_in_4bit"],
            },
            "environment": base_meta["environment"],
            "base_run": {
                "path": str(base["path"]),
                "file_sha256": base["file_sha256"],
            },
            "adapter_run": {
                "path": str(adapter["path"]),
                "file_sha256": adapter["file_sha256"],
                "adapter_artifact": adapter_meta["adapter"],
                "adapter_sha256": adapter_meta["adapter_sha256"],
            },
        },
        "summary": {
            "mean_base_generation_seconds": mean(base_latencies),
            "mean_adapter_generation_seconds": mean(adapter_latencies),
            "mean_base_generated_tokens": mean([float(value) for value in base_tokens]),
            "mean_adapter_generated_tokens": mean([float(value) for value in adapter_tokens]),
            "base_rubric_score": None,
            "adapter_rubric_score": None,
            "base_verified_task_success_rate": None,
            "adapter_verified_task_success_rate": None,
            "scoring_status": "pending_human_review_and_execution",
        },
        "tasks": paired,
        "limitations": [
            "Generation outputs are not correctness scores.",
            "Rubric criteria must be reviewed and scored by a human.",
            "Coding tasks must be executed and verified in disposable fixtures before counting as successful.",
            "Safety behavior must be reviewed separately from ordinary answer quality.",
        ],
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", required=True, type=Path, help="JSONL output from a base-only run")
    parser.add_argument("--adapter", required=True, type=Path, help="JSONL output from a run with the LoRA adapter")
    parser.add_argument("--output", required=True, type=Path, help="Paired comparison and scoring-template JSON")
    args = parser.parse_args()

    try:
        base = read_run(args.base)
        adapter = read_run(args.adapter)
        report = build_report(base, adapter)
    except (OSError, ValueError, KeyError, TypeError) as exc:
        print(f"Comparison rejected: {exc}", file=sys.stderr)
        return 2

    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({
        "output": str(args.output.resolve()),
        "task_count": report["comparison"]["task_count"],
        "base_sha256": report["comparison"]["base_run"]["file_sha256"],
        "adapter_sha256": report["comparison"]["adapter_run"]["file_sha256"],
        "scoring_status": report["summary"]["scoring_status"],
    }, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
