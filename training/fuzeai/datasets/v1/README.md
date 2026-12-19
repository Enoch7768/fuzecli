# FuzeAI tool-call dataset — Batch 001

- Samples: 1,000 (FZTC-00001 through FZTC-01000)
- Registry: 91 canonical FuzeCLI tools from `internal/agent/fuzecli_tools.go`
- Registry blob SHA: `d84054a76e2c8982eb93c76d9c7049155db6540c`
- Protocol: `fuze-agent-v1`
- Supervision: synthetic tool selection and argument construction only
- Tool execution results: not included; no synthetic execution success is claimed
- Safety: runtime capabilities and approval checks remain authoritative

This batch teaches selection and argument formatting. It is not a genuine execution-trace corpus. Later result-interpretation and recovery batches must use real, captured FuzeCLI results or remain clearly labelled as scenario reasoning rather than executed traces.

Every row has a unique sample ID and scenario-group ID. The assistant target is a serialized `fuze-agent-v1` tool-call envelope. The arguments are generated against the registry schemas and are subject to a separate validation pass before this batch is treated as accepted.
