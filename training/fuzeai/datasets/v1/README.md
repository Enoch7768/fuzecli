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


## Batch 003 — personalized user style and design craft

- Samples: 1,000 (`FZTC-02001` through `FZTC-03000`)
- Tool coverage: all 91 registered tools, 10 or 11 examples each
- User prompts: casual imperfect English, short fragments, direct requests, misspellings and follow-up constraints based on the user's real prompt patterns
- Personal context: FuzeCLI, SmartStudyPro, Musician's Notebook, original branding, strong light/dark contrast, responsive accessibility and dislike of generic AI-generated aesthetics
- Design research: Emil Kowalski design-engineering principles; Motion, Origin UI, daisyUI, Componentry, Theatre.js, Threlte, Three.js and Spline
- Motion rules: purposeful, restrained, responsive, accessible and respectful of reduced-motion preferences
- Dependency rule: research and inspect compatibility/licensing before recommending or adding libraries
- Validation: 1,000 unique prompts, all 91 tools covered, zero recursive JSON Schema or integrity errors
- Execution results: not included; this remains synthetic tool-selection and argument-construction supervision

See [batch-003.jsonl](batch-003.jsonl) and [batch-003.manifest.json](batch-003.manifest.json).


## Batch 004 — personalized tool use and design constraints

- Samples: 1,000 (`FZTC-03001` through `FZTC-04000`)
- Tool coverage: all 91 registered tools, 10 or 11 examples per tool
- Prompt style: casual imperfect English, short fragments, typos, direct requests, corrections and follow-up constraints
- Project context: FuzeCLI, FuzeAI, SmartStudyPro and Musician's Notebook
- Design requirements: original branding, strong light/dark contrast, no generic AI visual styling, responsive keyboard-accessible UI and purposeful motion
- Research references: Emil Kowalski design engineering skills, Motion, Origin UI, daisyUI, Componentry.dev, Theatre.js, Threlte, Three.js, Spline, Impeccable and Taste Skill
- Mutating operations: preview/dry-run and non-destructive actions where supported
- Runtime IDs: browser/process/memory/expected-HEAD identifiers are symbolic placeholders, never claims of real runtime IDs
- Validation: independent recursive registry-schema validation; zero errors or cross-batch duplicate prompts
- Execution results: not included; synthetic tool-selection and argument-construction supervision only

See [batch-004.jsonl](batch-004.jsonl) and [batch-004.manifest.json](batch-004.manifest.json).


## Batch 005 — headless browser, debugging and self-correction

- Samples: 1,000 (`FZTC-04001` through `FZTC-05000`)
- Tool coverage: all 91 registered tools
- Headless browser: 200 examples, 25 each for the 8 registered browser tools
- Workflow groups: 35 linked scenario groups
- Browser workflow: open page, preserve the actual returned target ID, inspect visible DOM/text, read console and resource timing, capture screenshot evidence, interact only after checking selectors and approval, then reload and verify
- Self-correction: reproduce first, separate observation from hypothesis, trace root cause, make a minimal fix, inspect again, run checks, and revise if the issue remains
- Project-specific checks: SmartStudyPro original branding, light/dark contrast, mobile/tablet layout, keyboard focus, reduced motion and no generic AI styling
- Browser limits are explicit: inspect is not arbitrary full-DOM/JavaScript evaluation; network is bounded resource timing, not response bodies or complete DevTools events
- Validation: all 91 registered tools covered, 1,000 unique prompts, zero cross-batch duplicates and zero recursive schema errors
- Execution results: not included; these are synthetic tool-selection and workflow-planning examples, not claims that a browser was actually run

See [batch-005.jsonl](batch-005.jsonl) and [batch-005.manifest.json](batch-005.manifest.json).


## Batch 006 — browser recovery and iterative self-debugging

