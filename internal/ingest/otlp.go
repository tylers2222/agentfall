package ingest

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/tylers2222/agentfall/internal/domain"
)

// decodeProtobuf decodes an OTLP/HTTP binary export request.
//
// ExportTraceServiceRequest and TracesData share one wire format (field 1,
// repeated ResourceSpans), so decoding into TracesData avoids importing the
// collector package and, with it, gRPC.
func decodeProtobuf(body []byte) ([]domain.Span, error) {
	var req tracepb.TracesData
	if err := proto.Unmarshal(body, &req); err != nil {
		// proto3 rejects a whole message for one string with invalid UTF-8.
		// Repair those strings on the wire and try again, so one bad
		// attribute doesn't cost the batch.
		fixed, ferr := fixUTF8(body, req.ProtoReflect().Descriptor(), 0)
		if ferr != nil || proto.Unmarshal(fixed, &req) != nil {
			return nil, fmt.Errorf("decode protobuf: %w", err)
		}
	}
	var out []domain.Span
	for _, rs := range req.GetResourceSpans() {
		resource := pbAttrs(rs.GetResource().GetAttributes())
		service := serviceName(resource)
		for _, ss := range rs.GetScopeSpans() {
			for _, s := range ss.GetSpans() {
				out = append(out, domain.Span{
					TraceID:       hex.EncodeToString(s.GetTraceId()),
					SpanID:        hex.EncodeToString(s.GetSpanId()),
					ParentSpanID:  hex.EncodeToString(s.GetParentSpanId()),
					Name:          s.GetName(),
					Service:       service,
					Start:         unixNano(s.GetStartTimeUnixNano()),
					End:           unixNano(s.GetEndTimeUnixNano()),
					Status:        pbStatus(s.GetStatus().GetCode()),
					StatusMessage: s.GetStatus().GetMessage(),
					Attributes:    withResource(pbAttrs(s.GetAttributes()), resource),
					Links:         pbLinks(s.GetLinks()),
				})
			}
		}
	}
	return out, nil
}

func pbLinks(links []*tracepb.Span_Link) []domain.Link {
	var out []domain.Link
	for _, l := range links {
		out = append(out, domain.Link{TraceID: hex.EncodeToString(l.GetTraceId()), SpanID: hex.EncodeToString(l.GetSpanId())})
	}
	return out
}

func pbStatus(c tracepb.Status_StatusCode) domain.StatusCode {
	switch c {
	case tracepb.Status_STATUS_CODE_OK:
		return domain.StatusOK
	case tracepb.Status_STATUS_CODE_ERROR:
		return domain.StatusError
	}
	return domain.StatusUnset
}

func pbAttrs(kvs []*commonpb.KeyValue) map[string]any {
	if len(kvs) == 0 {
		return nil
	}
	m := make(map[string]any, len(kvs))
	for _, kv := range kvs {
		m[kv.GetKey()] = pbValue(kv.GetValue())
	}
	return m
}

func pbValue(v *commonpb.AnyValue) any {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_BoolValue:
		return x.BoolValue
	case *commonpb.AnyValue_IntValue:
		return x.IntValue
	case *commonpb.AnyValue_DoubleValue:
		return x.DoubleValue
	case *commonpb.AnyValue_BytesValue:
		return x.BytesValue
	case *commonpb.AnyValue_ArrayValue:
		vals := x.ArrayValue.GetValues()
		out := make([]any, len(vals))
		for i, e := range vals {
			out[i] = pbValue(e)
		}
		return out
	case *commonpb.AnyValue_KvlistValue:
		return pbAttrs(x.KvlistValue.GetValues())
	}
	return nil
}

// OTLP/JSON differs from canonical protobuf JSON: ids are hex rather than
// base64, and 64-bit integers may be strings or numbers. These types follow
// the OTLP/JSON encoding rules.

