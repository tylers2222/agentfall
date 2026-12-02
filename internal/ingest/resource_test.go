package ingest

import "testing"

// Resource attributes the UI reads (work.*, task.*, gen_ai.agent.*, worker.*)
// are copied onto each span, without overriding the span's own.
func TestResourceAttributesReachSpans(t *testing.T) {
	body := []byte(`{"resourceSpans":[{"resource":{"attributes":[
		{"key":"service.name","value":{"stringValue":"claude-code"}},
		{"key":"work.task.span_id","value":{"stringValue":"00f067aa0ba902b7"}},
		{"key":"worker.id","value":{"stringValue":"eng-1"}},
		{"key":"gen_ai.agent.name","value":{"stringValue":"eng"}},
		{"key":"host.arch","value":{"stringValue":"arm64"}}]},
	  "scopeSpans":[{"spans":[{"traceId":"5f2b8c0d9e1a4b7c8d6e5f4a3b2c1d0e","spanId":"1111111111111111",
		"name":"claude_code.tool","startTimeUnixNano":"1796000000000000000",
		"attributes":[{"key":"worker.id","value":{"stringValue":"own"}}]}]}]}]}`)
	spans, err := decodeJSON(body)
	if err != nil || len(spans) != 1 {
		t.Fatal(err)
	}
	a := spans[0].Attributes
	if a["work.task.span_id"] != "00f067aa0ba902b7" || a["gen_ai.agent.name"] != "eng" || a["worker.id"] != "own" || a["host.arch"] != nil {
		t.Fatalf("attributes: %v", a)
	}
}