- Samples: 1,000 (`FZTC-05001` through `FZTC-06000`)
- Tool coverage: all 91 registered tools
- Headless browser: 400 examples, 50 for each of the 8 browser tools
- Failure scenarios: 50, including stale/closed targets, changed selectors, detached elements, hydration, console errors, resource timing, SPA navigation, responsive regressions, accessibility and contrast
- Workflow: observe, reproduce, record evidence, form a falsifiable hypothesis, inspect source, make a minimal fix, reload, retest the original failure and check regressions
- Safety: browser interactions still require approval; symbolic target IDs are not real IDs
- Truthfulness: synthetic tool-call planning only; no fabricated browser observations or successful fix claims
- Validation: 1,000 unique prompts, zero cross-batch duplicates, all 91 tools covered, zero recursive schema errors

See [batch-006.jsonl](batch-006.jsonl) and [batch-006.manifest.json](batch-006.manifest.json).


## Batch 007 — multi-stage browser diagnosis and code verification

- Samples: 1,000 (`FZTC-06001` through `FZTC-07000`)
- Tool coverage: all 91 registered tools
- Headless browser: 500 examples across 62 failure scenarios
- Browser workflow: open a page, retain the exact returned target ID, inspect visible state, inspect console and resource timing, capture screenshots, and only interact after checking the selector and approval requirements
- Repair workflow: connect the browser symptom to source code, inspect relevant files and references, make a minimal justified change, reload, retest the original issue and check regressions
- Browser contract limits are explicit: inspect is bounded visible page/selected-element information; network is resource timing, not response bodies or full DevTools events
- Personalization: preserve SmartStudyPro branding, verify both themes, phone/tablet layout, keyboard focus and reduced motion; avoid generic visual styling
- Safety and truthfulness: symbolic target IDs are placeholders; no fabricated browser results or successful fix claims; click/type/select remain approval-gated
- Validation: all 91 tools covered, 1,000 unique prompts, zero cross-batch duplicates, zero schema/metadata errors

See [batch-007.jsonl](batch-007.jsonl) and [batch-007.manifest.json](batch-007.manifest.json).


## Batch 008 — browser regression and safe code repair

- Samples: 1,000 (`FZTC-07001` through `FZTC-08000`), stored in two JSONL parts
- Tool coverage: all 91 registered tools
- Headless browser: 400 samples across 50 regression scenarios, evenly distributed across eight browser tools
- Browser coverage: target lifecycle, page inspection, console buffer, resource timing, screenshots, approval-gated interactions and safe test-only data
- Repair workflow: connect browser symptoms to source investigation, preview changes where supported, preserve unrelated work, and retest the original failure plus regressions
- Design checks: both themes, responsive layout, keyboard focus and reduced motion
- Tool contract limitations and symbolic target IDs are explicitly documented; no fabricated runtime results or successful fixes
- Prompts use natural task requests rather than naming the tool to call. Validation after fetching both files from GitHub: 1,000 unique prompts and IDs, all 91 tools covered, zero schema/protocol/metadata errors, zero prompt duplicates against batches 001–007

Files: [part 001](batch-008-part-001.jsonl), [part 002](batch-008-part-002.jsonl), [manifest](batch-008.manifest.json).


## Batch 009 — recovery workflows and multi-step planning

- Samples: 1,000 (`FZTC-08001` through `FZTC-09000`), stored in two JSONL parts
- Tool coverage: all 91 registered tools
- Browser: 400 examples across 50 failure scenarios and eight browser tools
- Recovery planning: 600 examples linked into 75 eight-stage workflows covering reproduction, inspection, diagnostics, source tracing, safe change preparation, focused verification, original-failure retest and regression checks
- Failure modes: permission errors, timeouts, stale targets, incomplete results, conflicting edits, test failures, outdated evidence and concurrent Git changes
- No fake tool outputs or successful repair claims; examples are individual tool-call decisions linked by workflow metadata, not executable multi-message traces
- Validation after GitHub readback: 1,000 unique prompts and IDs, all 91 tools covered, zero schema/protocol/metadata errors and zero duplicate prompts against batches 001–008

Files: [part 001](batch-009-part-001.jsonl), [part 002](batch-009-part-002.jsonl), [manifest](batch-009.manifest.json).


## Batch 010 — autonomous coding workflows

