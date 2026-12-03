package domain

import "time"

// StatusCode mirrors the OpenTelemetry span status code.
type StatusCode int

const (
	StatusUnset StatusCode = iota
	StatusOK
	StatusError
)

// Span is one unit of work in a trace. It keeps the OpenTelemetry data model
// (ids, timing, status, attributes) so nothing is lost on ingest; presentation
// concerns such as "is this a tool call" are derived from attributes later.
type Span struct {
	TraceID       string // lowercase hex, 32 chars
	SpanID        string // lowercase hex, 16 chars
	ParentSpanID  string // empty for a root span
	Name          string
	Service       string // resource attribute service.name
	Start         time.Time
	End           time.Time // zero while the span is still running
	Status        StatusCode
	StatusMessage string
	Attributes    map[string]any
	Links         []Link
	Received      time.Time // when the store last wrote this span; set by the store
}

// Running reports whether the span has been started but not yet ended.
func (s Span) Running() bool { return s.End.IsZero() }

// Link points at a related span that is not this span's parent.
type Link struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
}

// SpanWriter persists spans. A span with the same trace and span id as a
// stored one replaces it, except that a running copy never replaces an ended
// one. The ingest pipeline is its only caller, from a single goroutine.
type SpanWriter interface {
	Append(spans []Span) error
}

// AttrHeartbeat is the heartbeat interval, in seconds, of a producer that
// re-sends its running spans (agentfall run does). Such a span goes stale
// after three missed heartbeats instead of after the server's -stale-after.
// AttrHeartbeatOld is the name earlier versions sent; it is still read.
const (
	AttrHeartbeat    = "agentfall.heartbeat.interval"
	AttrHeartbeatOld = "obs.heartbeat.interval"
)

// StaleAfter is how long a running span may go without a write before it is
// shown as stale.
func StaleAfter(s Span, fallback time.Duration) time.Duration {
	var secs float64
	hb, ok := s.Attributes[AttrHeartbeat]
	if !ok {
		hb = s.Attributes[AttrHeartbeatOld]
	}
	switch x := hb.(type) {
	case int64:
		secs = float64(x)
	case float64:
		secs = x
	}
	if secs > 0 && secs < 7*24*3600 {
		return time.Duration(3 * secs * float64(time.Second))
	}
	return fallback
}

// TraceSummary is one row of the trace list.
type TraceSummary struct {
	TraceID    string    `json:"traceId"`
	Title      string    `json:"title"`
	Features   []string  `json:"features,omitempty"`
	Service    string    `json:"service,omitempty"`
	Start      time.Time `json:"start"`
	DurationMs float64   `json:"durationMs"`
	IdleMs     float64   `json:"idleMs,omitempty"` // part of DurationMs when no task ran; see IdleBreaks
	SpanCount  int       `json:"spanCount"`        // stored spans; synthesized feature rows not counted
	Running    int       `json:"running"`
	Errors     int       `json:"errors"` // failed or stale spans
	Updated    time.Time `json:"updated"`
	// Actors who worked on the trace (see the UI's actor rule), by first start.
	Actors []string `json:"actors,omitempty"`
}

// SpanReader serves stored traces. It may be called concurrently.
type SpanReader interface {
	// ListTraces summarises the most recently written traces, newest first.
	// now and staleAfter decide which running spans count as stale.
	ListTraces(q TraceQuery, now time.Time, staleAfter time.Duration) ([]TraceSummary, error)
	// Trace returns a trace's spans, earliest first, up to MaxTraceSpans.
	Trace(traceID string) ([]Span, error)
}

// TraceQuery selects one page of the trace list. Traces are ordered by
// their last write, newest first, then by trace id.
type TraceQuery struct {
	Limit int
	// Before, if set, starts the page after this trace: the last one of the
	// previous page.
	Before *TraceCursor
}

// TraceCursor is a position in the trace list.
type TraceCursor struct {
	Updated time.Time
	TraceID string
}

// MaxTraceSpans bounds how many spans of one trace are read back.
const MaxTraceSpans = 20000
