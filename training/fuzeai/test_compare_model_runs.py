import ast
import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("compare_model_runs.py")


class ModelRunComparisonTests(unittest.TestCase):
    def write_run(self, path, adapter=None, revision="a" * 40, task_prompt="Write a safe function.", adapter_base_revision=None):
        metadata = {
            "record_type": "run_metadata",
            "model": "Qwen/Qwen2.5-Coder-3B-Instruct",
            "revision": revision,
            "tasks_sha256": "b" * 64,
            "task_count": 1,
            "max_new_tokens": 256,
            "temperature": 0,
            "sampling": False,
            "load_in_4bit": True,
            "system_prompt": "You are FuzeAI.",
            "environment": {
                "python": "3.11.0",
                "torch": "2.5.0",
                "transformers": "4.48.0",
                "cuda_available": True,
                "gpu": "Tesla T4",
            },
            "adapter": adapter,
            "adapter_sha256": "c" * 64 if adapter else None,
            "adapter_base_model": "Qwen/Qwen2.5-Coder-3B-Instruct" if adapter else None,
            "adapter_base_revision": (adapter_base_revision or revision) if adapter else None,
        }
        generation = {
            "record_type": "generation",
            "task_id": "task-1",
            "category": "single_file_coding",
            "prompt": task_prompt,
            "rubric": ["Correct implementation", "Includes tests"],
            "response": "def answer(): return 42",
            "elapsed_seconds": 1.25,
            "generated_tokens": 18,
        }
        prefix = (json.dumps(metadata) + "\n" + json.dumps(generation) + "\n").encode("utf-8")
        summary = {
            "record_type": "run_summary",
            "task_count": 1,
            "raw_output_sha256": hashlib.sha256(prefix).hexdigest(),
        }
        path.write_bytes(prefix + (json.dumps(summary) + "\n").encode("utf-8"))

    def run_compare(self, base, adapter, output):
        return subprocess.run(
            [
                sys.executable,
                str(SCRIPT),
                "--base",
                str(base),
                "--adapter",
                str(adapter),
                "--output",
                str(output),
            ],
            capture_output=True,
            text=True,
            check=False,
        )

    def test_baseline_runner_has_valid_python_syntax(self):
        source = Path(__file__).with_name("run_model_baseline.py").read_text(encoding="utf-8")
        ast.parse(source)

    def test_baseline_runner_refuses_to_overwrite_task_dataset(self):
        with tempfile.TemporaryDirectory() as temp:
            tasks = Path(temp) / "tasks.jsonl"
            tasks.write_text(json.dumps({"id": "task-1", "prompt": "hello"}) + "\n", encoding="utf-8")
            before = tasks.read_bytes()
            result = subprocess.run(
                [
                    sys.executable,
                    str(Path(__file__).with_name("run_model_baseline.py")),
                    "--tasks", str(tasks),
                    "--model", "local/test-model",
                    "--revision", "a" * 40,
                    "--output", str(tasks),
                ],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(result.returncode, 2)
            self.assertIn("must not overwrite", result.stderr)
            self.assertEqual(tasks.read_bytes(), before)

    def test_baseline_runner_requires_adapter_training_revision(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            tasks = root / "tasks.jsonl"
            tasks.write_text(json.dumps({"id": "task-1", "prompt": "hello"}) + "\n", encoding="utf-8")
            adapter = root / "adapter"
            adapter.mkdir()
            (adapter / "adapter_config.json").write_text(
                json.dumps({"base_model_name_or_path": "local/test-model"}),
                encoding="utf-8",
            )
            result = subprocess.run(
                [
                    sys.executable,
                    str(Path(__file__).with_name("run_model_baseline.py")),
                    "--tasks", str(tasks),
                    "--model", "local/test-model",
                    "--revision", "a" * 40,
                    "--adapter", str(adapter),
                    "--output", str(root / "adapter-run.jsonl"),
                ],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(result.returncode, 2)
            self.assertIn("--adapter-base-revision", result.stderr)

    def test_baseline_runner_rejects_adapter_trained_from_different_revision(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            tasks = root / "tasks.jsonl"
            tasks.write_text(json.dumps({"id": "task-1", "prompt": "hello"}) + "\n", encoding="utf-8")
            adapter = root / "adapter"
            adapter.mkdir()
            (adapter / "adapter_config.json").write_text(
                json.dumps({"base_model_name_or_path": "local/test-model"}),
                encoding="utf-8",
            )
            result = subprocess.run(
                [
                    sys.executable,
                    str(Path(__file__).with_name("run_model_baseline.py")),
                    "--tasks", str(tasks),
                    "--model", "local/test-model",
                    "--revision", "a" * 40,
                    "--adapter", str(adapter),
                    "--adapter-base-revision", "d" * 40,
                    "--output", str(root / "adapter-run.jsonl"),
                ],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(result.returncode, 2)
            self.assertIn("must match", result.stderr)

    def test_adapter_artifact_fingerprint_changes_with_contents(self):
        import runpy

        baseline = runpy.run_path(str(Path(__file__).with_name("run_model_baseline.py")))
        fingerprint = baseline["artifact_sha256"]
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            adapter = root / "adapter"
            adapter.mkdir()
            weights = adapter / "adapter_model.bin"
            weights.write_bytes(b"adapter weights v1")
            first = fingerprint(adapter)
            weights.write_bytes(b"adapter weights v2")
            second = fingerprint(adapter)
            self.assertNotEqual(first, second)
            self.assertEqual(len(first), 64)
            self.assertEqual(len(second), 64)

    def test_creates_paired_scoring_template_for_identical_runs(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            base = root / "base.jsonl"
            adapter = root / "adapter.jsonl"
            output = root / "comparison.json"
            self.write_run(base)
            self.write_run(adapter, adapter="/models/fuzeai-lora")

            result = self.run_compare(base, adapter, output)
            self.assertEqual(result.returncode, 0, result.stderr)
            report = json.loads(output.read_text(encoding="utf-8"))
            self.assertEqual(report["comparison"]["task_count"], 1)
            self.assertEqual(report["summary"]["scoring_status"], "pending_human_review_and_execution")
            self.assertEqual(report["tasks"][0]["base"]["rubric_pass"], [None, None])
            self.assertEqual(report["tasks"][0]["adapter"]["rubric_pass"], [None, None])

    def test_rejects_different_immutable_base_revisions(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            base = root / "base.jsonl"
            adapter = root / "adapter.jsonl"
            self.write_run(base, revision="a" * 40)
            self.write_run(adapter, adapter="/models/fuzeai-lora", revision="d" * 40)

            result = self.run_compare(base, adapter, root / "comparison.json")
            self.assertEqual(result.returncode, 2)
            self.assertIn("revision", result.stderr)

    def test_rejects_adapter_trained_from_a_different_base_revision(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            base = root / "base.jsonl"
            adapter = root / "adapter.jsonl"
            self.write_run(base, revision="a" * 40)
            self.write_run(
                adapter,
                adapter="/models/fuzeai-lora",
                revision="a" * 40,
                adapter_base_revision="d" * 40,
            )

            result = self.run_compare(base, adapter, root / "comparison.json")
            self.assertEqual(result.returncode, 2)
            self.assertIn("adapter training base revision", result.stderr)

    def test_rejects_different_task_prompts(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            base = root / "base.jsonl"
            adapter = root / "adapter.jsonl"
            self.write_run(base)
            self.write_run(adapter, adapter="/models/fuzeai-lora", task_prompt="A different prompt.")

            result = self.run_compare(base, adapter, root / "comparison.json")
            self.assertEqual(result.returncode, 2)
            self.assertIn("prompt", result.stderr)

    def test_rejects_corrupted_run_checksum(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            base = root / "base.jsonl"
            adapter = root / "adapter.jsonl"
            self.write_run(base)
            self.write_run(adapter, adapter="/models/fuzeai-lora")
            adapter.write_text(adapter.read_text(encoding="utf-8").replace("Tesla T4", "Different GPU"), encoding="utf-8")

            result = self.run_compare(base, adapter, root / "comparison.json")
            self.assertEqual(result.returncode, 2)
            self.assertIn("checksum", result.stderr)

    def test_rejects_adapter_run_without_adapter_fingerprint(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            base = root / "base.jsonl"
            adapter = root / "adapter.jsonl"
            self.write_run(base)
            self.write_run(adapter, adapter="/models/fuzeai-lora")
            records = [json.loads(line) for line in adapter.read_text(encoding="utf-8").splitlines()]
            records[0]["adapter_sha256"] = None
            prefix = (json.dumps(records[0]) + "\n" + json.dumps(records[1]) + "\n").encode("utf-8")
            records[-1]["raw_output_sha256"] = hashlib.sha256(prefix).hexdigest()
            adapter.write_text("\n".join(json.dumps(row) for row in records) + "\n", encoding="utf-8")

            result = self.run_compare(base, adapter, root / "comparison.json")
            self.assertEqual(result.returncode, 2)
            self.assertIn("fingerprint", result.stderr)


if __name__ == "__main__":
    unittest.main()