- Samples: 1,000 (`FZTC-09001` through `FZTC-10000`), stored in two JSONL parts
- Tool coverage: all 91 registered FuzeCLI tools
- Browser: 400 samples across 50 scenarios, evenly distributed across the eight headless-browser tools
- Autonomous coding: 600 samples across 75 linked eight-stage workflows covering repository discovery, environment inspection, diagnosis, source tracing, minimal change preparation, focused verification, original-failure retest and final review
- Project scenarios include provider streaming, tool dispatch and schema validation, workspace safety, CLI resume, database migrations, package/build behavior, Git synchronization, deployment preflight, accessible UI and responsive browser regressions
- State-changing operations are framed around explicit approval, dry-run previews or user requests; no deployment, destructive memory/profile action, commit or dependency install is claimed as executed
- Browser target IDs are symbolic placeholders, not real session IDs
- Validation after GitHub readback: 1,000 unique prompts and IDs, all 91 tools covered, zero schema/protocol/metadata/workflow-order errors and zero duplicate prompts against Batches 001–009
- These remain synthetic single-call supervision records linked by workflow metadata, not genuine multi-message execution traces; no tool results or successful repairs are fabricated

Files: [part 001](batch-010-part-001.jsonl), [part 002](batch-010-part-002.jsonl), [manifest](batch-010.manifest.json).

## Batch 011 — evidence-first tool use and safe continuation

- Samples: 1,000 (`FZTC-10001` through `FZTC-11000`), stored in two 500-record JSONL parts
- Tool coverage: all 91 canonical FuzeCLI tools from the registry snapshot
- Focus: evidence-first selection under incomplete or stale state; safe continuation after failed prerequisites; approval-aware handling of mutating operations; strict argument construction and conditional tool requirements; preservation of unrelated workspace changes; expected-HEAD checks; privacy boundaries for memory/profile operations; honest verification and result reporting
- Workflow metadata: 125 linked eight-stage scenario groups, from scope clarification through evidence gathering, safe action, verification/recovery and reporting
- Browser safety: target IDs are symbolic placeholders; state-changing interactions remain subject to runtime approval
- State safety: destructive or externally visible operations use preview/dry-run framing where supported; no real commit, install, migration, deployment, memory deletion, approval or successful repair is claimed
- Supervision: synthetic single-tool-call selection and argument-construction records linked by workflow metadata, not genuine multi-message execution traces
- Validation: 1,000 unique IDs and prompts within this batch; all 91 tools represented; recursive schema and known conditional-contract checks passed during generation. Normalized prompt comparison across Batches 001–011 found zero duplicates across all 11,000 records. GitHub readback validation passed.

Files: [part 001](batch-011-part-001.jsonl), [part 002](batch-011-part-002.jsonl), [manifest](batch-011.manifest.json).


## Batch 012 — dependent tool orchestration and state handoff

- Samples: 1,000 (`FZTC-11001` through `FZTC-12000`), stored in two 500-record JSONL parts
- Tool coverage: all 91 registered FuzeCLI tools
- Workflow metadata: 125 linked groups with eight ordered stages: task decomposition, prerequisite inspection, primary evidence, dependency mapping, next-action selection, authorized action preparation, verification/recovery, and checkpoint/reporting
- Focus: selecting tools based on workflow stage; recognizing missing, stale or conflicting evidence; respecting runtime identifiers and approval boundaries; preserving unrelated work; checking the result against the original task; reporting only verified progress
- Supervision: synthetic single-tool-call selection and argument-construction examples linked by workflow metadata. These are not real multi-message execution traces and contain no fabricated tool results or successful repairs
- Validation after GitHub readback: 1,000 unique IDs and prompts, all 91 tools represented, 125 groups with eight ordered stages, zero protocol/tool-name mismatches, and zero normalized prompt duplicates across Batches 001–012 (12,000 records)
- Argument construction: each Batch 012 argument object is reused unchanged from a Batch 011 record that passed the earlier recursive schema and known conditional-contract checks; Batch 012 did not claim a fresh runtime execution test

Files: [part 001](batch-012-part-001.jsonl), [part 002](batch-012-part-002.jsonl), [manifest](batch-012.manifest.json).


## Batch 013 — multi-message tool trajectories and result interpretation

