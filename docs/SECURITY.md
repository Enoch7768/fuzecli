# FuzeCLI Security

FuzeCLI is designed as a local-first coding assistant. Its security boundary is the user's workspace, the local configuration directory, and the provider connection selected by the user.

## Provider credentials

Provider API keys are stored in `%APPDATA%\\aicli\\config.yaml`. FuzeCLI creates the configuration directory with restrictive permissions and the configuration file with owner-only permissions where the operating system supports them. The web settings endpoint never returns the key value; it returns only whether a key is configured.

The web application sends a new key only when the user explicitly enters one. Clearing a key removes it from the local configuration.

## Local web boundary

The web application binds to `127.0.0.1:8787` by default. State-changing web endpoints and browser WebSocket upgrades reject foreign browser origins and require the browser origin authority to match the request host and port exactly; this prevents a different local port or loopback hostname from borrowing the UI session. Token-authenticated non-browser WebSocket clients may omit the Origin header. Responses include restrictive security headers including a Content Security Policy, frame protection, MIME sniffing protection, and a no-referrer policy.

Intentional non-loopback API deployments require `Authorization: Bearer ...` using `FUZECLI_API_TOKEN`. The browser UI does not place that token in JavaScript.

## Workspace isolation

Generated paths must be relative to the active workspace. Absolute paths, drive-qualified paths, traversal segments, and symlink paths that escape the workspace are rejected.

Workspace context is filtered before it is sent to a model. FuzeCLI always excludes known secret-bearing paths including `.env*`, private-key formats, credential/secret files, and common local credential stores. Projects can add further exclusions in a root `.aicliignore` file. Ignore rules only add restrictions; they cannot override the built-in secret blocklist.

Binary files and common dependency/build directories are excluded from automatic workspace context. Large text files are split into bounded source chunks before being assembled into model context.

Workspace attachments are limited to UTF-8 text and capped at 64 KiB per file in the web and terminal interfaces. The web interface caps a message's attachment payload at 256 KiB and six files.

## Generated code

A model-generated file plan is parsed as strict JSON before it can change the workspace. Unknown JSON fields, invalid actions, invalid paths, and non-empty delete content are rejected.

When a complete valid generation JSON document is detected during streaming, FuzeCLI applies it immediately and ends that response. It does not wait for the model to continue with unrelated trailing text.

Model-provided shell commands are informational data only. FuzeCLI does not automatically execute commands returned inside generation JSON.

File replacement is performed through a temporary file followed by a rename. Conversation state and file hashes are stored locally in `.aicli/`.

## Agent tool approvals

Studio mutation approvals are scoped to the exact tool name and canonical JSON argument object, not merely to a tool category. The confirmation dialog displays the requested tool and arguments before the user approves them. An approval is consumed after one matching call and cannot authorize changed arguments or a repeated call. File deletions require separate path-specific confirmation, also consumed after use. Legacy tool-name-only approvals are rejected.

## Recovery

FuzeCLI provides explicit local snapshots through `aicli snapshot` and restoration through `aicli restore`. Snapshots are stored under `.aicli/snapshots` with restrictive directory permissions. Restoring a snapshot is deliberately explicit and does not execute commands or remove unrelated workspace files.

For source-controlled projects, use `aicli status` and `aicli diff` to inspect the Git working tree before and after an AI-assisted change.

## Response lifecycle

Streaming providers emit a terminal completion signal through the provider interface. The web server converts completed work into a dedicated `chat_end` event. The web client unlocks the composer exactly once when that event arrives, allowing the next message to be sent immediately.

## Threat model limitations

FuzeCLI cannot guarantee that arbitrary user code, dependencies, provider output, or a workspace is malware-free. Verification commands, agent test/build runners, and runtime-preview applications still execute code from the workspace under the current operating-system user and are not a sandbox. FuzeCLI removes common credential-bearing environment variables and credential-helper pointers before starting these subprocesses, but this does not prevent code from reading files or using other permissions available to that user. Review project scripts and use an OS-level sandbox/container for untrusted repositories. FuzeCLI limits what it executes automatically and restricts generated writes to the workspace boundary, but users should still use normal operating-system, dependency, source-control, and endpoint-security practices.


## Workspace snapshots

Snapshots include only regular, non-symlink workspace files and reject unsafe archive paths, symlinked restore parents, and non-regular restore targets. Snapshot creation and restoration are bounded to 500 files, 20 MiB per file, and 100 MiB total uncompressed data; archives are limited to 110 MiB. Retention keeps at most 20 archives and 500 MiB, pruning the oldest archives first.

## Outbound HTTP requests

Agent HTTP requests to remote hosts require HTTPS, an exact hostname allowlist, and public DNS results. The HTTP transport resolves the destination again when dialing, rejects private, loopback, link-local, and reserved address ranges, and connects directly to a validated IP address so a DNS change between validation and connection cannot redirect the request to an internal service. Local HTTP requests are restricted to loopback addresses, including redirect targets. Environment-configured HTTP proxies are not used for these requests.

## API abuse resistance

The local HTTP API applies per-client, per-endpoint fixed-window rate limits. Chat requests are capped at 12 per minute, uploads at 20 per minute, file writes at 60 per minute, and model discovery at 30 per minute. Other endpoints default to 120 requests per minute. Chat execution is additionally bounded to four concurrent requests. Rejected requests return HTTP 429 or 503 with a retry hint.

Each authorized request receives an X-Request-ID response header to make local troubleshooting and telemetry correlation easier. Request IDs contain no credentials or user content.

## Vulnerability reporting

Do not publish suspected vulnerabilities in a public issue. See the repository-level [SECURITY.md](../SECURITY.md) for reporting guidance and the preferred private reporting path.

Security reports should never contain API keys, passwords, private keys, or other secrets.
