# agentfall

**A waterfall for agent work.** One Go binary that collects OpenTelemetry traces from your agents
and shows multi-agent runs at a glance: who is working on what, what runs in parallel, what each
agent is doing right now, and what failed.

![agentfall showing product, design, eng, QA and review agents shipping one feature in parallel](docs/agentfall-trace-tree.png)

- **`agentfall serve`** is the collector and the web UI. It accepts OTLP/HTTP (protobuf and JSON)
  on `127.0.0.1:4318`, stores spans in SQLite, and serves the UI on `127.0.0.1:8080`.
- **`agentfall run`** wraps any command in a span, so you can trace an agent without changing it.
- **`agentfall prune`** deletes old or test traces.

It works with any agent system. The input is plain OTLP. Nesting comes only from the standard
`parentSpanId`, and grouping comes only from optional attributes.

## Quickstart

```sh
go install github.com/tylers2222/agentfall/cmd/agentfall@latest
agentfall serve                 # UI on http://127.0.0.1:8080, OTLP/HTTP on 127.0.0.1:4318
```

`go install` builds the server with whatever UI was last committed to `web/dist`. To build the
UI yourself (Node 20+), clone the repo and run `make build`. That writes `bin/agentfall` and a
`bin/obs` symlink.

Then point any OTLP/HTTP exporter at the collector:

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf    # or http/json
```

To see something right away, `make seed` posts a sample agent run (`testdata/agent-run.otlp.json`).

## Claude Code

Claude Code exports its own spans (`claude_code.interaction`, `claude_code.llm_request`,
`claude_code.tool`, …). Run it inside `agentfall run`: the wrapper's span becomes the task row,
and Claude Code's spans nest under it through `TRACEPARENT`. The UI shows them as **steps**
inside the task's bar, not as rows of their own.

```sh
export CLAUDE_CODE_ENABLE_TELEMETRY=1
export CLAUDE_CODE_ENHANCED_TELEMETRY_BETA=1
export OTEL_TRACES_EXPORTER=otlp
export OTEL_EXPORTER_OTLP_TRACES_PROTOCOL=http/json
export OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://127.0.0.1:4318/v1/traces
export OTEL_LOG_TOOL_DETAILS=1     # optional: Bash commands and file paths on tool spans

agentfall run --feature sign-in --kind build --attr task.title="Add sign-in form" \
  -- claude -p "add the sign-in form"
```

- Claude Code reads its parent from `TRACEPARENT` only in non-interactive mode (`claude -p`).
  Interactive sessions start their own trace.
- Claude Code sends each span when it ends, and its agent turn stays open for the whole run, so
  steps arrive before their parent. To show them in the task's bar while it runs, name the task:
  `OTEL_RESOURCE_ATTRIBUTES=work.task.span_id=<task span id>`. Inside `agentfall run`, the task
  span id is the third field of `$TRACEPARENT`.
- With `OTEL_LOG_TOOL_DETAILS=1`, each step reads like "Bash: npm test" or "Edit sign-in.tsx".
  Without it, steps show only the tool name.
- Claude Code adds account attributes (for example `user.email`) to its spans. agentfall stores
  everything it receives, so keep the collector on loopback, or set a token (see
  [Security](#security)).

If native tracing isn't available, a PostToolUse hook can send one span per tool call instead:
[`examples/claude-code/tool-span-hook.py`](examples/claude-code/tool-span-hook.py). Claude Code
removes `OTEL_*` variables from hook processes, so the hook reads its endpoint from
`AGENTFALL_ENDPOINT` (default `http://127.0.0.1:4318/v1/traces`).

## Any agent system

Send spans; set attributes where they help. Every attribute is optional. A span with none of
them still shows up, nested by `parentSpanId`.

