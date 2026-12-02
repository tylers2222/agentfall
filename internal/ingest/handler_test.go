package ingest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/tylers2222/agentfall/internal/domain"
	"github.com/tylers2222/agentfall/internal/spool"
)

func post(t *testing.T, h http.Handler, contentType string, body []byte, gz bool) *httptest.ResponseRecorder {
	t.Helper()
	if gz {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		_, _ = w.Write(body)
		_ = w.Close()
		body = buf.Bytes()
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if gz {
		req.Header.Set("Content-Encoding", "gzip")
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestJSONExport(t *testing.T) {
	body, err := os.ReadFile("../../testdata/agent-run.otlp.json")
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	p := New(rec, Options{})
	rr := post(t, Handler(p, quietLogger()), "application/json", body, true)
	if rr.Code != http.StatusOK || strings.TrimSpace(rr.Body.String()) != "{}" {
		t.Fatalf("status %d: %s", rr.Code, rr.Body)
	}
	p.Close()

	if len(rec.spans) != 13 {
		t.Fatalf("got %d spans, want 13", len(rec.spans))
	}
	var tests1 domain.Span
	for _, s := range rec.spans {
		if s.StatusMessage == "2 failing" {
			tests1 = s
		}
	}
	if tests1.Status != domain.StatusError || tests1.Service != "coding-agent" || tests1.ParentSpanID != "0000000000000001" {
		t.Fatalf("decoded span wrong: %+v", tests1)
	}
	if got := tests1.End.Sub(tests1.Start); got != 1720*time.Millisecond {
		t.Fatalf("duration %v, want 1.72s", got)
	}
}

func str(s string) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: s}}
}

func dbl(f float64) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_DoubleValue{DoubleValue: f}}
}

// Real OTel SDKs send ExportTraceServiceRequest, which has the same wire
// format as TracesData (field 1, repeated ResourceSpans).
func TestProtobufExportWithPartialSuccessAndNaN(t *testing.T) {
	good := &tracepb.Span{
		TraceId: bytes.Repeat([]byte{0xab}, 16), SpanId: bytes.Repeat([]byte{0xcd}, 8), Name: "chat",
		StartTimeUnixNano: uint64(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano()),
		Attributes: []*commonpb.KeyValue{
			{Key: "gen_ai.usage.input_tokens", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 42}}},
			{Key: "nan", Value: dbl(math.NaN())},
			{Key: "inf", Value: dbl(math.Inf(-1))},
			{Key: "list", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{
				Values: []*commonpb.AnyValue{dbl(math.Inf(1)), str("x")}}}}},
		},
		Status: &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR, Message: "boom"},
	}
	bad := &tracepb.Span{TraceId: []byte{1, 2}, SpanId: bytes.Repeat([]byte{1}, 8), Name: "short trace id", StartTimeUnixNano: 1}
	req := &tracepb.TracesData{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource:   &resourcepb.Resource{Attributes: []*commonpb.KeyValue{{Key: "service.name", Value: str("svc")}}},
		ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{good, bad}}},
	}}}
	body, _ := proto.Marshal(req)

	rec := &recorder{}
	p := New(rec, Options{})
	rr := post(t, Handler(p, quietLogger()), "application/x-protobuf", body, false)
	p.Close()
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("status %d %s", rr.Code, rr.Header().Get("Content-Type"))
	}
	// ExportTraceServiceResponse.partial_success (1) { rejected_spans (1), error_message (2) }
	num, typ, n := protowire.ConsumeTag(rr.Body.Bytes())
	ps, _ := protowire.ConsumeBytes(rr.Body.Bytes()[n:])
	_, _, n2 := protowire.ConsumeTag(ps)
	rejected, n3 := protowire.ConsumeVarint(ps[n2:])
	_, _, n4 := protowire.ConsumeTag(ps[n2+n3:])
	msg, _ := protowire.ConsumeString(ps[n2+n3+n4:])
	if num != 1 || typ != protowire.BytesType || rejected != 1 || !strings.Contains(msg, "traceId") {
		t.Fatalf("partial success: field %d rejected %d msg %q", num, rejected, msg)
	}

	if len(rec.spans) != 1 {
		t.Fatalf("kept %d spans, want the 1 good one", len(rec.spans))
	}
	s := rec.spans[0]
	if s.TraceID != "abababababababababababababababab" || s.Service != "svc" || s.Status != domain.StatusError ||
		s.Attributes["gen_ai.usage.input_tokens"] != int64(42) {
		t.Fatalf("fields: %+v", s)
	}
	if s.Attributes["nan"] != "NaN" || s.Attributes["inf"] != "-Inf" || s.Attributes["list"].([]any)[0] != "+Inf" {
		t.Fatalf("NaN/Inf not sanitised: %#v", s.Attributes)
	}
	if _, err := json.Marshal(s.Attributes); err != nil {
		t.Fatalf("attributes must be storable as JSON: %v", err)
	}
}

