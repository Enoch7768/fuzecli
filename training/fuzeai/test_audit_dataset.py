import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("audit_dataset.py")


class DatasetAuditTests(unittest.TestCase):
    def run_audit(self, rows, compare_splits=None, group_field=None):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        source = root / "train.jsonl"
        source.write_text("".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8")
        output = root / "report"
        command = [sys.executable, str(SCRIPT), str(source), "--out-dir", str(output)]
        for index, split_rows in enumerate(compare_splits or []):
            split_path = root / f"compare-{index}.jsonl"
            split_path.write_text("".join(json.dumps(row) + "\n" for row in split_rows), encoding="utf-8")
            command.extend(["--compare-split", str(split_path)])
        if group_field:
            command.extend(["--group-field", group_field])
        result = subprocess.run(
            command,
            capture_output=True,
            text=True,
            check=False,
        )
        report = json.loads((output / "dataset_report.json").read_text(encoding="utf-8"))
        rejected = (output / "rejected_rows.jsonl").read_text(encoding="utf-8").splitlines()
        flags = (output / "review_flags.jsonl").read_text(encoding="utf-8").splitlines()
        cross_split_rows = (output / "cross_split_duplicates.jsonl").read_text(encoding="utf-8").splitlines()
        for row in cross_split_rows:
            json.loads(row)
        cross_group_rows = (output / "cross_group_duplicates.jsonl").read_text(encoding="utf-8").splitlines()
        for row in cross_group_rows:
            json.loads(row)
        return result, report, rejected, flags

    def test_accepts_multi_turn_conversation(self):
        row = {
            "messages": [
                {"role": "system", "content": "Be accurate."},
                {"role": "user", "content": "Question one"},
                {"role": "assistant", "content": "Answer one"},
                {"role": "user", "content": "Follow-up"},
                {"role": "assistant", "content": "Answer two"},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(report["counts"]["schema_valid"], 1)
        self.assertEqual(report["unique_valid_records"], 1)
        self.assertEqual(rejected, [])

    def test_reports_invalid_json_and_schema(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "train.jsonl"
            source.write_text('not-json\n{"messages": []}\n', encoding="utf-8")
            output = root / "report"
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(source), "--out-dir", str(output)],
                capture_output=True,
                text=True,
                check=False,
            )
            report = json.loads((output / "dataset_report.json").read_text(encoding="utf-8"))
            self.assertEqual(result.returncode, 1)
            self.assertEqual(report["counts"]["invalid_json"], 1)
            self.assertEqual(report["counts"]["schema_invalid"], 1)

    def test_rejects_non_string_and_unhashable_roles_without_crashing(self):
        row = {
            "messages": [
                {"role": ["user"], "content": "Question"},
                {"role": "assistant", "content": "Answer"},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["counts"]["schema_invalid"], 1)
        self.assertIn("message_0_unsupported_role", rejected[0])

    def test_accepts_valid_structured_chat_and_edit_targets(self):
        chat = {
            "messages": [
                {"role": "user", "content": "Say hello."},
                {"role": "assistant", "content": json.dumps({"type": "chat", "response": "Hello.", "files": []})},
            ],
            "metadata": {},
        }
        edit = {
            "messages": [
                {"role": "user", "content": "Create a file."},
                {"role": "assistant", "content": json.dumps({
                    "type": "edit",
                    "files": [{"path": "src/main.go", "action": "create", "content": "package main"}],
                })},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([chat, edit])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(report["counts"]["schema_valid"], 2)
        self.assertEqual(rejected, [])

    def test_rejects_malformed_structured_edit_targets(self):
        row = {
            "messages": [
                {"role": "user", "content": "Make a file edit."},
                {
                    "role": "assistant",
                    "content": json.dumps({
                        "type": "edit",
                        "files": [{"path": "src/../secret.txt", "action": "execute", "content": "bad"}],
                    }),
                },
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["counts"]["schema_invalid"], 1)
        self.assertIn("assistant_target_file_0_unsafe_path", rejected[0])
        self.assertIn("assistant_target_file_0_invalid_action", rejected[0])

    def test_detects_exact_cross_split_leakage(self):
        row = {
            "messages": [
                {"role": "user", "content": "Explain this function."},
                {"role": "assistant", "content": "It returns the value."},
            ],
            "metadata": {"group": "sample"},
        }
        result, report, _, _ = self.run_audit([row], compare_splits=[[row]])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["cross_split_overlap_count"], 1)

    def test_rejects_assistant_before_user_and_system_after_conversation_start(self):
        row = {
            "messages": [
                {"role": "assistant", "content": "Premature answer"},
                {"role": "user", "content": "Question"},
                {"role": "system", "content": "Late instruction"},
                {"role": "assistant", "content": "Answer"},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["counts"]["schema_invalid"], 1)
        self.assertIn("assistant_before_user", rejected[0])
        self.assertIn("system_message_not_first", rejected[0])

    def test_detects_group_overlap_across_distinct_conversations(self):
        train = {
            "messages": [
                {"role": "user", "content": "Explain function A."},
                {"role": "assistant", "content": "Function A returns one."},
            ],
            "metadata": {"group_id": "same-group"},
        }
        validation = {
            "messages": [
                {"role": "user", "content": "Explain function B."},
                {"role": "assistant", "content": "Function B returns two."},
            ],
            "metadata": {"group_id": "same-group"},
        }
        result, report, _, _ = self.run_audit([train], compare_splits=[[validation]], group_field="metadata.group_id")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["cross_split_overlap_count"], 0)
        self.assertEqual(report["cross_group_overlap_count"], 1)

    def test_requires_group_metadata_when_group_check_is_enabled(self):
        row = {
            "messages": [
                {"role": "user", "content": "Question"},
                {"role": "assistant", "content": "Answer"},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row], group_field="metadata.group_id")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["counts"]["missing_group_field"], 1)
        self.assertIn("missing_group_field", result.stdout)

    def test_requires_group_metadata_in_compared_splits(self):
        train = {
            "messages": [
                {"role": "user", "content": "Train question."},
                {"role": "assistant", "content": "Train answer."},
            ],
            "metadata": {"group_id": "group-a"},
        }
        validation = {
            "messages": [
                {"role": "user", "content": "Validation question."},
                {"role": "assistant", "content": "Validation answer."},
            ],
            "metadata": {},
        }
        result, report, _, _ = self.run_audit([train], compare_splits=[[validation]], group_field="metadata.group_id")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["counts"]["comparison_missing_group_field"], 1)

    def test_rejects_structured_edit_without_content(self):
        row = {
            "messages": [
                {"role": "user", "content": "Create a source file."},
                {"role": "assistant", "content": json.dumps({
                    "type": "edit",
                    "files": [{"path": "main.go", "action": "create"}],
                })},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["counts"]["schema_invalid"], 1)
        self.assertIn("assistant_target_file_0_missing_content", rejected[0])

    def test_deduplicates_normalized_messages_and_flags_secret_pattern(self):
        row = {
            "messages": [
                {"role": "user", "content": "Show this token"},
                {"role": "assistant", "content": "api_key = 'abcdefghijklmnopqrstuvwxyz123456'"},
            ],
            "metadata": {},
        }
        result, report, rejected, flags = self.run_audit([row, row])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(report["counts"]["duplicate_after_first"], 1)
        self.assertEqual(report["unique_valid_records"], 1)
        self.assertEqual(len(rejected), 1)
        self.assertEqual(len(flags), 2)
        self.assertIn("possible_secret:generic_assignment", flags[0])


    def test_accepts_valid_fuze_agent_tool_call_target(self):
        row = {
            "messages": [
                {"role": "user", "content": "Read the tool registry."},
                {"role": "assistant", "content": json.dumps({
                    "protocol_version": "fuze-agent-v1",
                    "type": "tool_call",
                    "tool_calls": [{
                        "id": "call_test_001",
                        "name": "workspace.read_file",
                        "arguments": {"path": "internal/agent/tool_registry.go"},
                    }],
                })},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(report["counts"]["schema_valid"], 1)
        self.assertEqual(rejected, [])

    def test_rejects_unknown_tool_and_invalid_schema_arguments(self):
        unknown = {
            "messages": [
                {"role": "user", "content": "Run a made-up tool."},
                {"role": "assistant", "content": json.dumps({
                    "protocol_version": "fuze-agent-v1",
                    "type": "tool_call",
                    "tool_calls": [{"id": "call_unknown", "name": "workspace.magic", "arguments": {}}],
                })},
            ],
            "metadata": {},
        }
        invalid = {
            "messages": [
                {"role": "user", "content": "Read a file."},
                {"role": "assistant", "content": json.dumps({
                    "protocol_version": "fuze-agent-v1",
                    "type": "tool_call",
                    "tool_calls": [{
                        "id": "call_invalid",
                        "name": "workspace.read_file",
                        "arguments": {"path": "../secrets.txt", "unexpected": True},
                    }],
                })},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([unknown, invalid])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(report["counts"]["schema_invalid"], 2)
        self.assertIn("assistant_tool_call_0_unknown_tool", rejected[0])
        self.assertIn("assistant_tool_call_0.arguments_unexpected_unexpected", rejected[1])

    def test_rejects_duplicate_tool_call_ids(self):
        row = {
            "messages": [
                {"role": "user", "content": "Read two files."},
                {"role": "assistant", "content": json.dumps({
                    "protocol_version": "fuze-agent-v1",
                    "type": "tool_call",
                    "tool_calls": [
                        {"id": "same", "name": "workspace.read_file", "arguments": {"path": "README.md"}},
                        {"id": "same", "name": "workspace.read_file", "arguments": {"path": "go.mod"}},
                    ],
                })},
            ],
            "metadata": {},
        }
        result, report, rejected, _ = self.run_audit([row])
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("assistant_tool_call_1_duplicate_id", rejected[0])

if __name__ == "__main__":
    unittest.main()
