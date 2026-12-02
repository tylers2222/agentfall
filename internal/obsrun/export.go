package obsrun

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tylers2222/agentfall/internal/spool"
)

type attr struct {
	Key   string    `json:"key"`
	Value attrValue `json:"value"`
}

type attrValue struct {
	String *string `json:"stringValue,omitempty"`
	Int    *string `json:"intValue,omitempty"` // OTLP/JSON encodes int64 as a decimal string
}

func strAttr(k, v string) attr { return attr{Key: k, Value: attrValue{String: &v}} }

func intAttr(k string, v int64) attr {
	s := strconv.FormatInt(v, 10)
	return attr{Key: k, Value: attrValue{Int: &s}}
}

// setAttr sets k to the string v, replacing an earlier value of k.
func setAttr(as []attr, k, v string) []attr {
	for i := range as {
		if as[i].Key == k {
			as[i] = strAttr(k, v)
			return as
		}
	}
	return append(as, strAttr(k, v))
}

func hasAttr(as []attr, k string) bool {
	for _, a := range as {
		if a.Key == k {
			return true
		}
	}
	return false
}

type span struct {
	TraceID, SpanID, ParentSpanID, Name string
	Start, End                          time.Time // End zero: still running
	Attrs                               []attr
	Links                               [][2]string // trace id, span id
	StatusCode                          int         // 0 unset, 1 ok, 2 error
	StatusMsg                           string
}

// clone copies the span so another goroutine can send it while this one
// keeps changing the original.
func (s span) clone() span {
	s.Attrs = slices.Clone(s.Attrs)
	s.Links = slices.Clone(s.Links)
	return s
}

type exporter struct {
	endpoint string
	service  string
	resource []attr
	debug    bool
	stderr   io.Writer
}

// errPermanent marks a rejection that retrying will not fix (a 4xx other
// than 408 and 429).
var errPermanent = errors.New("rejected by collector")

// send makes one attempt to deliver a span. Errors are returned and, with
// --debug, printed; they never fail the command.
func (e exporter) send(s span, timeout time.Duration) error {
	body, err := e.body(s)
	if err == nil {
		err = e.post(body, timeout)
	}
	e.debugf(err)
	return err
}

// errStopped means a signal arrived while retrying.
var errStopped = errors.New("stopped by a signal")

// sendUntil retries body with backoff until it is delivered, rejected for
// good, the deadline passes, or stop is closed.
func (e exporter) sendUntil(body []byte, deadline time.Time, stop <-chan struct{}) error {
	wait := 250 * time.Millisecond
	for {
		left := time.Until(deadline)
		err := e.postStop(body, min(2*time.Second, max(left, 100*time.Millisecond)), stop)
		e.debugf(err)
		if err == nil || errors.Is(err, errPermanent) || errors.Is(err, errStopped) {
			return err
		}
		if time.Until(deadline) < wait {
			return err
		}
		select {
		case <-stop:
			return errStopped
		case <-time.After(wait):
		}
		wait = min(wait*2, 5*time.Second)
	}
}

// flushSpool delivers spooled exports, oldest first, and stops at the first
// failure: the collector is probably still down. Files spooled at or after
// notAfter belong to this run, which delivers them itself.
func (e exporter) flushSpool(dir string, notAfter time.Time, stop <-chan struct{}) {
	cutoff := fmt.Sprintf("%020d", notAfter.UnixNano())
	for _, name := range spool.Files(dir) {
		if filepath.Base(name) >= cutoff {
			return
		}
		endpoint, body, err := spool.Read(name)
		if err != nil || (endpoint != "" && endpoint != e.endpoint) {
			continue // another collector's export: leave it for a run aimed there
		}
		switch err := e.postStop(body, 2*time.Second, stop); {
		case err == nil:
			_ = os.Remove(name)
		case errors.Is(err, errPermanent):
			spool.MarkBad(name)
		default:
			return
		}
	}
}

func (e exporter) debugf(err error) {
	if err != nil && e.debug {
		fmt.Fprintf(e.stderr, "agentfall run: export to %s: %v\n", e.endpoint, err)
	}
}

func (e exporter) post(body []byte, timeout time.Duration) error {
	return e.postStop(body, timeout, nil)
}