type jsonRequest struct {
	ResourceSpans []struct {
		Resource struct {
			Attributes []jsonKV `json:"attributes"`
		} `json:"resource"`
		ScopeSpans []struct {
			// Raw, so one malformed span is rejected on its own.
			Spans []json.RawMessage `json:"spans"`
		} `json:"scopeSpans"`
	} `json:"resourceSpans"`
}

type jsonSpan struct {
	TraceID           string     `json:"traceId"`
	SpanID            string     `json:"spanId"`
	ParentSpanID      string     `json:"parentSpanId"`
	Name              string     `json:"name"`
	StartTimeUnixNano flexUint64 `json:"startTimeUnixNano"`
	EndTimeUnixNano   flexUint64 `json:"endTimeUnixNano"`
	Attributes        []jsonKV   `json:"attributes"`
	Links             []struct {
		TraceID string `json:"traceId"`
		SpanID  string `json:"spanId"`
	} `json:"links"`
	Status struct {
		Code    flexStatus `json:"code"`
		Message string     `json:"message"`
	} `json:"status"`
}

type jsonKV struct {
	Key   string    `json:"key"`
	Value jsonValue `json:"value"`
}

type jsonValue struct {
	StringValue *string     `json:"stringValue"`
	BoolValue   *bool       `json:"boolValue"`
	IntValue    *flexUint64 `json:"intValue"`
	DoubleValue *flexFloat  `json:"doubleValue"`
	ArrayValue  *struct {
		Values []jsonValue `json:"values"`
	} `json:"arrayValue"`
	KvlistValue *struct {
		Values []jsonKV `json:"values"`
	} `json:"kvlistValue"`
}

// flexUint64 accepts a JSON number or a decimal string.
type flexUint64 uint64

func (f *flexUint64) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64) // intValue may be negative
	if err != nil {
		u, uerr := strconv.ParseUint(s, 10, 64)
		if uerr != nil {
			return fmt.Errorf("invalid integer %q", s)
		}
		*f = flexUint64(u)
		return nil
	}
	*f = flexUint64(n)
	return nil
}

// flexFloat accepts a JSON number, or a string: proto3 JSON writes NaN and
// the infinities as "NaN", "Infinity" and "-Infinity".
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	switch s {
	case "Infinity":
		s = "+Inf"
	case "-Infinity":
		s = "-Inf"
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("invalid double %q", s)
	}
	*f = flexFloat(v)
	return nil
}

// flexStatus accepts the enum as an integer or as its name.
type flexStatus domain.StatusCode

func (f *flexStatus) UnmarshalJSON(b []byte) error {
	switch strings.Trim(string(b), `"`) {
	case "1", "STATUS_CODE_OK":
		*f = flexStatus(domain.StatusOK)
	case "2", "STATUS_CODE_ERROR":
		*f = flexStatus(domain.StatusError)
	default:
		*f = flexStatus(domain.StatusUnset)
	}
	return nil
}

// decodeJSON decodes an OTLP/HTTP JSON export request.
func decodeJSON(body []byte) ([]domain.Span, error) {
	var req jsonRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("decode json: %w", err)
	}
	var out []domain.Span
	for _, rs := range req.ResourceSpans {
		resource := jsonAttrs(rs.Resource.Attributes)
		service := serviceName(resource)
		for _, ss := range rs.ScopeSpans {
			for _, raw := range ss.Spans {
				var s jsonSpan
				if err := json.Unmarshal(raw, &s); err != nil {
					// No ids: sanitize rejects it and counts it in partial_success.
					out = append(out, domain.Span{Name: malformedPrefix + err.Error()})
					continue
				}
				out = append(out, domain.Span{
					TraceID:       strings.ToLower(s.TraceID),
					SpanID:        strings.ToLower(s.SpanID),
					ParentSpanID:  strings.ToLower(s.ParentSpanID),
					Name:          s.Name,
					Service:       service,
					Start:         unixNano(uint64(s.StartTimeUnixNano)),
					End:           unixNano(uint64(s.EndTimeUnixNano)),
					Status:        domain.StatusCode(s.Status.Code),
					StatusMessage: s.Status.Message,
					Attributes:    withResource(jsonAttrs(s.Attributes), resource),
					Links:         jsonLinks(s),
				})
			}
		}
	}
	return out, nil
}