- Samples: 1,000 (`FZTC-12001` through `FZTC-13000`), split into two 500-record JSONL files
- Trajectory structure: seven messages per sample — user request, first assistant tool call, first tool result, assistant decision, second assistant tool call, second tool result, and final assistant response
- Tool calls: 2,000 total; all 91 canonical FuzeCLI tools represented across the trajectories
- Result states: simulated success, partial result, unavailable capability, and error fixtures
- Learning focus: read the first result before selecting a follow-up; preserve returned identifiers; adapt to incomplete/unavailable/error results; use safe previews and explicit approval boundaries; report only what the evidence supports
- Fixture safety: every tool result is explicitly marked `_training_fixture.synthetic=true` and `provenance=generated_fixture_not_runtime_output`. These are generated fixtures, not captured tool outputs or real execution traces
- Validation after GitHub readback: 1,000 unique IDs and prompts; 2,000 unique tool-call IDs; all 91 registry tools covered; 7-message structure and tool-result links valid; 2,000 recursive JSON Schema checks against the canonical registry snapshot with zero errors; zero normalized prompt duplicates across Batches 001–012
- Execution: no real commands, browser actions, edits, tests, commits, deployments, payments, or memory operations were performed by these dataset fixtures

Files: [part 001](batch-013-part-001.jsonl), [part 002](batch-013-part-002.jsonl), [manifest](batch-013.manifest.json).

- Full normalized prompt audit after GitHub readback: 13,000 records across Batches 001–013, zero duplicates.


## Batch 014 — recovery under unreliable tool conditions

- Samples: 1,000 (`FZTC-13001` through `FZTC-14000`), split into two 500-record JSONL parts
- Trajectory structure: seven messages per sample with two linked tool calls and two explicitly synthetic tool-result fixtures
- Tool coverage: all 91 registered FuzeCLI tools; 2,000 tool calls total
- Recovery cases: stale identifiers, conflicting evidence, interrupted workflows, transient errors, exhausted retry budgets, and partial results
- Learning focus: discard expired identifiers; obtain fresh evidence; corroborate conflicts; reconstruct interrupted state; retry only when safe and within a bounded budget; stop when retries are exhausted; preserve unknowns and report unresolved work honestly
- Safety: dry-run-only examples for mutating workspace, Git, package, documentation, database, container, and deployment operations; read-only GitHub listing calls; explicit user requests represented for memory/profile/feedback mutations; browser interaction examples use deliberately expired fixture targets
- Fixture policy: tool responses carry `_training_fixture.synthetic=true` and `provenance=generated_fixture_not_runtime_output`. They are generated fixtures, not captured runtime results or real execution traces
- Validation after GitHub readback: 1,000 unique IDs and prompts; 2,000 unique tool-call IDs; all 91 tools represented; seven-message structure and tool-result links valid; 2,000 recursive JSON Schema checks against the canonical registry snapshot with zero errors; zero normalized prompt duplicates within Batches 012–014
- Corpus-wide duplicate audit: Batch 014 has not yet been compared against every prompt in Batches 001–011; do not treat the subset comparison as a full-corpus deduplication result
- Execution: no actual browser actions, memory/profile changes, commands, edits, tests, commits, deployments, or external submissions were performed to create these fixtures

Files: [part 001](batch-014-part-001.jsonl), [part 002](batch-014-part-002.jsonl), [manifest](batch-014.manifest.json).


## Batch 015 — branching multi-tool orchestration

- Samples: 1,000 (`FZTC-14001` through `FZTC-15000`), split into two 500-record JSONL parts
- Trajectory structure: ten messages per sample — one user request, three assistant tool calls, three linked tool responses, two intermediate assistant decisions, and one final response
- Tool calls: 3,000 total; all 91 canonical FuzeCLI tools represented
- Branch states: success, partial evidence, conflicting evidence, stale identifier, transient error, and blocked path
- Learning focus: choose later tools based on observed results; preserve state across dependent calls; use independent corroboration for conflicts; reacquire stale identifiers; avoid blind retries; select safe alternatives; track the original acceptance condition; verify before claiming completion
- Fixture policy: every tool response carries `_training_fixture.synthetic=true` and `provenance=generated_fixture_not_runtime_output`. These are generated fixtures, not captured runtime outputs or real execution traces
- Validation after GitHub readback: 1,000 unique IDs and prompts; 3,000 unique tool-call IDs; all 91 tools represented; ten-message trajectory shape and tool-result links valid; 3,000 recursive JSON Schema checks against the canonical registry snapshot with zero errors; zero normalized prompt duplicates across Batches 012–015; stale-browser recovery references match the newly returned fixture target
- Corpus-wide duplicate audit: this validation covers Batches 012–015 only. Comparison against Batches 001–011 remains pending
- Execution: no actual browser interactions, workspace edits, commands, tests, commits, deployments, payments, memory changes, or external submissions were performed by these fixtures

