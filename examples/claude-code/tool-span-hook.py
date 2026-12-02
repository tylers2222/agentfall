#!/usr/bin/env python3
"""Claude Code PostToolUse hook: one OpenTelemetry span per tool call.

The span's parent is the TRACEPARENT the hook inherits from the claude
process (for example from `agentfall run -- claude -p ...`). Without one, spans of
a session share a trace derived from its session_id.

Claude Code strips OTEL_* variables from hook processes, so the endpoint
comes from AGENTFALL_ENDPOINT (or OBS_ENDPOINT; default http://127.0.0.1:4318/v1/traces).
The hook never fails the tool: every error is swallowed.
"""
import hashlib
import json
import os
import re
import secrets
import sys
import time
import urllib.request


def main():
    event = json.load(sys.stdin)
    if event.get("hook_event_name") != "PostToolUse":
        return
    now = time.time_ns()
    took_ms = event.get("duration_ms") or 0
    tool = event.get("tool_name", "tool")

    m = re.fullmatch(r"00-([0-9a-f]{32})-([0-9a-f]{16})-[0-9a-f]{2}", os.environ.get("TRACEPARENT", ""))
    if m:
        trace_id, parent_id = m.group(1), m.group(2)
    else:
        trace_id = hashlib.sha256(("session:" + event.get("session_id", "")).encode()).hexdigest()[:32]
        parent_id = None

    def attr(k, v):
        return {"key": k, "value": {"stringValue": str(v)}}

    span = {
        "traceId": trace_id,
        "spanId": secrets.token_hex(8),
        "name": "execute_tool " + tool,
        "startTimeUnixNano": str(now - int(took_ms * 1_000_000)),
        "endTimeUnixNano": str(now),
        "attributes": [
            attr("gen_ai.operation.name", "execute_tool"),
            attr("gen_ai.tool.name", tool),
            attr("gen_ai.tool.call.id", event.get("tool_use_id", "")),
            attr("gen_ai.conversation.id", event.get("session_id", "")),
        ],
    }
    if parent_id:
        span["parentSpanId"] = parent_id
    body = json.dumps({"resourceSpans": [{
        "resource": {"attributes": [attr("service.name", "claude-code")]},
        "scopeSpans": [{"scope": {"name": "claude-code-hook"}, "spans": [span]}],
    }]}).encode()
    req = urllib.request.Request(
        os.environ.get("AGENTFALL_ENDPOINT") or os.environ.get("OBS_ENDPOINT") or "http://127.0.0.1:4318/v1/traces",
        data=body, headers={"Content-Type": "application/json"})
    urllib.request.urlopen(req, timeout=2).read()


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass
