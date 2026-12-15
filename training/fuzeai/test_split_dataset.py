import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("split_dataset.py")


class DatasetSplitTests(unittest.TestCase):
    def write_rows(self, path, rows):
        path.write_text("".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8")

    def run_split(self, source, output, *extra):
        return subprocess.run(
            [
                sys.executable,
                str(SCRIPT),
                str(source),
                "--project-field",
                "metadata.project_id",
                "--out-dir",
                str(output),
                *extra,
            ],
            capture_output=True,
            text=True,
            check=False,
        )

    def test_creates_deterministic_project_separated_splits(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "source.jsonl"
            rows = []
            for project_index in range(12):
                rows.append({
                    "messages": [
                        {"role": "user", "content": f"Question from project {project_index}"},
                        {"role": "assistant", "content": f"Answer from project {project_index}"},
                    ],
                    "metadata": {"project_id": f"project-{project_index}"},
                })
            self.write_rows(source, rows)
            original_hash = hashlib.sha256(source.read_bytes()).hexdigest()
            output = root / "splits"
            first = self.run_split(source, output, "--seed", "17")
            self.assertEqual(first.returncode, 0, first.stderr)
            manifest = json.loads((output / "split_manifest.json").read_text(encoding="utf-8"))
            self.assertEqual(manifest["source_records"], 12)
            self.assertEqual(manifest["source_projects"], 12)

            project_sets = []
            for name in ("train", "validation", "test"):
                split_rows = [
                    json.loads(line)
                    for line in (output / f"{name}.jsonl").read_text(encoding="utf-8").splitlines()
                ]
                self.assertTrue(split_rows, f"{name} split must not be empty")
                project_sets.append({row["metadata"]["project_id"] for row in split_rows})
            self.assertFalse(project_sets[0] & project_sets[1])
            self.assertFalse(project_sets[0] & project_sets[2])
            self.assertFalse(project_sets[1] & project_sets[2])
            first_bytes = {name: (output / f"{name}.jsonl").read_bytes() for name in ("train", "validation", "test")}

            second = self.run_split(source, output, "--seed", "17", "--overwrite")
            self.assertEqual(second.returncode, 0, second.stderr)
            for name in ("train", "validation", "test"):
                self.assertEqual((output / f"{name}.jsonl").read_bytes(), first_bytes[name])
            self.assertEqual(hashlib.sha256(source.read_bytes()).hexdigest(), original_hash)

    def test_rejects_fewer_than_three_projects(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "source.jsonl"
            self.write_rows(source, [{
                "messages": [
                    {"role": "user", "content": "Question"},
                    {"role": "assistant", "content": "Answer"},
                ],
                "metadata": {"project_id": "only-one"},
            }])
            result = self.run_split(source, root / "splits")
            self.assertEqual(result.returncode, 2)
            self.assertIn("at least three distinct project IDs", result.stderr)

    def test_rejects_missing_project_metadata(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "source.jsonl"
            rows = []
            for index in range(3):
                rows.append({
                    "messages": [
                        {"role": "user", "content": f"Question {index}"},
                        {"role": "assistant", "content": f"Answer {index}"},
                    ],
                    "metadata": {},
                })
            self.write_rows(source, rows)
            result = self.run_split(source, root / "splits")
            self.assertEqual(result.returncode, 2)
            self.assertIn("missing project field", result.stderr)

    def test_refuses_to_overwrite_existing_splits_by_default(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "source.jsonl"
            rows = []
            for index in range(3):
                rows.append({
                    "messages": [
                        {"role": "user", "content": f"Question {index}"},
                        {"role": "assistant", "content": f"Answer {index}"},
                    ],
                    "metadata": {"project_id": f"project-{index}"},
                })
            self.write_rows(source, rows)
            output = root / "splits"
            first = self.run_split(source, output)
            self.assertEqual(first.returncode, 0, first.stderr)
            before = (output / "train.jsonl").read_bytes()
            second = self.run_split(source, output)
            self.assertEqual(second.returncode, 2)
            self.assertIn("use --overwrite", second.stderr)
            self.assertEqual((output / "train.jsonl").read_bytes(), before)

    def test_rejects_non_finite_split_ratios(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "source.jsonl"
            rows = []
            for index in range(3):
                rows.append({
                    "messages": [
                        {"role": "user", "content": f"Question {index}"},
                        {"role": "assistant", "content": f"Answer {index}"},
                    ],
                    "metadata": {"project_id": f"project-{index}"},
                })
            self.write_rows(source, rows)
            result = self.run_split(source, root / "splits", "--train-ratio", "nan")
            self.assertEqual(result.returncode, 2)
            self.assertIn("ratios must all be positive", result.stderr)

    def test_never_overwrites_source_dataset(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            output = root / "splits"
            output.mkdir()
            source = output / "train.jsonl"
            rows = []
            for index in range(3):
                rows.append({
                    "messages": [
                        {"role": "user", "content": f"Question {index}"},
                        {"role": "assistant", "content": f"Answer {index}"},
                    ],
                    "metadata": {"project_id": f"project-{index}"},
                })
            self.write_rows(source, rows)
            before = source.read_bytes()
            result = self.run_split(source, output, "--overwrite")
            self.assertEqual(result.returncode, 2)
            self.assertIn("must never overwrite the source", result.stderr)
            self.assertEqual(source.read_bytes(), before)

    def test_rejects_duplicate_conversations(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "source.jsonl"
            row = {
                "messages": [
                    {"role": "user", "content": "Duplicate question"},
                    {"role": "assistant", "content": "Duplicate answer"},
                ],
                "metadata": {"project_id": "project-a"},
            }
            self.write_rows(source, [row, row, {
                "messages": [
                    {"role": "user", "content": "Different question"},
                    {"role": "assistant", "content": "Different answer"},
                ],
                "metadata": {"project_id": "project-b"},
            }, {
                "messages": [
                    {"role": "user", "content": "Third question"},
                    {"role": "assistant", "content": "Third answer"},
                ],
                "metadata": {"project_id": "project-c"},
            }])
            result = self.run_split(source, root / "splits")
            self.assertEqual(result.returncode, 2)
            self.assertIn("duplicate conversation", result.stderr)


if __name__ == "__main__":
    unittest.main()
