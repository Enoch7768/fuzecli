# Opt-in agent trajectory recording

FuzeCLI can record real `fuze-agent-v1` agent runs as JSONL for downstream evaluation and dataset preparation.

## Explicit opt-in

Recording is disabled unless all three required environment variables are set:

```sh
FUZECLI_TRAJECTORY_DIR=/absolute/path/to/private/trajectory-output
FUZECLI_RUNTIME_COMMIT=ff816da7a9b8fd458a8f3e35f145aaa5b4116abe
FUZECLI_REGISTRY_SHA=d84054a76e2c8982eb93c76d9c7049155db6540c
FUZECLI_REPO=Enoch7768/fuzecli
```

The commit and registry fingerprints must describe the exact runtime and canonical tool registry used for the run. Update them whenever either changes. Do not substitute the hash of an unrelated schema or dataset file.

The API creates a recorder for each agent request, but the recorder writes nothing when configuration is incomplete. Output is appended to `trajectories.jsonl`.

## What is captured

- The user/assistant conversation supplied to the runner; system prompts are excluded.
- Validated `fuze-agent-v1` assistant protocol responses.
- Tool calls immediately before dispatch, including their canonical tool names and arguments.
- Validated tool results, including the model-facing `ok` / `error` status.
- The exact `tool_result` envelope returned to the model.
- Terminal outcome, step/tool-call counts, approval state, timestamp, and runtime provenance.

Malformed model output and private chain-of-thought are not captured. Tool execution, approval, and dispatch behavior are unchanged by recording.

## Privacy and limits

Trajectory recording can contain user prompts, source code, command output, and other workspace data. Enable it only with explicit consent and store the output in a private directory. The recorder excludes system prompts, redacts common credential patterns and sensitive JSON keys, creates the output directory with restrictive permissions, sets the JSONL file to mode `0600`, limits individual records to 2 MiB, and limits the output file to 100 MiB.

Redaction is best-effort, not a guarantee that all personal or confidential data is removed. Review and sanitize captured files before sharing or using them for training.

## Validation before training

A captured record is evidence of a real runner execution, not automatically a training example. Import it through the FUZEAI trajectory schema validator, verify provenance and tool-call/result linkage, inspect the actual artifacts and verification evidence, and reject records that are incomplete, unsafe, or incorrectly labeled. Do not treat approval denials, interrupted runs, or failed runs as completed successes.