func TestJSONPartialSuccessAndRepairs(t *testing.T) {
	body := []byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[
	 {"traceId":"abc","spanId":"def","name":"bad ids","startTimeUnixNano":"1796000000000000000"},
	 {"traceId":"00000000000000000000000000000000","spanId":"0000000000000001","name":"zero trace","startTimeUnixNano":"1796000000000000000"},
	 {"traceId":"0af7651916cd43dd8448eb211c80319c","spanId":"b7ad6b7169203331","name":"no start"},
	 {"traceId":"0af7651916cd43dd8448eb211c80319c","spanId":"00f067aa0ba902b7","parentSpanId":"zzzz","name":"fixable",
	  "startTimeUnixNano":"1796000000000000000","endTimeUnixNano":"1795000000000000000",
	  "links":[{"traceId":"x","spanId":"y"}],
	  "attributes":[{"key":"big","value":{"stringValue":"` + strings.Repeat("é", 600000) + `"}}]}
	]}]}]}`)
	rec := &recorder{}
	p := New(rec, Options{})
	rr := post(t, Handler(p, quietLogger()), "application/json", body, false)
	p.Close()
	var resp struct {
		PartialSuccess struct {
			RejectedSpans string `json:"rejectedSpans"`
			ErrorMessage  string `json:"errorMessage"`
		} `json:"partialSuccess"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if rr.Code != http.StatusOK || resp.PartialSuccess.RejectedSpans != "3" {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if len(rec.spans) != 1 {
		t.Fatalf("kept %d, want 1", len(rec.spans))
	}
	s := rec.spans[0]
	big := s.Attributes["big"].(string)
	if s.ParentSpanID != "" || !s.End.Equal(s.Start) || len(s.Links) != 0 || len(big) > maxValueBytes || !strings.HasSuffix(big, "…") {
		t.Fatalf("repairs: parent %q end %v links %v big %d bytes", s.ParentSpanID, s.End.Sub(s.Start), s.Links, len(big))
	}
}

func TestQueueFullAnswers503(t *testing.T) {
	body, _ := os.ReadFile("../../testdata/agent-run.otlp.json")
	rec := &recorder{entered: make(chan struct{}, 10), release: make(chan struct{})}
	p := New(rec, Options{QueueBytes: int64(len(body)), MaxBatch: 1})
	h := Handler(p, quietLogger())

	post(t, h, "application/json", body, false)
	<-rec.entered
	post(t, h, "application/json", body, false) // fills the byte budget
	rr := post(t, h, "application/json", body, false)
	if rr.Code != http.StatusServiceUnavailable || rr.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d (Retry-After %q), want 503 with Retry-After", rr.Code, rr.Header().Get("Retry-After"))
	}
	close(rec.release)
	p.Close()
}

func TestRejectsUnreadableRequests(t *testing.T) {
	p := New(&recorder{}, Options{})
	defer p.Close()
	h := Handler(p, quietLogger())
	if rr := post(t, h, "text/plain", []byte("x"), false); rr.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: got %d, want 415", rr.Code)
	}
	if rr := post(t, h, "application/json", []byte("{nope"), false); rr.Code != http.StatusBadRequest {
		t.Errorf("malformed json: got %d, want 400", rr.Code)
	}
	if rr := post(t, h, "application/x-protobuf", []byte{0xff, 0xff, 0xff}, false); rr.Code != http.StatusBadRequest {
		t.Errorf("malformed protobuf: got %d, want 400", rr.Code)
	}
}

func TestFlushSpool(t *testing.T) {
	dir := t.TempDir()
	good, _ := os.ReadFile("../../testdata/agent-run.otlp.json")
	if _, err := spool.Write(dir, "", good, 0); err != nil {
		t.Fatal(err)
	}
	_, _ = spool.Write(dir, "", []byte("{not json"), 0)
	rec := &recorder{}
	p := New(rec, Options{})
	n, bad := FlushSpool(dir, func(string) bool { return true }, p)
	p.Close()
	left, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	moved, _ := filepath.Glob(filepath.Join(dir, "*.bad"))
	if n != 1 || bad != 1 || rec.count() != 13 || len(left) != 0 || len(moved) != 1 {
		t.Fatalf("ingested %d bad %d spans %d left %v moved %v", n, bad, rec.count(), left, moved)
	}
}