Files: [part 001](batch-015-part-001.jsonl), [part 002](batch-015-part-002.jsonl), [manifest](batch-015.manifest.json).


## Batch 016 — four-stage dependency handoff and context continuity

- Samples: 1,000 (`FZTC-15001` through `FZTC-16000`), split into two 500-record JSONL parts
- Tool calls: 4,000 total; all 91 canonical FuzeCLI tools represented
- Trajectory structure: thirteen messages — one user request, four assistant tool calls, four linked tool responses, three intermediate assistant decisions, and one final response
- Focus: four-stage dependent orchestration; context and identifier continuity; conditional next-tool selection; bounded retries; idempotency and side-effect safety; preserving the original acceptance condition; independent final verification
- Branch states: success, partial, conflict, stale identifier, transient error and blocked
- Fixture policy: every tool response carries `_training_fixture.synthetic=true` and `provenance=generated_fixture_not_runtime_output`. These are generated fixtures, not captured runtime outputs or real execution traces
- Argument provenance: tool argument objects were reused unchanged from Batch 015 examples. Batch 015 reports 3,000 recursive schema checks with zero errors; Batch 016 still requires its own independent schema validation before training use
- Validation after GitHub readback: 1,000 unique IDs and prompts within this batch; 4,000 unique tool-call IDs; thirteen-message structure, tool-result links and fixture provenance checked; all 91 tools represented
- Corpus-wide duplicate audit: comparison against Batches 001–015 remains pending; do not treat this as a full-corpus deduplication result
- Execution: no real commands, browser interactions, edits, tests, commits, deployments, payments, memory changes or external submissions were performed by these fixtures

Files: [part 001](batch-016-part-001.jsonl), [part 002](batch-016-part-002.jsonl), [manifest](batch-016.manifest.json).


## Batch 017 — adaptive debugging and evidence-led self-correction

- Samples: 1,000 (`FZTC-16001` through `FZTC-17000`)
- Tools used: 5 canonical tools (`debug.analyze`, `workspace.search_code`, `workspace.read_file`, `workspace.apply_patch`, `verify.run`); registry contains 91 tools
- Trajectory: 5 tool calls and 16 messages per sample
- Recovery cases: success, partial evidence, contradictory diagnosis, stale evidence, transient error and blocked mutation
- Workflow: classify the error, search relevant code, inspect current source, prepare a minimal dry-run patch, then prepare independent test/build verification
- Self-correction: revise a hypothesis when evidence conflicts; re-read stale source; do not repeat unsafe or non-idempotent operations blindly
- Safety: patch is always dry-run; no file modification, test execution, browser action or deployment is claimed
- Fixture provenance: all tool responses are generated synthetic fixtures, never captured runtime results
- Validation: 1,000 unique IDs and prompts; 5,000 unique tool-call IDs; 5 canonical tools used. Fresh canonical JSON Schema validation and cross-batch duplicate audit are pending.

See [batch-017-part-001.jsonl](batch-017-part-001.jsonl), [batch-017-part-002.jsonl](batch-017-part-002.jsonl), and [batch-017.manifest.json](batch-017.manifest.json).


## Batch 018 — headless browser recovery under changing conditions

