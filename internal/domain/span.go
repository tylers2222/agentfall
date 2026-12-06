package domain

import "time"

type StatusCode int

const (
	StatusUnset StatusCode = iota
	StatusOK
	StatusError
)

type Span struct {
	TraceID       string
	SpanID        string
	ParentSpanID  string
	Name          string
	Service       string
	Start         time.Time
	End           time.Time
	Status        StatusCode
	StatusMessage string
	Attributes    map[string]any
	Links         []Link
	Received      time.Time
}

func (s Span) Running() bool { return s.End.IsZero() }

type Link struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
}

type SpanWriter interface {
	Append(spans []Span) error
}

const (
	AttrHeartbeat    = "agentfall.heartbeat.interval"
	AttrHeartbeatOld = "obs.heartbeat.interval"
)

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

type TraceSummary struct {
	TraceID    string    `json:"traceId"`
	Title      string    `json:"title"`
	Features   []string  `json:"features,omitempty"`
	Service    string    `json:"service,omitempty"`
	Start      time.Time `json:"start"`
	DurationMs float64   `json:"durationMs"`
	IdleMs     float64   `json:"idleMs,omitempty"`
	SpanCount  int       `json:"spanCount"`
	Running    int       `json:"running"`
	Errors     int       `json:"errors"`
	Updated    time.Time `json:"updated"`
	Actors     []string  `json:"actors,omitempty"`
}

type SpanReader interface {
	ListTraces(q TraceQuery, now time.Time, staleAfter time.Duration) ([]TraceSummary, error)
	Trace(traceID string) ([]Span, error)
}

type TraceQuery struct {
	Limit  int
	Before *TraceCursor
}

type TraceCursor struct {
	Updated time.Time
	TraceID string
}

const MaxTraceSpans = 20000