| Attribute | What the UI does with it |
|---|---|
| `gen_ai.agent.name` | **Who did it.** Each row starts with a colored pill for the actor: `gen_ai.agent.name`, else `task.role`, else `service.name`. |
| `work.feature` | Groups spans under one **Feature** row per trace. The row is synthesized, unless one span in the group has `work.kind=feature`. |
| `work.title` | **Names the trace** in the list and the header; its features then show as tags. One span is enough (the earliest wins), so set it on the task that starts the request. Also that row's title, unless it has `task.title`. |
| `work.kind` | Free text such as `plan`, `build`, `review` or `qa`. Shown as a small tag after the title. |
| `task.title` | Short row title, preferred over the span name. |
| `worker.id` | Worker chip after the actor pill, to tell apart several agents in the same role (`eng-2` shows `W2`). `host.name` works too. |
| `work.task.span_id` | The task span this span is a step of. For exporters that send spans only when they end (Claude Code does): while a task runs, its steps arrive before their parent (the agent turn, still open), and this attaches them to the task anyway. Once the parent arrives, it decides. |
| `work.pr` | PR number, `owner/name#N` or a PR URL: a PR badge, linked to the polled PR. `vcs.change.id` works too. |
| `work.branch` | Links the span to the polled PR with this head branch. `vcs.ref.head.name` works too. |
| `vcs.repository.name` | `owner/name`: picks the right PR when several repos are polled. |
| `work.detail` | One-line result shown on the row, e.g. `12 matches`. |
| `work.attempt` | Retry number; above 1 shows a `×n` chip. |
| `work.cached` | `true`: the span returned without doing the work. |
| `agentfall.heartbeat.interval` | Seconds between re-sends of a running span. `agentfall run` sets it. A running span is stale after 3 missed heartbeats. |
| GenAI conventions | `gen_ai.operation.name`, `gen_ai.tool.name`, `gen_ai.request.model` and `gen_ai.usage.*_tokens` set icons, labels, the model and token counts. |