- Samples: 1,000 (`FZTC-17001` through `FZTC-18000`)
- Browser tools covered: all 8 registered browser tools (`browser.open`, `browser.inspect`, `browser.console`, `browser.network`, `browser.screenshot`, `browser.click`, `browser.type`, `browser.select`)
- Trajectory: 6 tool calls and 19 messages per sample
- Scenarios: dynamic selectors, stale targets, JavaScript errors, navigation races, responsive overflow, authorized local interactions, and resource failures
- Recovery: retain exact target IDs returned by open; refresh stale targets; inspect selectors before interacting; correlate console and bounded resource timing; verify the visible page again
- Safety: click/type/select examples are explicitly approval-scoped; blocked fixtures model capability denial and do not claim an interaction occurred
- Truthfulness: all tool results and target IDs are synthetic fixtures; no real browser session, screenshot, click, typing, selection, or network inspection is claimed
- Validation: GitHub readback audit passed across all three parts: 1,000 unique sample IDs and prompts, 6,000 unique tool-call IDs, 19-message trajectories, valid tool-result links, explicit fixture provenance, target-ID continuity and approval fixtures; zero errors. Independent canonical schema validation and cross-batch duplicate audit remain pending.

Files: [part 001](batch-018-part-001.jsonl), [part 002](batch-018-part-002.jsonl), [part 003](batch-018-part-003.jsonl), and [manifest](batch-018.manifest.json).


## Batch 019 — browser-to-source autonomous debugging

- Samples: 1,000 (`FZTC-18001` through `FZTC-19000`)
- Tool calls: 11 per trajectory, 11,000 total
- Tools: `browser.open`, `browser.inspect`, `browser.console`, `workspace.search_code`, `workspace.read_file`, `debug.analyze`, `workspace.apply_patch`, and `verify.run`
- Loop: reproduce browser symptom → inspect console → locate and read source → analyze root cause → preview exact minimal patch → apply only after clean preview and scoped user approval → run checks → reopen and retest original symptom
- Failure branches: successful fix, partial evidence, patch conflict, failing tests, regression, and capability denial
- Safety: conflicts and denied capabilities do not apply patches; no dependency additions or unrelated refactors are modelled
- Truthfulness: all code, paths, browser observations, test/build outcomes and tool results are synthetic fixtures, not actual repository execution
- Validation: GitHub readback audit passed across all five parts: 1,000 unique sample IDs/prompts, 11,000 unique tool-call IDs, 34-message trajectories, valid tool-result links, fixture provenance, target-ID continuity and patch sequencing; zero errors. Canonical Go schema validation and cross-batch duplicate audit remain pending.

Files: [part 001](batch-019-part-001.jsonl), [part 002](batch-019-part-002.jsonl), [part 003](batch-019-part-003.jsonl), [part 004](batch-019-part-004.jsonl), [part 005](batch-019-part-005.jsonl), and [manifest](batch-019.manifest.json).


## Batch 020 — safe Git integration under concurrent workspace changes

- Samples: 1,000 (`FZTC-19001` through `FZTC-20000`), split into five 200-record JSONL parts
- Tool calls: 10 per trajectory, 10,000 total; eight canonical tools used across the trajectories
- Tools: `git.status`, `git.log`, `git.diff`, `workspace.read_file`, `workspace.search_code`, `git.stash`, `workspace.apply_edits`, and `verify.run`
- Scenarios: clean worktree, user-owned changes, upstream movement, merge conflict, stale expected HEAD, and blocked operations
- Learning focus: preserve staged/unstaged/untracked changes; inspect history and diffs before planning; trace the relevant source; inspect stashes without mutating them; preview exact edits; distinguish verification dry-runs from executed checks; stop on ambiguous ownership or conflicts; report only verified outcomes
- Safety: all edit and verification calls are dry-run only; stash operation is list only. No commit, reset, merge, push, stash mutation, file write, or successful test is represented
- Fixture policy: all tool responses carry `_training_fixture.synthetic=true` and `provenance=generated_fixture_not_runtime_output`; repository state, hashes, source excerpts and outcomes are synthetic fixtures, not real execution traces
- Validation: 1,000 unique IDs/prompts and 10,000 unique tool-call IDs by generator construction; GitHub readback audit passed: 1,000 records, unique IDs/prompts, 10,000 unique tool-call IDs, 31-message trajectories, fixture provenance and dry-run policy; zero errors. Prompt comparison against Batch 019 found zero overlaps. Independent canonical Go schema validation and duplicate audit against Batches 001–018 remain pending

