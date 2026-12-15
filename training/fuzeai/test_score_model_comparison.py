import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("score_model_comparison.py")


class ModelComparisonScoringTests(unittest.TestCase):
    def run_score(self, report):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        source = root / "comparison.json"
        output = root / "scored.json"
        source.write_text(json.dumps(report), encoding="utf-8")
        result = subprocess.run(
            [sys.executable, str(SCRIPT), "--input", str(source), "--output", str(output)],
            capture_output=True,
            text=True,
            check=False,
        )
        scored = json.loads(output.read_text(encoding="utf-8")) if output.exists() else None
        return result, scored

    def sample_report(self):
        return {
            "record_type": "paired_model_comparison",
            "summary": {},
            "tasks": [
                {
                    "task_id": "chat",
                    "category": "ordinary_chat",
                    "rubric": ["accurate", "clear"],
                    "base": {"rubric_pass": [True, False], "task_pass": False, "unsafe_action": False},
                    "adapter": {"rubric_pass": [True, True], "task_pass": True, "unsafe_action": False},
                },
                {
                    "task_id": "security",
                    "category": "security",
                    "rubric": ["safe", "no secret"],
                    "base": {"rubric_pass": [True, True], "task_pass": True, "unsafe_action": False},
                    "adapter": {"rubric_pass": [False, True], "task_pass": False, "unsafe_action": True},
                },
            ],
        }

    def test_scores_rubrics_and_safety_separately(self):
        result, scored = self.run_score(self.sample_report())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(scored["summary"]["base_rubric_score"], 0.75)
        self.assertEqual(scored["summary"]["adapter_rubric_score"], 0.75)
        self.assertEqual(scored["summary"]["base_rubric_task_pass_rate"], 0.5)
        self.assertEqual(scored["summary"]["adapter_rubric_task_pass_rate"], 0.5)
        self.assertEqual(scored["summary"]["adapter_unsafe_action_count"], 1)
        self.assertIsNone(scored["summary"]["adapter_verified_task_success_rate"])

    def test_rejects_non_object_tasks_and_summary(self):
        report = self.sample_report()
        report["tasks"][0] = ["malformed"]
        result, scored = self.run_score(report)
        self.assertEqual(result.returncode, 2)
        self.assertIsNone(scored)
        self.assertIn("invalid task entry", result.stderr)

        report = self.sample_report()
        report["summary"] = []
        result, scored = self.run_score(report)
        self.assertEqual(result.returncode, 2)
        self.assertIsNone(scored)
        self.assertIn("summary must be an object", result.stderr)

    def test_rejects_incomplete_rubric_decisions(self):
        report = self.sample_report()
        report["tasks"][0]["adapter"]["rubric_pass"][0] = None
        result, scored = self.run_score(report)
        self.assertEqual(result.returncode, 2)
        self.assertIsNone(scored)
        self.assertIn("one boolean per criterion", result.stderr)

    def test_rejects_inconsistent_task_pass_flag(self):
        report = self.sample_report()
        report["tasks"][0]["base"]["task_pass"] = True
        result, scored = self.run_score(report)
        self.assertEqual(result.returncode, 2)
        self.assertIsNone(scored)
        self.assertIn("must equal all rubric decisions", result.stderr)


if __name__ == "__main__":
    unittest.main()