func TestJSONNaNStringAndMalformedSpan(t *testing.T) {
	spans, err := decodeJSON([]byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[
	 {"traceId":"5f2b8c0d9e1a4b7c8d6e5f4a3b2c1d0e","spanId":"00f067aa0ba902b7","name":"good","startTimeUnixNano":"1796000000000000000",
	  "attributes":[{"key":"n","value":{"doubleValue":"NaN"}},{"key":"i","value":{"doubleValue":"-Infinity"}},{"key":"f","value":{"doubleValue":1.5}}]},
	 {"traceId":"5f2b8c0d9e1a4b7c8d6e5f4a3b2c1d0e","spanId":"00f067aa0ba902b8","name":"bad","startTimeUnixNano":"soon"}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	kept, rejected, reason := sanitize(spans)
	if len(kept) != 1 || rejected != 1 || !strings.Contains(reason, "invalid integer") {
		t.Fatalf("kept %d rejected %d reason %q", len(kept), rejected, reason)
	}
	a := kept[0].Attributes
	if a["n"] != "NaN" || a["i"] != "-Inf" || a["f"] != 1.5 {
		t.Errorf("attrs %#v", a)
	}
}

// R2-5: invalid UTF-8 in one string must not cost the batch.
func TestProtobufInvalidUTF8IsRepaired(t *testing.T) {
	start := uint64(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	mk := func(id byte, name string) *tracepb.Span {
		return &tracepb.Span{TraceId: bytes.Repeat([]byte{0xab}, 16), SpanId: bytes.Repeat([]byte{id}, 8), Name: name,
			StartTimeUnixNano: start, Attributes: []*commonpb.KeyValue{{Key: "k", Value: str("v-QQQQ")}}}
	}
	req := &tracepb.TracesData{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource:   &resourcepb.Resource{Attributes: []*commonpb.KeyValue{{Key: "service.name", Value: str("svc")}}},
		ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{mk(1, "good"), mk(2, "bad-ZZZZ")}}},
	}}}
	body, _ := proto.Marshal(req)
	// proto.Marshal refuses invalid UTF-8, so swap it in at the same length.
	body = bytes.ReplaceAll(body, []byte("ZZZZ"), []byte{0xff, 0xfe, 'a', 0xc3})
	body = bytes.Replace(body, []byte("QQQQ"), []byte{0xed, 0xa0, 0x80, 'b'}, 1) // a surrogate, in an attribute
	if proto.Unmarshal(body, &tracepb.TracesData{}) == nil {
		t.Fatal("test body should be invalid UTF-8")
	}
	rec := &recorder{}
	p := New(rec, Options{})
	rr := post(t, Handler(p, quietLogger()), "application/x-protobuf", body, false)
	p.Close()
	if rr.Code != http.StatusOK || len(rec.spans) != 2 {
		t.Fatalf("status %d, kept %d", rr.Code, len(rec.spans))
	}
	for _, s := range rec.spans {
		if !utf8.ValidString(s.Name) || !utf8.ValidString(s.Attributes["k"].(string)) || s.Service != "svc" {
			t.Errorf("%q %q", s.Name, s.Attributes["k"])
		}
	}
	if rec.spans[1].Name != "bad-\uFFFDa\uFFFD" {
		t.Errorf("name %q", rec.spans[1].Name)
	}
}

// R2-3: the attribute cap is deterministic and keeps the attributes the UI reads.
func TestAttrCapKeepsWorkAttrs(t *testing.T) {
	for range 20 {
		a := map[string]any{"work.feature": "home", "gen_ai.agent.name": "x", "vcs.change.id": "1", "zz.obs": 1}
		for i := range 200 {
			a[fmt.Sprintf("a%03d", i)] = i
		}
		kept, _, _ := sanitize([]domain.Span{{TraceID: strings.Repeat("ab", 16), SpanID: strings.Repeat("cd", 8),
			Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Attributes: a}})
		got := kept[0].Attributes
		if len(got) != maxAttrs || got["work.feature"] != "home" || got["gen_ai.agent.name"] != "x" ||
			got["vcs.change.id"] != "1" || got["a000"] != 0 || got["a124"] != 124 || got["a125"] != nil {
			t.Fatalf("%d kept; feature %v a124 %v a125 %v", len(got), got["work.feature"], got["a124"], got["a125"])
		}
	}
}

// R3-2: obs serve only ingests exports spooled for its own address.
func TestEndpointMatcher(t *testing.T) {
	loop := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4318}
	any := &net.TCPAddr{IP: net.IPv4zero, Port: 4318}
	for _, c := range []struct {
		addr *net.TCPAddr
		url  string
		want bool
	}{
		{loop, "http://127.0.0.1:4318/v1/traces", true},
		{loop, "http://localhost:4318/v1/traces", true},
		{loop, "http://127.0.0.1:4319/v1/traces", false},
		{loop, "http://10.9.9.9:4318/v1/traces", false},
		{loop, "http://collector.example:4318/v1/traces", false},
		{any, "http://127.0.0.1:4318/v1/traces", true},
		{any, "http://192.0.2.77:4318/v1/traces", false},
		{loop, "not a url", false},
	} {
		if got := EndpointMatcher(c.addr)(c.url); got != c.want {
			t.Errorf("%v %s: got %v", c.addr, c.url, got)
		}
	}
}

func TestFlushSpoolSkipsOtherCollectors(t *testing.T) {
	dir := t.TempDir()
	good, _ := os.ReadFile("../../testdata/agent-run.otlp.json")
	mine, _ := spool.Write(dir, "http://127.0.0.1:4318/v1/traces", good, 0)
	theirs, _ := spool.Write(dir, "http://elsewhere:4318/v1/traces", good, 0)
	p := New(&recorder{}, Options{})
	n, _ := FlushSpool(dir, EndpointMatcher(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4318}), p)
	p.Close()
	if _, err := os.Stat(mine); n != 1 || err == nil {
		t.Fatalf("own export: ingested %d, still there: %v", n, err == nil)
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Fatal("another collector's export was touched")
	}
}