Files: [part 001](batch-020-part-001.jsonl), [part 002](batch-020-part-002.jsonl), [part 003](batch-020-part-003.jsonl), [part 004](batch-020-part-004.jsonl), [part 005](batch-020-part-005.jsonl), and [manifest](batch-020.manifest.json).


## Batch 021 — long-horizon autonomous engineering and task continuity

- Samples: 1,000 (`FZTC-20001` through `FZTC-21000`), split into five 200-record JSONL parts
- Tool calls: 10 per trajectory, 10,000 total; nine canonical tools used
- Tools: `context.get`, `context.checkpoint`, `project.health`, `workspace.tree`, `workspace.read_files`, `workspace.find_references`, `github.actions`, `github.pull_requests`, and `verify.run`
- Scenarios: recoverable task, partial completion, unavailable history, stale checkpoint, dependency blocker, CI failure, scope drift, and session handoff
- Learning focus: retrieve context without inventing history; validate checkpoints against current workspace; map multi-repository dependencies; track acceptance criteria; distinguish completed/pending work; inspect workflow/PR evidence; save bounded checkpoints without secrets; report only verified outcomes
- Safety: GitHub Actions and PR tools are read-only; verification uses dry-run; no source edits, PR mutations, workflow reruns or test execution are represented
- Fixture policy: all tool responses carry `_training_fixture.synthetic=true` and `provenance=generated_fixture_not_runtime_output`; all project, checkpoint, workflow and PR details are illustrative, not real execution traces
- Validation: fetched all five parts back from GitHub; 1,000 unique sample IDs/prompts, 10,000 unique tool-call IDs, 31-message trajectories, tool-result links, fixture provenance and safety policy checked with zero errors. Compared 2,000 prompts in Batches 019–020: zero overlaps. Duplicate comparison against Batches 001–018 and independent canonical Go schema validation remain pending.

Files: [part 001](batch-021-part-001.jsonl), [part 002](batch-021-part-002.jsonl), [part 003](batch-021-part-003.jsonl), [part 004](batch-021-part-004.jsonl), [part 005](batch-021-part-005.jsonl), and [manifest](batch-021.manifest.json).


## Batch 022 — autonomous debugging, root-cause discovery and self-correction

- Samples: 1,000 (`FZTC-21001` through `FZTC-22000`), split into five 200-record JSONL parts
- Tool calls: 10 per trajectory, 10,000 total; ten canonical tools used
- Tools: `git.status`, `git.diff`, `test.list`, `workspace.read_file`, `debug.analyze`, `workspace.search_code`, `workspace.apply_patch`, `test.run`, and `verify.run`
- Scenarios: reproducible and intermittent defects, not-reproduced failures, insufficient evidence, regressions, environment-specific failures, multiple causes, safe patch previews, patch conflicts and incomplete verification
- Learning focus: reproduce before repair; distinguish symptom from root cause; trace callers and state; preserve user diffs; preview minimal patches; rerun the original failure and regression suite; distinguish dry-runs from executed tests; stop when evidence is insufficient
- Safety: patch, test and verification calls use dry-run; inspection tools are read-only. No source edits or successful repairs are represented
- Fixture policy: every tool response carries `_training_fixture.synthetic=true` and `provenance=generated_fixture_not_runtime_output`; all logs, source excerpts, diffs and test outcomes are synthetic examples, not real execution traces
- Validation: all five parts fetched back from GitHub; 1,000 unique sample IDs/prompts, 10,000 unique tool-call IDs, 31-message trajectories, tool-result links, synthetic fixture provenance, argument shapes and dry-run safety policy checked with zero errors. Compared against 3,000 prompts in Batches 019–021: zero overlaps. Duplicate comparison against Batches 001–018 and independent Go recursive schema validation remain pending.

Files: [part 001](batch-022-part-001.jsonl), [part 002](batch-022-part-002.jsonl), [part 003](batch-022-part-003.jsonl), [part 004](batch-022-part-004.jsonl), [part 005](batch-022-part-005.jsonl), and [manifest](batch-022.manifest.json).



<!-- Consolidated dataset workflow trigger: 2026-12-20 second attempt -->
