# FuzeAI tool-call dataset — Batch 001

- Samples: 1,000 (FZTC-00001 through FZTC-01000)
- Registry: 91 canonical FuzeCLI tools from `internal/agent/fuzecli_tools.go`
- Registry blob SHA: `d84054a76e2c8982eb93c76d9c7049155db6540c`
- Protocol: `fuze-agent-v1`
- Supervision: synthetic tool selection and argument construction only
- Tool execution results: not included; no synthetic execution success is claimed
- Safety: runtime capabilities and approval checks remain authoritative

This batch teaches selection and argument formatting. It is not a genuine execution-trace corpus. Later result-interpretation and recovery batches must use real, captured FuzeCLI results or remain clearly labelled as scenario reasoning rather than executed traces.

Every row has a unique sample ID. Scenario-group IDs are shared by samples with the same registered tool and prompt archetype so group-aware splitting can keep related examples together. The assistant target is a serialized `fuze-agent-v1` tool-call envelope. The arguments passed recursive JSON Schema validation against the canonical registry snapshot: 1,000 records checked and zero schema errors.


## Batch 002

- Samples: 1,000 (`FZTC-01001` through `FZTC-02000`)
- Tool coverage: all 91 registered tools, 10 or 11 examples each
- Unique prompts: 1,000
- Scenario groups: 273 (tool + prompt family)
- Protocol: `fuze-agent-v1`
- Supervision: synthetic tool selection and argument construction only
- Execution results: not included
- Validation: zero schema and integrity errors against the registry snapshot

See [batch-002.jsonl](batch-002.jsonl) and [batch-002.manifest.json](batch-002.manifest.json).
