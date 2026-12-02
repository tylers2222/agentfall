package ingest

import (
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tylers2222/agentfall/internal/domain"
)

// Limits applied to every span before it is queued. Anything over a limit is
// truncated, not rejected.
const (
	maxNameBytes    = 1024
	maxMessageBytes = 2048
	maxKeyBytes     = 256
	maxValueBytes   = 8 << 10 // per string attribute value
	maxAttrs        = 128
	maxListItems    = 128
	maxDepth        = 4
	maxLinks        = 32
)

var (
	minTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	maxTime = time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC)
)

// sanitize repairs what it can and drops spans it cannot store. It returns
// the kept spans, how many were dropped, and the first reason for a drop.
//
// Dropped: a bad trace or span id, or a start time that is missing or out of
// range. Repaired: a bad parent id (the span becomes a root), an end before
// its start (clamped), bad links (removed), oversized strings (truncated),
// NaN and Inf numbers (stored as strings).
func sanitize(spans []domain.Span) (kept []domain.Span, rejected int, reason string) {
	kept = spans[:0]
	for _, s := range spans {
		if why := reject(s); why != "" {
			rejected++
			if reason == "" {
				reason = why
			}
			continue
		}
		kept = append(kept, repair(s))
	}
	return kept, rejected, reason
}

// malformedPrefix names a placeholder span for one that didn't decode.
const malformedPrefix = "malformed span: "

func reject(s domain.Span) string {
	switch {
	case s.TraceID == "" && strings.HasPrefix(s.Name, malformedPrefix):
		return trunc(s.Name, 256)
	case !validID(s.TraceID, 32):
		return fmt.Sprintf("span %q: traceId must be 32 hex chars, not all zero", trunc(s.Name, 64))
	case !validID(s.SpanID, 16):
		return fmt.Sprintf("span %q: spanId must be 16 hex chars, not all zero", trunc(s.Name, 64))
	case s.Start.IsZero():
		return fmt.Sprintf("span %q: startTimeUnixNano is required", trunc(s.Name, 64))
	case s.Start.Before(minTime) || s.Start.After(maxTime):
		return fmt.Sprintf("span %q: startTimeUnixNano out of range", trunc(s.Name, 64))
	}
	return ""
}

func repair(s domain.Span) domain.Span {
	if s.ParentSpanID != "" && (!validID(s.ParentSpanID, 16) || s.ParentSpanID == s.SpanID) {
		s.ParentSpanID = ""
	}
	if !s.End.IsZero() && (s.End.Before(s.Start) || s.End.After(maxTime)) {
		s.End = s.Start
	}
	s.Name = trunc(s.Name, maxNameBytes)
	s.Service = trunc(s.Service, maxNameBytes)
	s.StatusMessage = trunc(s.StatusMessage, maxMessageBytes)
	if s.Status < domain.StatusUnset || s.Status > domain.StatusError {
		s.Status = domain.StatusUnset
	}
	s.Attributes = cleanMap(s.Attributes, 0)

	links := s.Links[:0]
	for _, l := range s.Links {
		if len(links) < maxLinks && validID(l.TraceID, 32) && validID(l.SpanID, 16) {
			links = append(links, l)
		}
	}
	s.Links = links
	return s
}

func cleanMap(m map[string]any, depth int) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, min(len(m), maxAttrs))
	for _, k := range keepOrder(m) {
		if len(out) == maxAttrs {
			break
		}
		if tk := trunc(k, maxKeyBytes); tk != "" {
			if _, dup := out[tk]; !dup {
				out[tk] = cleanValue(m[k], depth)
			}
		}
	}
	return out
}

// keptPrefixes are the attributes the UI reads; over the cap they are kept
// before any others.
var keptPrefixes = []string{"work.", "agentfall.", "obs.", "gen_ai.", "vcs.", "service."}

// keepOrder sorts keys so the cap is deterministic: the attributes the UI
// reads first, then the rest, each alphabetically.
func keepOrder(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	rank := func(k string) int {
		for _, p := range keptPrefixes {
			if strings.HasPrefix(k, p) {
				return 0
			}
		}
		return 1
	}
	sort.Slice(keys, func(i, j int) bool {
		if ri, rj := rank(keys[i]), rank(keys[j]); ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	return keys
}

func cleanValue(v any, depth int) any {
	switch x := v.(type) {
	case string:
		return trunc(x, maxValueBytes)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Sprint(x) // JSON cannot hold NaN or Inf
		}
		return x
	case []byte:
		return trunc(hex.EncodeToString(x), maxValueBytes)
	case []any:
		if depth >= maxDepth {
			return nil
		}
		n := min(len(x), maxListItems)
		out := make([]any, n)
		for i := range n {
			out[i] = cleanValue(x[i], depth+1)
		}
		return out
	case map[string]any:
		if depth >= maxDepth {
			return nil
		}
		return cleanMap(x, depth+1)
	}
	return v // bool, int64, nil
}

// trunc cuts s to at most n bytes without splitting a UTF-8 character, and
// replaces invalid UTF-8 so the JSON store always round-trips.
func trunc(s string, n int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	if len(s) <= n {
		return s
	}
	cut := n - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func validID(s string, n int) bool {
	if len(s) != n || strings.Trim(s, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