`work.*` is this project's own small convention for grouping agent work. Nothing else depends on
it. Resource attributes under `work.*`, `task.*`, `gen_ai.agent.*` and `worker.*` are copied onto
each span of the export (a span's own value wins), so an exporter you can only configure through
`OTEL_RESOURCE_ATTRIBUTES` can still set them.

**Idle time.** When no task runs for a long stretch (at least a minute, and a tenth of the working
time), the waterfall draws it as one narrow break, such as "16h idle", and the run's total reads
"5h 40m · 16h idle".

**Tasks and steps.** A *task* is a span with `work.*` or `task.*` attributes. Under a task, an
agent's own spans are *steps*: spans whose `service.name` differs from the task's, whose name
starts with `claude_code.`, or that have `gen_ai.*` or `span.type` attributes, plus anything
below them. Steps are drawn as marks inside the task's bar: tool calls in the actor's color,
model calls lighter, failures red. The latest step is named next to the bar. A span whose parent
is not stored, that names no task and whose service is not a task's, goes into one collapsed
**Unattached steps** row, never to the top level. Steps never count as actors in the legend or as
tasks in the summary. The chevron lists
the steps. The details panel adds totals: tool calls by name, tokens, and model time against
tool time. A failed step doesn't fail the run; the task's own status does.

**Parallelism.** Above the axis: running, done and failed task counts, and the peak number
running at once. Below it, a sparkline of how many tasks ran over time. The sidebar lists running
traces first.

Rules for the data:

- **Running spans:** a span with no end time is running, and its bar grows to "now". Send the
  same span id again with an end time to finish it. With the same start time, a running copy
  never replaces a finished one.
- **Re-runs:** a copy with a later start time replaces the stored span. To keep every attempt,
  give each one its own span id and set `work.attempt`.
- **Stale spans:** a running span is shown as failed (stale) after 3 missed heartbeats or, without
  a heartbeat attribute, after `-stale-after` (default 2h) with no update.
- **Missing parents:** a span whose parent never arrives is shown at the top level. It is never
  dropped.
- **Bad input:** one bad span never costs the rest of the export. Spans with bad ids or no start
  time are dropped and counted in `partial_success`. Everything else is repaired or truncated
  (attribute values 8 KiB, 128 attributes per span, with `work.*`, `gen_ai.*`, `vcs.*` and
  `service.*` kept first).

Raw OTLP/JSON works too. Ids are lowercase hex, and times are nanoseconds as strings. Leave out
`endTimeUnixNano` while the work runs, then post the span again with it:

```sh
curl -sS http://127.0.0.1:4318/v1/traces -H 'Content-Type: application/json' -d '{
  "resourceSpans": [{
    "resource": {"attributes": [{"key": "service.name", "value": {"stringValue": "my-agents"}}]},
    "scopeSpans": [{"spans": [{
      "traceId": "5f2b8c0d9e1a4b7c8d6e5f4a3b2c1d0e",
      "spanId": "00f067aa0ba902b7",
      "name": "Build the settings page",
      "startTimeUnixNano": "1796000000000000000",
      "endTimeUnixNano":   "1796000900000000000",
      "status": {"code": 1},
      "attributes": [
        {"key": "gen_ai.agent.name", "value": {"stringValue": "eng"}},
        {"key": "work.feature",      "value": {"stringValue": "settings"}},
        {"key": "worker.id",         "value": {"stringValue": "eng-1"}}
      ]
    }]}]
  }]
}'
```

## `agentfall run`

```sh
agentfall run --feature home --kind build --name "Home page" -- ./my-agent.sh
```

- **Nesting:** the span's parent is the inherited `TRACEPARENT`; without one, a new trace starts.
  The command gets `TRACEPARENT` pointing at the new span, so anything it starts nests under it,
  including another `agentfall run`.
- **Exports:** the span is sent when the command starts (no end time), re-sent every
  `--heartbeat` (default 1m), and sent again at exit with the exit status and
  `process.exit.code`.
- **Exit code and signals:** it returns the command's exit code (`128+n` if a signal killed it)
  and forwards SIGTERM, SIGHUP, SIGINT, SIGQUIT, SIGUSR1 and SIGUSR2.
- **No collector needed:** if the collector is down, the command still runs. The end span is
  written to a spool first (`$AGENTFALL_SPOOL_DIR`, else `~/.local/state/agentfall/spool`), then
  delivered with retries for `--retry-for` (default 30s). Later runs, and `agentfall serve` at
  start, deliver what is left. The spool is capped by `--spool-max` (default 256M).
- **Results only the command knows:** `$AGENTFALL_ATTRS_FILE` names a temp file. Append `k=v`
  lines to it and they're added to the span at exit. `status=ok` or `status=error:<message>`
  overrides the exit-code status.

```sh
agentfall run --kind build -- sh -c '
  ./my-agent.sh
  echo "work.pr=$(gh pr view --json number -q .number)" >> "$AGENTFALL_ATTRS_FILE"'
```

| Flag | |
|---|---|
| `--name` | Span name (default: the command's name). |
| `--feature`, `--kind`, `--pr`, `--branch` | Set `work.feature`, `work.kind`, `work.pr` and `work.branch`. |
| `--attr k=v` | Extra attribute; repeatable. |
| `--span-id <16 hex>` | Use this span id, for when other processes compute it to name it as their parent. |
| `--link <id>` | Extra parent as a span link: a traceparent, or a span id in this trace. Repeatable. |
| `--endpoint` | OTLP traces URL. Default: `$OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, then `$OTEL_EXPORTER_OTLP_ENDPOINT/v1/traces`, then `http://127.0.0.1:4318/v1/traces`. |
| `--heartbeat`, `--retry-for`, `--spool-dir`, `--spool-max`, `--debug` | Also `$AGENTFALL_HEARTBEAT`, `$AGENTFALL_RETRY_FOR`, `$AGENTFALL_SPOOL_DIR`, `$AGENTFALL_SPOOL_MAX`, `$AGENTFALL_DEBUG`. |

`OTEL_SERVICE_NAME` and `OTEL_RESOURCE_ATTRIBUTES` are honoured. Installed or symlinked as `obs`,
the binary acts as `agentfall run`, so `obs run …` and `obs -- <command>` both work. Older
`OBS_*` environment variable names are still read as fallbacks.

## `agentfall serve`

| Flag | Default | |
|---|---|---|
| `-addr` | `127.0.0.1:8080` | UI and API. |
| `-otlp-addr` | `127.0.0.1:4318` | OTLP/HTTP ingest. `:0` lets the OS pick a port. |
| `-db` | `$AGENTFALL_DB`, else `agentfall.db` | SQLite file. |
| `-retain` | `30d` | Traces with no write for this long are deleted, hourly. `0` keeps everything. |
| `-ui-token` | `$AGENTFALL_UI_TOKEN` | Require a token for the UI and API. See [Security](#security). |
| `-repo owner/name` | off | Poll this repo's pull requests with the `gh` CLI (repeatable). Stacked PRs show as `PR #13 on #12`. |
| `-gh`, `-pr-poll`, `-pr-limit` | `gh`, `1m`, `100` | PR poller settings. |
| `-stale-after` | `2h` | When a running span with no heartbeat is shown as stale. |
| `-queue-bytes` | 64 MiB | Exports waiting for the writer. Past it, ingest answers 503 and exporters retry. |
| `-spool-dir` | as `agentfall run` | Spooled exports for this collector are ingested at start. |

### Pruning

```sh
agentfall prune -db agentfall.db --older-than 7d
agentfall prune -db agentfall.db --trace 5f2b8c0d9e1a4b7c8d6e5f4a3b2c1d0e   # repeatable
agentfall prune -db agentfall.db --trace '5f2b*' --dry-run                 # a prefix; list only
```

It is safe to run while `agentfall serve` is running.

### API

- `GET /api/traces`: recent traces, newest activity first. `?limit=N` (default 100, at most
  1000); the `X-Next-Cursor` response header, passed as `?before=`, pages further.
- `GET /api/traces/{traceId}`: one trace, as the UI draws it.
- `GET /api/prs`: polled pull requests.
- `GET /api/system`: version and uptime.
- `GET /api/health`: liveness (no token needed).

The UI port is read-only: other methods answer 405. `#<traceId>` in the UI's URL opens that
trace.

## Security

- **Loopback by default.** Both ports bind to `127.0.0.1`. Nothing is reachable from other
  machines unless you change `-addr` or `-otlp-addr`.
- **Optional token.** With `-ui-token` (or `$AGENTFALL_UI_TOKEN`), the UI and API need
  `Authorization: Bearer …`, an `X-Agentfall-Token` header, or one visit with `?token=…`, which
  sets a cookie (SameSite=Lax). Set a token whenever the UI listens beyond loopback. Cookies are
  scoped to a hostname, not a port, so if other services share the hostname, give agentfall a
  hostname of its own or use the header.
- **The OTLP port has no auth.** Keep it on loopback, or put it behind something that does.
- **No outbound calls**, except `gh` when you pass `-repo`. No webhooks.
- Traces can contain whatever your agents send, including prompts, commands and account
  attributes. They stay in the local SQLite file.

## Running it as a service

`deploy/agentfall.service.in` is a systemd user unit template. `make deploy` builds a static
Linux binary for the target's architecture and installs the binary, the unit and an `obs`
symlink:

```sh
make deploy HOST=me@server SERVE_ARGS="-addr 127.0.0.1:8080 -repo owner/name"   # over ssh
make deploy VM=my-vm      SERVE_ARGS="-addr 127.0.0.1:8080"                     # OrbStack
```

The unit stores data in `~/.local/share/agentfall/agentfall.db` and reads
`~/.config/agentfall/env` if it exists (for example `AGENTFALL_UI_TOKEN=…`, mode 600). Linking
`obs` into `/usr/local/bin` needs passwordless sudo; without it, `make deploy` prints the command
to run.

Tip: on OrbStack, a machine's `0.0.0.0` ports are forwarded to the Mac and, with
`machines.expose_ports_to_lan`, to your LAN. Keep `127.0.0.1`, or set a token.

## Development

```sh
make dev-api      # Go server on :8080 / :4318
make dev-web      # Vite on :5173, proxying /api
make test         # go test -race ./...
```

The waterfall component in `web/src/components/ui/agent-trace.tsx` started from a third-party
component; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

MIT. See [LICENSE](LICENSE).
