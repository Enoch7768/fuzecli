#!/usr/bin/env python3
"""Create deterministic group-separated FuzeAI train/validation/test splits."""
from __future__ import annotations

import argparse
import hashlib
import json
import math
import random
import sys
from collections import defaultdict
from pathlib import Path
from typing import Any

from audit_dataset import inspect_record, nested_group_value, validate_structured_assistant_target


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def assign_groups(
    groups: dict[str, list[str]],
    ratios: dict[str, float],
    seed: int,
) -> dict[str, list[str]]:
    names = list(groups)
    random.Random(seed).shuffle(names)
    names.sort(key=lambda name: len(groups[name]), reverse=True)
    if len(names) < 3:
        raise ValueError("at least three distinct group IDs are required for group-separated splits")

    total_records = sum(len(rows) for rows in groups.values())
    targets = {name: total_records * ratio for name, ratio in ratios.items()}
    assignments = {name: [] for name in ratios}
    current = {name: 0 for name in ratios}
    split_names = list(ratios)

    for group, split in zip(names[:3], split_names):
        assignments[split].append(group)
        current[split] += len(groups[group])

    for group in names[3:]:
        deficits = {split: targets[split] - current[split] for split in split_names}
        chosen = max(split_names, key=lambda split: (deficits[split], -split_names.index(split)))
        assignments[chosen].append(group)
        current[chosen] += len(groups[group])

    return assignments


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("input", type=Path, help="Source training JSONL; never modified")
    parser.add_argument("--group-field", required=True, help="Dotted metadata field identifying the source group")
    parser.add_argument("--out-dir", required=True, type=Path)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--train-ratio", type=float, default=0.8)
    parser.add_argument("--validation-ratio", type=float, default=0.1)
    parser.add_argument("--test-ratio", type=float, default=0.1)
    parser.add_argument("--overwrite", action="store_true", help="Replace existing split outputs")
    args = parser.parse_args()

    ratios = {
        "train": args.train_ratio,
        "validation": args.validation_ratio,
        "test": args.test_ratio,
    }
    if any(not math.isfinite(value) or value <= 0 for value in ratios.values()) or abs(sum(ratios.values()) - 1.0) > 1e-6:
        parser.error("train, validation, and test ratios must all be positive and sum to 1")

    source = args.input.expanduser().resolve()
    if not source.is_file():
        parser.error(f"input file does not exist: {source}")
    out_dir = args.out_dir.expanduser().resolve()
    output_paths = {name: out_dir / f"{name}.jsonl" for name in ratios}
    if source in output_paths.values():
        parser.error("output split path must never overwrite the source dataset")
    existing = [path for path in [*output_paths.values(), out_dir / "split_manifest.json"] if path.exists()]
    if existing and not args.overwrite:
        parser.error(f"split output already exists; use --overwrite to replace: {existing[0]}")

    groups: dict[str, list[str]] = defaultdict(list)
    fingerprints: dict[str, int] = {}
    line_count = 0
    with source.open("r", encoding="utf-8-sig", errors="replace") as stream:
        for line_number, raw_line in enumerate(stream, 1):
            if not raw_line.strip():
                continue
            line_count += 1
            try:
                record: Any = json.loads(raw_line)
            except json.JSONDecodeError as exc:
                parser.error(f"invalid JSON on line {line_number}: {exc.msg}")
            errors, _, fingerprint, _ = inspect_record(record, line_number)
            if not errors:
                assistant_messages = [
                    message for message in record.get("messages", [])
                    if isinstance(message, dict)
                    and message.get("role") == "assistant"
                    and isinstance(message.get("content"), str)
                ]
                if assistant_messages:
                    errors.extend(validate_structured_assistant_target(assistant_messages[-1]["content"]))
            if errors:
                parser.error(f"invalid training record on line {line_number}: {', '.join(errors)}")
            group = nested_group_value(record, args.group_field)
            if group is None:
                parser.error(f"missing group field {args.group_field!r} on line {line_number}")
            if fingerprint:
                if fingerprint in fingerprints:
                    parser.error(f"duplicate conversation on line {line_number}; first seen on line {fingerprints[fingerprint]}")
                fingerprints[fingerprint] = line_number
            groups[group].append(raw_line.rstrip("\r\n"))

    if line_count == 0:
        parser.error("source dataset contains no nonblank records")
    try:
        assignments = assign_groups(dict(groups), ratios, args.seed)
    except ValueError as exc:
        parser.error(str(exc))

    split_rows: dict[str, list[str]] = {name: [] for name in ratios}
    for split, assigned_groups in assignments.items():
        for group in assigned_groups:
            split_rows[split].extend(groups[group])

    out_dir.mkdir(parents=True, exist_ok=True)
    for name, path in output_paths.items():
        payload = "".join(row + "\n" for row in split_rows[name])
        temporary = path.with_suffix(path.suffix + ".tmp")
        temporary.write_text(payload, encoding="utf-8")
        temporary.replace(path)

    manifest = {
        "manifest_version": 1,
        "source_path": str(source),
        "source_sha256": sha256(source),
        "group_field": args.group_field,
        "seed": args.seed,
        "requested_ratios": ratios,
        "source_records": line_count,
        "source_groups": len(groups),
        "splits": {
            name: {
                "records": len(split_rows[name]),
                "groups": len(assignments[name]),
                "actual_record_ratio": round(len(split_rows[name]) / line_count, 6),
                "group_ids": assignments[name],
                "path": str(output_paths[name]),
                "sha256": sha256(output_paths[name]),
            }
            for name in ratios
        },
        "limitations": [
            "Groups are kept wholly within one split; record ratios may differ from requested ratios when group sizes are uneven.",
            "The split is deterministic for the same input order, seed, group field, and ratios.",
            "This tool does not establish semantic independence between groups or prevent benchmark-answer leakage.",
        ],
    }
    manifest_path = out_dir / "split_manifest.json"
    manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(manifest, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
