# FuzeCLI API

FuzeCLI exposes a local HTTP API and an embedded web application.

## Web application

Start the polished local interface with:

```powershell
aicli app
```

Open:

```text
http://127.0.0.1:8787
```

The interface is embedded into the FuzeCLI executable. It does not require Node, npm, a separate frontend server, or an internet connection.

The web app includes:

- Chat with provider and model selection
- Automatic generated-file application
- Workspace file browser and text preview
- Session activity/history
- Provider/model settings
- Provider-key configuration status without exposing key values
- Responsive navigation for smaller screens

## GitHub authentication

Studio uses the official GitHub CLI instead of collecting a personal access token in the browser.

```powershell
aicli github auth login
aicli github auth status
```

The GitHub panel starts the same browser sign-in flow. Complete any prompts in the terminal that launched FuzeCLI. The local API exposes `POST /v1/github/auth/login` to start sign-in, `GET /v1/github/auth/login/status` to inspect its progress, `GET /v1/github/status` to check the account, and `DELETE /v1/github/auth` to disconnect GitHub access from Studio. Disconnect does not revoke or remove the GitHub CLI's own session.

## API

Start the API with:

```powershell
aicli api
```

The default address is:

```text
http://127.0.0.1:8787
```

A non-loopback address is refused unless `FUZECLI_API_TOKEN` is configured.

Example:

```powershell
$env:FUZECLI_API_TOKEN="replace-with-a-long-random-token"
aicli api --addr 0.0.0.0:8787
```

External API requests must send:

```http
Authorization: Bearer YOUR_TOKEN
```

The browser application uses a short-lived local HttpOnly session cookie and strict local-origin checks instead of placing the API token in browser JavaScript.

## Endpoints

### Health

```http
GET /v1/health
```

### Project health

```http
GET /v1/project/health
```

Returns a read-only scan of common project manifests, Git metadata, relevant runtime availability, and likely test-file naming patterns. The endpoint does not execute project commands or run tests. The `overall` field is `attention` when a required manifest or runtime check needs attention; test-file detection is informational only.

### Configuration

```http
GET /v1/config
POST /v1/config
```

The GET response contains provider names, default models, configuration status, and workspace path. It never contains provider API-key values.

### Chat

```http
POST /v1/chat
Content-Type: application/json
```

```json
{
  "prompt": "Review app.js and fix the null handling",
  "files": ["app.js"],
  "provider": "gemini",
  "model": "gemini-2.5-flash",
  "apply": true
}
```

`files` contains workspace-relative UTF-8 text paths. Each attachment is limited to 64 KiB and the request body is capped.

### Agent execution and run history

Start a tool-enabled agent run:

```http
POST /v1/agent/run
Content-Type: application/json
```

The response includes a `run_id`. Use it to inspect the persisted execution record:

```http
GET /v1/agent/runs
GET /v1/agent/runs?id=RUN_ID
```

Cancel an active run:

```http
DELETE /v1/agent/runs?id=RUN_ID
```

Cancellation returns HTTP 202 when the cancellation signal is accepted. The run record subsequently reports `cancelled` after the agent loop exits. A completed, interrupted, or approval-waiting run cannot be cancelled.

Run records contain provider/model identifiers, status, phase, bounded progress messages, step/tool-call counts, timestamps, and successfully changed workspace paths. They intentionally do not persist prompts, conversation messages, tool arguments, or raw tool results.

After a process restart, runs that were still marked `running` are changed to `interrupted`. They are not automatically replayed. This prevents accidental duplicate tool side effects. Mid-run continuation and approval restoration are not currently supported.

### Read a file

```http
GET /v1/file?path=src/app.js
```

### List files

```http
GET /v1/files
GET /v1/files?prefix=src
```

### History

```http
GET /v1/history
```

### Touched files

```http
GET /v1/touched
```

## API keys

Provider keys are stored locally by FuzeCLI. The simple CLI command is:

```powershell
aicli apikey set gemini YOUR_KEY
aicli apikey set openai YOUR_KEY
aicli apikey set groq YOUR_KEY
aicli apikey set anthropic YOUR_KEY
```

Check status:

```powershell
aicli apikey status
```

Remove a key:

```powershell
aicli apikey clear gemini
```

Keys are never returned through the web configuration endpoint.

See [SECURITY.md](SECURITY.md) for the security model.


## Request limits

The local API applies endpoint-aware per-client limits to prevent accidental request storms. POST /v1/chat allows 12 requests per minute, POST /v1/upload allows 20 requests per minute, POST /v1/file allows 60 requests per minute, and GET /v1/models allows 30 requests per minute. Other endpoints default to 120 requests per minute. Chat execution is capped at four concurrent requests. A rejected request returns HTTP 429 or 503 and includes Retry-After. Successful authorized requests include an X-Request-ID header for troubleshooting.
