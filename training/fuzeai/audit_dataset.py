#!/usr/bin/env python3
"""Audit FuzeAI supervised fine-tuning JSONL without modifying source data.

Uses only the Python standard library. Heuristic findings are review flags, not
proof that an example is unsafe or incorrect.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from collections import Counter
from pathlib import Path
from typing import Any

SECRET_PATTERNS = {
    "private_key": re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----"),
    "github_token": re.compile(r"\bgh[pousr]_[A-Za-z0-9]{20,}\b"),
    "openai_key": re.compile(r"\bsk-[A-Za-z0-9_-]{20,}\b"),
    "aws_access_key": re.compile(r"\bAKIA[0-9A-Z]{16}\b"),
    "generic_assignment": re.compile(r"(?i)\b(?:api[_-]?key|secret|password|token)\s*[:=]\s*['\"][^'\"]{12,}['\"]"),
}
TRAVERSAL = re.compile(r"(?<![A-Za-z0-9])(?:\.\./|\.\.\\)")
TRUNCATION = re.compile(r"(?i)(?:\[truncated\]|<truncated>|TODO:|FIXME:|insert (?:code|implementation) here)")


def digest(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def estimate_tokens(text: str) -> int:
    # Reproducible rough estimate only; not a substitute for the model tokenizer.
    return max(1, (len(text) + 3) // 4)


def inspect_record(record: Any, line_number: int) -> tuple[list[str], list[str], str | None, int]:
    errors: list[str] = []
    flags: list[str] = []
    if not isinstance(record, dict):
        return ["top_level_not_object"], flags, None, 0

    messages = record.get("messages")
    if not isinstance(messages, list) or not messages:
        return ["messages_missing_or_not_nonempty_array"], flags, None, 0

    normalized: list[dict[str, str]] = []
    total_chars = 0
    for index, message in enumerate(messages):
        if not isinstance(message, dict):
            errors.append(f"message_{index}_not_object")
            continue
        role = message.get("role")
        content = message.get("content")
        if not isinstance(role, str) or role not in {"system", "user", "assistant"}:
            errors.append(f"message_{index}_unsupported_role")
            role = "invalid"
        if not isinstance(content, str) or not content.strip():
            errors.append(f"message_{index}_empty_or_nonstring_content")
            continue
        normalized.append({"role": role, "content": content})
        total_chars += len(content)

        for name, pattern in SECRET_PATTERNS.items():
            if pattern.search(content):
                flags.append(f"possible_secret:{name}")
        if TRAVERSAL.search(content):
            flags.append("mentions_path_traversal_pattern")
        if TRUNCATION.search(content):
            flags.append("possible_placeholder_or_truncation")

    roles = [item["role"] for item in normalized]
    seen_user = False
    for index, role in enumerate(roles):
        if role == "system" and index != 0:
            errors.append("system_message_not_first")
        if role == "user":
            seen_user = True
        if role == "assistant" and not seen_user:
            errors.append("assistant_before_user")
    if not any(role == "user" for role in roles):
        errors.append("no_user_message")
    if not roles or roles[-1] != "assistant":
        errors.append("assistant_target_not_last")
    if roles.count("assistant") < 1:
        errors.append("no_assistant_target")
    if not isinstance(record.get("metadata", {}), dict):
        errors.append("metadata_not_object")

    canonical = json.dumps(normalized, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    return errors, sorted(set(flags)), hashlib.sha256(canonical.encode("utf-8")).hexdigest(), estimate_tokens("".join(m["content"] for m in normalized))


def validate_edit_files(files: Any) -> list[str]:
    errors: list[str] = []
    if isinstance(files, dict):
        entries = [{"path": path, "content": content} for path, content in files.items()]
    elif isinstance(files, list):
        entries = files
    else:
        return ["assistant_target_files_not_array_or_object"]
    if not entries:
        return ["assistant_target_edit_without_files"]

    for index, item in enumerate(entries):
        if not isinstance(item, dict):
            errors.append(f"assistant_target_file_{index}_not_object")
            continue
        path = item.get("path", item.get("file", item.get("filename")))
        if not isinstance(path, str) or not path.strip():
            errors.append(f"assistant_target_file_{index}_empty_path")
        else:
            portable = path.strip().replace("\\", "/")
            if portable.startswith("/") or ":" in portable or "\x00" in portable or any(part == ".." for part in portable.split("/")):
                errors.append(f"assistant_target_file_{index}_unsafe_path")
        action = item.get("action", item.get("operation", "modify"))
        if not isinstance(action, str) or action not in {"create", "modify", "delete"}:
            errors.append(f"assistant_target_file_{index}_invalid_action")
        if isinstance(action, str) and action in {"create", "modify"} and "content" not in item and "code" not in item:
            errors.append(f"assistant_target_file_{index}_missing_content")
        content = item.get("content", item.get("code", ""))
        if not isinstance(content, str):
            errors.append(f"assistant_target_file_{index}_content_not_string")
        elif action == "delete" and content:
            errors.append(f"assistant_target_file_{index}_delete_has_content")
    return errors


def validate_structured_assistant_target(content: str) -> list[str]:
    candidate = content.strip()
    if candidate.startswith("```json"):
        candidate = candidate[len("```json"):].strip()
        if candidate.endswith("```"):
            candidate = candidate[:-3].strip()
    elif not candidate.startswith("{"):
        return []

    try:
        target = json.loads(candidate)
    except json.JSONDecodeError:
        return ["assistant_target_invalid_json"]
    if not isinstance(target, dict):
        return ["assistant_target_not_object"]

    response_type = target.get("type")
    if response_type is None:
        response_type = "edit" if any(key in target for key in ("files", "changes", "edits", "patches")) else "chat"
    if not isinstance(response_type, str):
        return ["assistant_target_invalid_type"]
    response_type = response_type.strip().lower()
    if response_type in {"edits", "change", "changes", "patch", "patches", "code"}:
        response_type = "edit"
    if response_type in {"text", "answer", "message", "response"}:
        response_type = "chat"
    if response_type not in {"chat", "edit"}:
        return ["assistant_target_unsupported_type"]

    errors: list[str] = []
    if response_type == "chat":
        text_values = (target.get("response"), target.get("message"), target.get("explanation"))
        if not any(isinstance(value, str) and value.strip() for value in text_values):
            errors.append("assistant_target_chat_without_text")
    files = target.get("files", target.get("changes", target.get("edits", target.get("patches"))))
    if response_type == "edit" or files:
        errors.extend(validate_edit_files(files))
    return errors


def nested_project_value(record: Any, field: str) -> str | None:
    value = record
    for part in field.split("."):
        if not part or not isinstance(value, dict):
            return None
        value = value.get(part)
    if value is None or isinstance(value, (dict, list)):
        return None
    normalized = str(value).strip()
    return normalized or None


def split_project_values(path: Path, field: str) -> tuple[dict[str, int], int]:
    projects: dict[str, int] = {}
    missing = 0
    with path.open("r", encoding="utf-8-sig", errors="replace") as stream:
        for line_number, raw_line in enumerate(stream, 1):
            if not raw_line.strip():
                continue
            try:
                record = json.loads(raw_line)
            except json.JSONDecodeError:
                continue
            errors, _, _, _ = inspect_record(record, line_number)
            if not errors:
                assistant_messages = [message for message in record.get("messages", []) if isinstance(message, dict) and message.get("role") == "assistant" and isinstance(message.get("content"), str)]
                if assistant_messages:
                    errors.extend(validate_structured_assistant_target(assistant_messages[-1]["content"]))
            if not errors:
                project = nested_project_value(record, field)
                if project:
                    projects.setdefault(project, line_number)
                else:
                    missing += 1
    return projects, missing


def split_fingerprints(path: Path) -> dict[str, int]:
    fingerprints: dict[str, int] = {}
    with path.open("r", encoding="utf-8-sig", errors="replace") as stream:
        for line_number, raw_line in enumerate(stream, 1):
            if not raw_line.strip():
                continue
            try:
                record = json.loads(raw_line)
            except json.JSONDecodeError:
                continue
            errors, _, fingerprint, _ = inspect_record(record, line_number)
            if not errors:
                assistant_messages = [message for message in record.get("messages", []) if isinstance(message, dict) and message.get("role") == "assistant" and isinstance(message.get("content"), str)]
                if assistant_messages:
                    errors.extend(validate_structured_assistant_target(assistant_messages[-1]["content"]))
            if not errors and fingerprint:
                fingerprints.setdefault(fingerprint, line_number)
    return fingerprints


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("input", type=Path, help="Source JSONL; never modified")
    parser.add_argument("--out-dir", type=Path, default=Path("fuzeai-audit-report"))
    parser.add_argument("--compare-split", action="append", type=Path, default=[], help="Other split JSONL file; may be supplied more than once to detect exact cross-split leakage")
    parser.add_argument("--project-field", help="Dotted metadata field identifying a project, e.g. metadata.project_id; enables project-level split leakage checks")
    args = parser.parse_args()

    source = args.input.expanduser().resolve()
    if not source.is_file():
        parser.error(f"input file does not exist: {source}")
    out_dir = args.out_dir.expanduser().resolve()
    out_dir.mkdir(parents=True, exist_ok=True)

    counts: Counter[str] = Counter()
    duplicate_lines: dict[str, int] = {}
    rejected: list[dict[str, Any]] = []
    flagged: list[dict[str, Any]] = []
    line_count = 0
    token_estimates: list[int] = []
    valid_records = 0
    cross_split_overlaps: list[dict[str, Any]] = []
    cross_project_overlaps: list[dict[str, Any]] = []
    source_projects: dict[str, int] = {}
    comparison_paths = [path.expanduser().resolve() for path in args.compare_split]
    for comparison_path in comparison_paths:
        if not comparison_path.is_file():
            parser.error(f"comparison split does not exist: {comparison_path}")

    with source.open("r", encoding="utf-8-sig", errors="replace") as stream:
        for line_number, raw_line in enumerate(stream, 1):
            if not raw_line.strip():
                counts["blank_lines"] += 1
                rejected.append({"line": line_number, "reasons": ["blank_line"], "raw_sha256": hashlib.sha256(raw_line.encode()).hexdigest()})
                continue
            line_count += 1
            try:
                record = json.loads(raw_line)
            except json.JSONDecodeError as exc:
                counts["invalid_json"] += 1
                rejected.append({"line": line_number, "reasons": [f"invalid_json:{exc.msg}"], "raw_sha256": hashlib.sha256(raw_line.encode()).hexdigest()})
                continue

            errors, flags, fingerprint, tokens = inspect_record(record, line_number)
            if not errors:
                assistant_messages = [message for message in record.get("messages", []) if isinstance(message, dict) and message.get("role") == "assistant" and isinstance(message.get("content"), str)]
                if assistant_messages:
                    errors.extend(validate_structured_assistant_target(assistant_messages[-1]["content"]))
            if not errors and args.project_field:
                project = nested_project_value(record, args.project_field)
                if project is None:
                    counts["missing_project_field"] += 1
                else:
                    source_projects.setdefault(project, line_number)
            if errors:
                counts["schema_invalid"] += 1
                rejected.append({"line": line_number, "reasons": errors, "raw_sha256": hashlib.sha256(raw_line.encode()).hexdigest()})
            else:
                valid_records += 1
                counts["schema_valid"] += 1
                token_estimates.append(tokens)
                if fingerprint:
                    if fingerprint in duplicate_lines:
                        counts["duplicate_after_first"] += 1
                        rejected.append({"line": line_number, "reasons": [f"duplicate_of_line:{duplicate_lines[fingerprint]}"], "raw_sha256": hashlib.sha256(raw_line.encode()).hexdigest()})
                    else:
                        duplicate_lines[fingerprint] = line_number
            if flags:
                counts["records_with_review_flags"] += 1
                flagged.append({"line": line_number, "flags": flags, "raw_sha256": hashlib.sha256(raw_line.encode()).hexdigest()})

    for comparison_path in comparison_paths:
        comparison = split_fingerprints(comparison_path)
        for fingerprint, source_line in duplicate_lines.items():
            if fingerprint in comparison:
                cross_split_overlaps.append({
                    "source_line": source_line,
                    "comparison_path": str(comparison_path),
                    "comparison_line": comparison[fingerprint],
                    "fingerprint_sha256": fingerprint,
                })
        if args.project_field:
            comparison_projects, missing_projects = split_project_values(comparison_path, args.project_field)
            if missing_projects:
                counts["comparison_missing_project_field"] += missing_projects
            for project, source_line in source_projects.items():
                if project in comparison_projects:
                    cross_project_overlaps.append({
                        "project": project,
                        "source_line": source_line,
                        "comparison_path": str(comparison_path),
                        "comparison_line": comparison_projects[project],
                    })

    report = {
        "report_version": 2,
        "cross_split_overlap_count": len(cross_split_overlaps),
        "project_field": args.project_field,
        "cross_project_overlap_count": len(cross_project_overlaps),
        "compared_split_paths": [str(path) for path in comparison_paths],
        "source_path": str(source),
        "source_sha256": digest(source),
        "nonblank_jsonl_lines": line_count,
        "valid_schema_records_before_deduplication": valid_records,
        "unique_valid_records": len(duplicate_lines),
        "counts": dict(sorted(counts.items())),
        "estimated_tokens_per_record": {
            "method": "ceil(character_count / 4); rough estimate, not tokenizer output",
            "min": min(token_estimates) if token_estimates else None,
            "median": sorted(token_estimates)[len(token_estimates) // 2] if token_estimates else None,
            "p95": sorted(token_estimates)[min(len(token_estimates) - 1, int(len(token_estimates) * 0.95))] if token_estimates else None,
            "max": max(token_estimates) if token_estimates else None,
        },
        "limitations": [
            "Duplicate detection is exact over normalized messages, not semantic near-duplicate detection.",
            "Secret, traversal, and truncation findings are heuristics requiring human review.",
            "This schema audit cannot establish factual correctness, compilability, task success, or benchmark leakage.",
            "Exact conversation overlap is checked only for split files explicitly supplied with --compare-split.",
            "Project-level leakage is checked only when --project-field identifies the correct project metadata field.",
            "Semantic near-duplicates and benchmark-answer leakage require additional review.",
        ],
    }
    (out_dir / "dataset_report.json").write_text(json.dumps(report, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    (out_dir / "rejected_rows.jsonl").write_text("".join(json.dumps(row, ensure_ascii=False) + "\n" for row in rejected), encoding="utf-8")
    (out_dir / "review_flags.jsonl").write_text("".join(json.dumps(row, ensure_ascii=False) + "\n" for row in flagged), encoding="utf-8")
    (out_dir / "cross_split_duplicates.jsonl").write_text("".join(json.dumps(row, ensure_ascii=False) + "\n" for row in cross_split_overlaps), encoding="utf-8")
    (out_dir / "cross_project_duplicates.jsonl").write_text("".join(json.dumps(row, ensure_ascii=False) + "\n" for row in cross_project_overlaps), encoding="utf-8")
    print(json.dumps(report, indent=2, ensure_ascii=False))
    print(f"\nWrote reports to: {out_dir}")
    return 1 if counts["invalid_json"] or counts["schema_invalid"] or counts["missing_project_field"] or counts["comparison_missing_project_field"] or cross_split_overlaps or cross_project_overlaps else 0


if __name__ == "__main__":
    sys.exit(main())