// postStop is one POST that gives up when stop is closed.
func (e exporter) postStop(body []byte, timeout time.Duration, stop <-chan struct{}) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if stop != nil {
		go func() {
			select {
			case <-stop:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", errPermanent, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		select {
		case <-stop:
			return errStopped
		default:
		}
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode/100 == 2:
		return nil
	case resp.StatusCode/100 == 4 && resp.StatusCode != 408 && resp.StatusCode != 429:
		return fmt.Errorf("%w: %s", errPermanent, resp.Status)
	}
	return fmt.Errorf("collector answered %s", resp.Status)
}

func (e exporter) body(s span) ([]byte, error) {
	return json.Marshal(e.request(s.limited()))
}

// Client-side limits, matching what agentfall serve keeps, so an export never
// grows past what the collector accepts.
const (
	maxAttrs      = 128
	maxKeyBytes   = 256
	maxValueBytes = 8 << 10
	maxNameBytes  = 1 << 10
	maxMsgBytes   = 2 << 10
)

// keptPrefixes are kept first when there are more than maxAttrs attributes.
var keptPrefixes = []string{"work.", "agentfall.", "obs.", "gen_ai.", "vcs.", "service.", "process."}

// limited returns a copy of s with long strings truncated and at most
// maxAttrs attributes: the ones the UI reads first, then the rest in order.
func (s span) limited() span {
	s = s.clone()
	s.Name = truncate(s.Name, maxNameBytes)
	s.StatusMsg = truncate(s.StatusMsg, maxMsgBytes)
	important := func(k string) bool {
		for _, p := range keptPrefixes {
			if strings.HasPrefix(k, p) {
				return true
			}
		}
		return false
	}
	var first, rest []attr
	for _, a := range s.Attrs {
		a.Key = truncate(a.Key, maxKeyBytes)
		if a.Value.String != nil {
			v := truncate(*a.Value.String, maxValueBytes)
			a.Value.String = &v
		}
		if important(a.Key) {
			first = append(first, a)
		} else {
			rest = append(rest, a)
		}
	}
	s.Attrs = append(first, rest...)[:min(len(first)+len(rest), maxAttrs)]
	return s
}

// truncate cuts s to at most n bytes on a UTF-8 boundary, ending in "…".
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func (e exporter) request(s span) map[string]any {
	js := map[string]any{
		"traceId":           s.TraceID,
		"spanId":            s.SpanID,
		"name":              s.Name,
		"kind":              1, // SPAN_KIND_INTERNAL
		"startTimeUnixNano": strconv.FormatInt(s.Start.UnixNano(), 10),
		"attributes":        s.Attrs,
	}
	if s.ParentSpanID != "" {
		js["parentSpanId"] = s.ParentSpanID
	}
	if !s.End.IsZero() {
		js["endTimeUnixNano"] = strconv.FormatInt(s.End.UnixNano(), 10)
	}
	if len(s.Links) > 0 {
		links := make([]map[string]string, len(s.Links))
		for i, l := range s.Links {
			links[i] = map[string]string{"traceId": l[0], "spanId": l[1]}
		}
		js["links"] = links
	}
	if s.StatusCode != 0 {
		st := map[string]any{"code": s.StatusCode}
		if s.StatusMsg != "" {
			st["message"] = s.StatusMsg
		}
		js["status"] = st
	}
	// OTEL_SERVICE_NAME, then service.name in OTEL_RESOURCE_ATTRIBUTES, then "agentfall".
	res := slices.Clone(e.resource)
	if e.service != "" {
		res = setAttr(res, "service.name", e.service)
	} else if !hasAttr(res, "service.name") {
		res = setAttr(res, "service.name", "agentfall")
	}
	return map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   map[string]any{"attributes": res},
		"scopeSpans": []any{map[string]any{"scope": map[string]any{"name": "agentfall"}, "spans": []any{js}}},
	}}}
}

func validID(s string, n int) bool {
	if len(s) != n || strings.Trim(s, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func randomID(nBytes int) string {
	for {
		b := make([]byte, nBytes)
		_, _ = rand.Read(b)
		if id := hex.EncodeToString(b); validID(id, nBytes*2) {
			return id
		}
	}
}