func jsonLinks(s jsonSpan) []domain.Link {
	var out []domain.Link
	for _, l := range s.Links {
		out = append(out, domain.Link{TraceID: strings.ToLower(l.TraceID), SpanID: strings.ToLower(l.SpanID)})
	}
	return out
}

func jsonAttrs(kvs []jsonKV) map[string]any {
	if len(kvs) == 0 {
		return nil
	}
	m := make(map[string]any, len(kvs))
	for _, kv := range kvs {
		m[kv.Key] = jsonVal(kv.Value)
	}
	return m
}

func jsonVal(v jsonValue) any {
	switch {
	case v.StringValue != nil:
		return *v.StringValue
	case v.BoolValue != nil:
		return *v.BoolValue
	case v.IntValue != nil:
		return int64(*v.IntValue)
	case v.DoubleValue != nil:
		return float64(*v.DoubleValue)
	case v.ArrayValue != nil:
		out := make([]any, len(v.ArrayValue.Values))
		for i, e := range v.ArrayValue.Values {
			out[i] = jsonVal(e)
		}
		return out
	case v.KvlistValue != nil:
		return jsonAttrs(v.KvlistValue.Values)
	}
	return nil
}

// resourcePrefixes are the resource attributes copied onto each span (unless
// the span sets its own): the ones the UI reads to place and label a span.
// An exporter that cannot set span attributes, such as Claude Code, can still
// name its task (work.task.span_id), agent and worker this way.
var resourcePrefixes = []string{"work.", "task.", "gen_ai.agent.", "worker.", "agentfall."}

func withResource(attrs, resource map[string]any) map[string]any {
	for k, v := range resource {
		for _, p := range resourcePrefixes {
			if strings.HasPrefix(k, p) {
				if _, ok := attrs[k]; !ok {
					if attrs == nil {
						attrs = map[string]any{}
					}
					attrs[k] = v
				}
				break
			}
		}
	}
	return attrs
}

func serviceName(resource map[string]any) string {
	s, _ := resource["service.name"].(string)
	return s
}

// unixNano converts an OTLP timestamp. 0 means "not set", which for an end
// time means the span is still running.
func unixNano(n uint64) time.Time {
	if n == 0 || n > math.MaxInt64 {
		return time.Time{}
	}
	return time.Unix(0, int64(n)).UTC()
}

// fixUTF8 rewrites a protobuf message so every string field (at any depth)
// is valid UTF-8, replacing bad bytes with U+FFFD. Everything else is copied
// unchanged. md describes the message in b.
func fixUTF8(b []byte, md protoreflect.MessageDescriptor, depth int) ([]byte, error) {
	if depth > 64 {
		return nil, errors.New("message nested too deeply")
	}
	out := make([]byte, 0, len(b))
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		b = b[n:]
		fd := md.Fields().ByNumber(num)
		if typ == protowire.BytesType && fd != nil &&
			(fd.Kind() == protoreflect.StringKind || fd.Kind() == protoreflect.MessageKind) {
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return nil, protowire.ParseError(n)
			}
			b = b[n:]
			if fd.Kind() == protoreflect.StringKind {
				if !utf8.Valid(v) {
					v = []byte(strings.ToValidUTF8(string(v), "\uFFFD"))
				}
			} else {
				var err error
				if v, err = fixUTF8(v, fd.Message(), depth+1); err != nil {
					return nil, err
				}
			}
			out = protowire.AppendTag(out, num, typ)
			out = protowire.AppendBytes(out, v)
			continue
		}
		n = protowire.ConsumeFieldValue(num, typ, b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		out = protowire.AppendTag(out, num, typ)
		out = append(out, b[:n]...)
		b = b[n:]
	}
	return out, nil
}
