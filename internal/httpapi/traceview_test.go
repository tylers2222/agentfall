package httpapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
	"github.com/tylers2222/agentfall/internal/ingest"
	"github.com/tylers2222/agentfall/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// ingestFile posts an OTLP/JSON file (one request, or one per line for
// .jsonl) through the real ingest handler and pipeline into fresh SQLite.
func ingestFile(t *testing.T, path string) *store.SQLite {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	p := ingest.New(db, ingest.Options{OnWriteError: func(err error, _ int) { t.Error(err) }})
	h := ingest.Handler(p, quiet)
	post := func(body []byte) {
		req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("ingest: %d %s", rr.Code, rr.Body)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(path) == ".jsonl" {
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			if len(bytes.TrimSpace(sc.Bytes())) > 0 {
				post(sc.Bytes())
			}
		}
	} else {
		post(data)
	}
	p.Close()
	return db
}

func spansOf(t *testing.T, db *store.SQLite, traceID string) []domain.Span {
	t.Helper()
	spans, err := db.Trace(traceID)
	if err != nil || len(spans) == 0 {
		t.Fatalf("trace %s: %d spans, %v", traceID, len(spans), err)
	}
	return spans
}

func view(t *testing.T, db *store.SQLite, traceID string, now time.Time) traceView {
	t.Helper()
	prs, _ := db.PRs()
	return buildTraceView(traceID, spansOf(t, db, traceID), viewOptions{now: now, staleAfter: 2 * time.Hour, prs: newPRIndex(prs)})
}

func byLabel(v traceView) map[string]traceSpanView {
	m := map[string]traceSpanView{}
	for _, s := range v.Spans {
		m[s.Label] = s
	}
	return m
}

// A generic OTel GenAI trace: no work.feature, so no synthesized rows.
func TestGenAITrace(t *testing.T) {
	db := ingestFile(t, "../../testdata/agent-run.otlp.json")
	v := view(t, db, "4bf92f3577b34da6a3ce929d0e0e4736", time.Now())

	if v.Duration != 10400 || v.Model != "claude-opus-5" || v.RunID != "run_4bf92f35" || len(v.Spans) != 13 || v.Title != "coding-agent" {
		t.Fatalf("header: duration=%v model=%q run=%q spans=%d title=%q", v.Duration, v.Model, v.RunID, len(v.Spans), v.Title)
	}
	byDetail := map[string]traceSpanView{}
	for _, s := range v.Spans {
		byDetail[s.Detail] = s
	}
	cases := []struct {
		detail, label, kind, status string
		tokens, attempt             int64
		start, end                  float64
	}{
		{"4 steps", "chat claude-opus-5", "model", "ok", 1240, 0, 0, 740},
		{"12 matches", "search_docs", "tool", "ok", 0, 0, 780, 1960},
		{"session.ts", "read_file", "io", "cached", 0, 0, 1120, 1480},
		{"2 issues", "reviewer", "agent", "ok", 0, 0, 2000, 5400},
		{"2 failing", "run_tests", "tool", "error", 0, 0, 5460, 7180},
		{"42 passed", "run_tests", "tool", "ok", 0, 2, 8640, 9900},
	}
	for _, c := range cases {
		s := byDetail[c.detail]
		if s.Label != c.label || s.Kind != c.kind || s.Status != c.status || s.Tokens != c.tokens ||
			s.Attempt != c.attempt || s.Start != c.start || s.End != c.end {
			t.Errorf("%s: got %+v", c.detail, s)
		}
	}
	if byDetail["9 hits"].ParentID != byDetail["2 issues"].ID {
		t.Error("grep should be nested under the reviewer agent")
	}
}

func TestWorkFeatureGrouping(t *testing.T) {
	const traceID = "5f2b8c0d9e1a4b7c8d6e5f4a3b2c1d0e"
	db := ingestFile(t, "../../testdata/work-feature.otlp.jsonl")
	_ = db.UpsertPRs("o/app", []domain.PullRequest{
		{Repo: "o/app", Number: 14, HeadRef: "home-int", BaseRef: "home-2", BasePR: 13, URL: "https://github.com/o/app/pull/14"},
		{Repo: "o/app", Number: 13, HeadRef: "home-2", BaseRef: "home", BasePR: 12, URL: "https://github.com/o/app/pull/13"},
		{Repo: "o/app", Number: 12, HeadRef: "home", BaseRef: "master", URL: "https://github.com/o/app/pull/12"},
	})
	v := view(t, db, traceID, time.Now())
	m := byLabel(v)

	// 7 stored spans (plan's two posts upserted) + 2 synthesized feature rows,
	// less the run_tests tool call, which is a step of slice 1 (its failure
	// is the step's, not the run's).
	if len(v.Spans) != 8 || v.Title != "Features home, invites" || v.Running != 1 || v.Errors != 0 {
		t.Fatalf("header: spans=%d title=%q running=%d errors=%d", len(v.Spans), v.Title, v.Running, v.Errors)
	}
	home, invites := m["Feature home"], m["Feature invites"]
	plan, s1, s2 := m["plan the home feature"], m["slice 1"], m["slice 2"]
	integ := m["integrate"]

	if home.ID != "work.feature:home" || home.ParentID != "" || home.Start != 0 || home.End != v.Duration || !home.Running {
		t.Errorf("home row: %+v", home)
	}
	if home.Detail != "4 spans · 1 running" || home.Status != "running" {
		t.Errorf("home detail: %q %q", home.Detail, home.Status)
	}
	// Orphans (parent never arrived) and tops go under the feature row; members
	// nested under members, and non-members, keep their real parents.
	if plan.ParentID != home.ID || s2.ParentID != home.ID {
		t.Errorf("tops: plan→%q slice2→%q", plan.ParentID, s2.ParentID)
	}
	if s1.ParentID != plan.ID || integ.ParentID != s2.ID {
		t.Errorf("nesting: s1→%q integrate→%q", s1.ParentID, integ.ParentID)
	}
	// PR links: "owner/name#N", an int work.pr, and a branch.
	if s1.PR == nil || s1.PR.Number != 12 || s1.PR.URL != "https://github.com/o/app/pull/12" || s1.Detail != "PR #12" {
		t.Errorf("slice 1 PR: %+v %q", s1.PR, s1.Detail)
	}
	if s2.PR == nil || s2.PR.Number != 13 || s2.Detail != "PR #13 on #12" {
		t.Errorf("slice 2 PR: %+v %q", s2.PR, s2.Detail)
	}
	if integ.PR == nil || integ.PR.Number != 14 || integ.Detail != "PR #14 on #13 · running" || !integ.Running || integ.Status != "running" {
		t.Errorf("integrate: %+v %q", integ.PR, integ.Detail)
	}
	if plan.Kind != "model" || s1.Kind != "tool" || plan.End != 60000 || plan.Status != "ok" {
		t.Errorf("plan %+v / slice %+v", plan, s1)
	}
	// Unknown work.kind still renders; a bare span renders at the top level.
	if w := m["weird-kind · invite flow"]; w.Kind != "agent" || w.ParentID != invites.ID || invites.Detail != "1 span" {
		t.Errorf("weird kind: %+v, invites %+v", w, invites)
	}
	if b := m["bare span"]; b.ParentID != "" || b.Kind != "io" || b.Status != "ok" {
		t.Errorf("bare: %+v", b)
	}
	if len(s1.Steps) != 1 || s1.Steps[0].Name != "run_tests" || s1.Steps[0].Status != "error" || s1.Steps[0].Kind != "tool" {
		t.Errorf("slice 1 steps: %+v", s1.Steps)
	}

	// Later, with no end post, integrate is stale and the feature row is not running.
	later := byLabel(view(t, db, traceID, time.Now().Add(3*time.Hour)))
	if i := later["integrate"]; i.Running || i.Status != "error" || i.Detail != "PR #14 on #13 · stale: no update for 2h0m0s" {
		t.Errorf("stale: %+v", i)
	}
	if h := later["Feature home"]; h.Running || h.Status != "error" || h.Detail != "4 spans · 1 failed" {
		t.Errorf("home later: %+v", h)
	}
}

// Spans with attributes this binary has never heard of (here: another system's own
// task.* attributes and hashed ids) all render, nested only by parentSpanId.
func TestForeignAttributesRenderUngrouped(t *testing.T) {
	db := ingestFile(t, "../../testdata/foreign-attrs.otlp.jsonl")
	v := view(t, db, "23b854996c82528b14e6ad9b5c0d2d5b", time.Now())
	if len(v.Spans) != 4 || len(v.Features) != 0 || v.Title != "Plan the home feature" { // "ops · " is the actor, shown as a dot
		t.Fatalf("spans=%d features=%v title=%q", len(v.Spans), v.Features, v.Title)
	}
	ids := map[string]bool{}
	for _, s := range v.Spans {
		ids[s.ID] = true
	}
	tops := 0
	for _, s := range v.Spans {
		if s.ParentID == "" {
			tops++
		} else if !ids[s.ParentID] {
			t.Errorf("%s points at a missing parent %q", s.Label, s.ParentID)
		}
	}
	if tops != 1 {
		t.Errorf("want 1 top-level span (the plan, whose parent never arrived), got %d", tops)
	}
}

func span(id, parent string, attrs map[string]any) domain.Span {
	t0 := time.Unix(1_796_000_000, 0)
	return domain.Span{TraceID: "t", SpanID: id, ParentSpanID: parent, Name: id, Start: t0, End: t0.Add(time.Second), Attributes: attrs}
}

func TestExplicitFeatureRowCyclesAndOddAttributes(t *testing.T) {
	spans := []domain.Span{
		span("root", "", map[string]any{AttrFeature: "x", AttrKind: "feature"}),
		span("a", "gone", map[string]any{AttrFeature: "x", AttrKind: "slice"}),
		span("b", "root", map[string]any{AttrFeature: "x"}),
		// A parent cycle, inside a feature.
		span("c1", "c2", map[string]any{AttrFeature: "y"}),
		span("c2", "c1", map[string]any{AttrFeature: "y"}),
		// Odd attribute types: feature as an int, pr unparseable, kind a list.
		span("odd", "", map[string]any{AttrFeature: int64(7), AttrPR: "not a pr", AttrKind: []any{"x"}, AttrVCSBranch: 3.5}),
		span("nil", "", nil),
	}
	v := buildTraceView("t", spans, viewOptions{now: time.Now(), staleAfter: time.Hour, prs: newPRIndex(nil)})
	m := map[string]traceSpanView{}
	for _, s := range v.Spans {
		m[s.ID] = s
	}
	if _, synth := m["work.feature:x"]; synth {
		t.Error("feature x has an explicit row; nothing should be synthesized")
	}
	if m["a"].ParentID != "root" || m["b"].ParentID != "root" || m["root"].ParentID != "" {
		t.Errorf("explicit root: a→%q b→%q root→%q", m["a"].ParentID, m["b"].ParentID, m["root"].ParentID)
	}
	if _, ok := m["work.feature:y"]; !ok {
		t.Error("cyclic feature y should still get a row")
	}
	if _, ok := m["work.feature:7"]; !ok || m["odd"].PR != nil || m["odd"].Label != "odd" {
		t.Errorf("odd attributes: %+v", m["odd"])
	}
	if m["nil"].Label != "nil" || len(v.Spans) != 9 {
		t.Errorf("nil attrs: %+v, spans %d", m["nil"], len(v.Spans))
	}
}

func TestPRRefs(t *testing.T) {
	prs := newPRIndex([]domain.PullRequest{
		{Repo: "o/a", Number: 5, URL: "https://github.com/o/a/pull/5"},
		{Repo: "o/b", Number: 5, URL: "https://github.com/o/b/pull/5"},
	})
	cases := []struct {
		attrs map[string]any
		want  string // "" = no badge, else the badge URL
	}{
		{map[string]any{AttrPR: "o/b#5"}, "https://github.com/o/b/pull/5"},
		{map[string]any{AttrPR: "https://github.com/o/a/pull/5"}, "https://github.com/o/a/pull/5"},
		{map[string]any{AttrVCSChange: "5", AttrVCSRepo: "o/a"}, "https://github.com/o/a/pull/5"},
		{map[string]any{AttrPR: "#5", AttrVCSRepoURL: "https://github.com/o/b.git"}, "https://github.com/o/b/pull/5"},
		{map[string]any{AttrPR: "5"}, "-"},                                 // ambiguous: badge, no link
		{map[string]any{AttrPR: "o/c#9"}, "https://github.com/o/c/pull/9"}, // not polled: built URL
		{map[string]any{AttrPR: "nope"}, ""},
	}
	for _, c := range cases {
		b := prs.find(c.attrs)
		switch {
		case c.want == "" && b != nil:
			t.Errorf("%v: want no badge, got %+v", c.attrs, b)
		case c.want == "-" && (b == nil || b.URL != ""):
			t.Errorf("%v: want a badge without link, got %+v", c.attrs, b)
		case c.want != "" && c.want != "-" && (b == nil || b.URL != c.want):
			t.Errorf("%v: want %s, got %+v", c.attrs, c.want, b)
		}
	}
}

func newServer(t *testing.T, db *store.SQLite, token string) http.Handler {
	t.Helper()
	assets := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}
	return New(domain.NewSystemService("test"), db, db, assets, quiet, Options{Token: token}).Handler()
}

func do(h http.Handler, method, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestListTracesAPI(t *testing.T) {
	db := ingestFile(t, "../../testdata/work-feature.otlp.jsonl")
	h := newServer(t, db, "")
	rr := do(h, http.MethodGet, "/api/traces")
	var list []domain.TraceSummary
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("%d %s %v", rr.Code, rr.Body, err)
	}
	if l := list[0]; l.Title != "Features home, invites" || len(l.Features) != 2 || l.SpanCount != 7 || l.Running != 1 || l.Errors != 1 {
		t.Fatalf("summary: %+v", l)
	}
	if rr := do(h, http.MethodGet, "/api/traces/ffffffffffffffffffffffffffffffff"); rr.Code != http.StatusNotFound {
		t.Fatalf("unknown trace: %d", rr.Code)
	}
}

// The UI port only serves reads: an OTLP post sent to it by mistake must
// not look accepted.
func TestUIPortMethods(t *testing.T) {
	db := ingestFile(t, "../../testdata/agent-run.otlp.json")
	h := newServer(t, db, "")
	cases := []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/v1/traces", http.StatusMethodNotAllowed},
		{http.MethodPut, "/", http.StatusMethodNotAllowed},
		{http.MethodPost, "/api/traces", http.StatusMethodNotAllowed},
		{http.MethodGet, "/api/nope", http.StatusNotFound},
		{http.MethodPost, "/api/nope", http.StatusMethodNotAllowed},
		{http.MethodGet, "/some/client/route", http.StatusOK},
		{http.MethodHead, "/", http.StatusOK},
	}
	for _, c := range cases {
		if rr := do(h, c.method, c.path); rr.Code != c.want {
			t.Errorf("%s %s: got %d, want %d", c.method, c.path, rr.Code, c.want)
		}
	}
}

func TestUIToken(t *testing.T) {
	db := ingestFile(t, "../../testdata/agent-run.otlp.json")
	h := newServer(t, db, "s3cret")
	if rr := do(h, http.MethodGet, "/api/traces"); rr.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rr.Code)
	}
	if rr := do(h, http.MethodGet, "/api/health"); rr.Code != http.StatusOK {
		t.Fatalf("health must stay open: %d", rr.Code)
	}
	if rr := do(h, http.MethodGet, "/?token=wrong"); rr.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", rr.Code)
	}
	rr := do(h, http.MethodGet, "/traces?token=s3cret&x=1")
	cookie := rr.Result().Cookies()
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/traces?x=1" || len(cookie) != 1 || !cookie[0].HttpOnly ||
		cookie[0].SameSite != http.SameSiteLaxMode { // Lax: sent after a click from Slack or Linear
		t.Fatalf("token login: %d %q %v", rr.Code, rr.Header().Get("Location"), cookie)
	}
	if rr := do(h, http.MethodGet, "/api/traces", "Cookie", "agentfall_token=s3cret"); rr.Code != http.StatusOK {
		t.Fatalf("cookie: %d", rr.Code)
	}
	if rr := do(h, http.MethodGet, "/api/traces", "Authorization", "Bearer s3cret"); rr.Code != http.StatusOK {
		t.Fatalf("bearer: %d", rr.Code)
	}
	if rr := do(h, http.MethodGet, "/api/traces", "X-Agentfall-Token", "s3cret"); rr.Code != http.StatusOK {
		t.Fatalf("header: %d", rr.Code)
	}
}

// PR links are always built from a parsed repo and number.
func TestPRLinksAreBuiltNotCopied(t *testing.T) {
	prs := newPRIndex([]domain.PullRequest{{Repo: "o/a", Number: 5, URL: "javascript:alert(1)"}})
	cases := []struct {
		ref, want string
	}{
		{"o/a#5", "https://github.com/o/a/pull/5"}, // polled, even with a hostile stored URL
		{"https://github.com/o/b/pull/7?x=\"><script>", "https://github.com/o/b/pull/7"},
		{"javascript:alert(1)", ""},
		{"https://evil.example/o/b/pull/7", ""},
		{"o/../../x#3", ""},
	}
	for _, c := range cases {
		b := prs.find(map[string]any{AttrPR: c.ref})
		got := ""
		if b != nil {
			got = b.URL
		}
		if got != c.want {
			t.Errorf("%q: got URL %q, want %q", c.ref, got, c.want)
		}
	}
}

func TestHeartbeatStaleness(t *testing.T) {
	t0 := time.Unix(1_796_000_000, 0)
	s := domain.Span{TraceID: "t", SpanID: "a", Name: "beating", Start: t0, Received: t0.Add(time.Minute),
		Attributes: map[string]any{domain.AttrHeartbeat: float64(60)}}
	o := viewOptions{staleAfter: 2 * time.Hour, prs: newPRIndex(nil)}

	o.now = t0.Add(3 * time.Minute) // last beat 2 min ago: alive
	if v := buildTraceView("t", []domain.Span{s}, o); v.Spans[0].Status != "running" || v.Running != 1 {
		t.Errorf("alive: %+v", v.Spans[0])
	}
	o.now = t0.Add(5 * time.Minute) // 4 min since the last beat: 3 missed
	if v := buildTraceView("t", []domain.Span{s}, o); v.Spans[0].Status != "error" || v.Spans[0].Detail != "stale: no update for 3m0s" {
		t.Errorf("stale: %+v", v.Spans[0])
	}
	delete(s.Attributes, domain.AttrHeartbeat) // no heartbeat: the server's -stale-after applies
	if v := buildTraceView("t", []domain.Span{s}, o); v.Spans[0].Status != "running" {
		t.Errorf("no heartbeat: %+v", v.Spans[0])
	}
}

// R3-4: the trace list pages with ?limit and ?before (X-Next-Cursor).
func TestListTracesPaging(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 5 {
		if err := db.Append([]domain.Span{{TraceID: fmt.Sprintf("%032x", i+1), SpanID: "0000000000000001", Name: "s", Start: start, End: start.Add(time.Second)}}); err != nil {
			t.Fatal(err)
		}
	}
	h := newServer(t, db, "")
	seen := map[string]bool{}
	target, pages := "/api/traces?limit=2", 0
	for target != "" {
		rr := do(h, http.MethodGet, target)
		var list []map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &list)
		for _, tr := range list {
			id := tr["traceId"].(string)
			if seen[id] {
				t.Fatalf("%s on two pages", id)
			}
			seen[id] = true
		}
		pages++
		target = ""
		if c := rr.Header().Get("X-Next-Cursor"); c != "" {
			target = "/api/traces?limit=2&before=" + c
		}
	}
	if len(seen) != 5 || pages != 3 {
		t.Fatalf("saw %d traces in %d pages", len(seen), pages)
	}
	for _, bad := range []string{"?limit=0", "?limit=x", "?before=nope", "?before=-1-abc"} {
		if rr := do(h, http.MethodGet, "/api/traces"+bad); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rr.Code)
		}
	}
}

// The details panel gets the raw attributes, the status message, the absolute
// start, and links marked known when the linked trace is stored.
func TestSpanDetailsForPanel(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	other := strings.Repeat("e", 32)
	main := strings.Repeat("d", 32)
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Append([]domain.Span{{TraceID: other, SpanID: "0000000000000009", Name: "o", Start: start, End: start}}))
	must(db.Append([]domain.Span{{TraceID: main, SpanID: "0000000000000001", Name: "slice", Start: start, End: start.Add(time.Second),
		Status: domain.StatusError, StatusMessage: "<b>boom</b>",
		Attributes: map[string]any{"task.id": "T-42", "work.kind": "slice"},
		Links:      []domain.Link{{TraceID: other, SpanID: "0000000000000009"}, {TraceID: strings.Repeat("f", 32), SpanID: "0000000000000008"}}}}))
	rr := do(newServer(t, db, ""), http.MethodGet, "/api/traces/"+main)
	var v struct {
		Spans []struct {
			StatusMessage string         `json:"statusMessage"`
			StartTime     time.Time      `json:"startTime"`
			Attributes    map[string]any `json:"attributes"`
			Links         []struct {
				TraceID string `json:"traceId"`
				Known   bool   `json:"known"`
			} `json:"links"`
		} `json:"spans"`
	}
	must(json.Unmarshal(rr.Body.Bytes(), &v))
	s := v.Spans[0]
	if s.StatusMessage != "<b>boom</b>" || !s.StartTime.Equal(start) || s.Attributes["task.id"] != "T-42" {
		t.Fatalf("span %+v", s)
	}
	if len(s.Links) != 2 || !s.Links[0].Known || s.Links[1].Known {
		t.Fatalf("links %+v", s.Links)
	}
}

func TestActorAndTitle(t *testing.T) {
	for _, c := range []struct {
		name, service string
		attrs         map[string]any
		actor, title  string
	}{
		{"design · TEST obs3 b", "obs", map[string]any{"task.role": "design", "work.kind": "slice"}, "design", "TEST obs3 b"},
		{"slice · design · x", "obs", map[string]any{"task.role": "design", "work.kind": "slice"}, "design", "x"},
		{"Build the home page", "obs", map[string]any{"gen_ai.agent.name": "Eng", "task.role": "design"}, "Eng", "Build the home page"},
		{"invoke_agent Planner", "svc", map[string]any{"gen_ai.operation.name": "invoke_agent", "gen_ai.agent.name": "Planner"}, "Planner", "Planner"},
		{"execute_tool", "svc", map[string]any{"gen_ai.operation.name": "execute_tool", "gen_ai.tool.name": "grep"}, "svc", "grep"},
		{"qa · 1 · 2", "svc", map[string]any{"work.kind": "qa"}, "svc", "1 · 2"},
		{"design · ", "obs", map[string]any{"task.role": "design"}, "design", "design ·"},
	} {
		s := domain.Span{SpanID: "0000000000000001", Name: c.name, Service: c.service, Attributes: c.attrs}
		a := spanActor(s)
		if got := spanTitle(s, a); a != c.actor || got != c.title {
			t.Errorf("%q: actor %q title %q, want %q %q", c.name, a, got, c.actor, c.title)
		}
	}
}

// Claude Code's spans under a task fold into the task's steps; a sub-task
// stays a row. Containers and tool parts are folded away.
func TestStepsFoldIntoTask(t *testing.T) {
	at := func(ms int) time.Time { return time.Unix(1_796_000_000, 0).Add(time.Duration(ms) * time.Millisecond) }
	sp := func(id, parent, name, svc string, from, to int, a map[string]any) domain.Span {
		return domain.Span{TraceID: "t", SpanID: id, ParentSpanID: parent, Name: name, Service: svc, Start: at(from), End: at(to), Attributes: a}
	}
	spans := []domain.Span{
		sp("task", "", "eng · Shared context and house rules", "obs", 0, 1000, map[string]any{
			"work.feature": "login", "task.role": "eng", "task.title": "Add login form", "worker.id": "eng-2"}),
		sp("sub", "task", "eng · review", "obs", 100, 200, map[string]any{"task.role": "eng", "worker.id": "eng-lead"}),
		sp("turn", "task", "claude_code.interaction", "claude-code", 10, 900, map[string]any{"span.type": "interaction", "gen_ai.operation.name": "invoke_agent"}),
		sp("llm", "turn", "claude_code.llm_request", "claude-code", 20, 300, map[string]any{"span.type": "llm_request", "model": "claude-haiku-5-5", "input_tokens": int64(2), "output_tokens": int64(86)}),
		sp("bash", "turn", "claude_code.tool", "claude-code", 310, 400, map[string]any{"span.type": "tool", "tool_name": "Bash", "full_command": "gh pr\n  checks 42", "gen_ai.operation.name": "execute_tool"}),
		sp("exec", "bash", "claude_code.tool.execution", "claude-code", 320, 400, map[string]any{"span.type": "tool.execution", "success": true}),
		sp("edit", "turn", "claude_code.tool", "claude-code", 500, 600, map[string]any{"span.type": "tool", "tool_name": "Edit", "file_path": "/w/app/sign-in.tsx", "success": false}),
	}
	v := buildTraceView("t", spans, viewOptions{now: at(2000), staleAfter: time.Hour})
	rows := map[string]traceSpanView{}
	for _, s := range v.Spans {
		rows[s.ID] = s
	}
	if len(v.Spans) != 3 || v.Errors != 0 {
		t.Fatalf("rows %d errors %d: %+v", len(v.Spans), v.Errors, v.Spans)
	}
	task := rows["task"]
	if task.Title != "Add login form" || task.Worker != "W2" || !task.Task || rows["sub"].Worker != "lead" {
		t.Fatalf("task title %q worker %q/%q", task.Title, task.Worker, rows["sub"].Worker)
	}
	want := []stepView{
		{ID: "llm", Start: 20, End: 300, Kind: "llm", Name: "claude-haiku-5-5", Status: "ok", Tokens: 88},
		{ID: "bash", Start: 310, End: 400, Kind: "tool", Name: "Bash", Arg: "gh pr checks 42", Status: "ok"},
		{ID: "edit", Start: 500, End: 600, Kind: "tool", Name: "Edit", Arg: "sign-in.tsx", Status: "error"},
	}
	if fmt.Sprint(task.Steps) != fmt.Sprint(want) {
		t.Fatalf("steps\n got %+v\nwant %+v", task.Steps, want)
	}
	if len(rows["sub"].Steps) != 0 {
		t.Fatalf("sub-task got steps")
	}
}

func TestWorkerLabel(t *testing.T) {
	for in, want := range map[string]string{"eng-3": "W3", "w01": "W1", "eng-lead": "lead", "host-a.local": "host-a.lo…", "0": "W0"} {
		if got := workerLabel(map[string]any{"worker.id": in}, "eng"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Claude Code sends a span only when it ends, so while a task runs its steps
// arrive before their parent (the open agent turn). work.task.span_id puts
// them on the task; without it they go to one "Unattached steps" row. When
// the parent arrives, it decides. Steps are never actors or summary rows.
func TestOrphanStepsAttachByTaskSpanID(t *testing.T) {
	at := func(ms int) time.Time { return time.Unix(1_796_000_000, 0).Add(time.Duration(ms) * time.Millisecond) }
	sp := func(id, parent, name, svc string, from, to int, a map[string]any) domain.Span {
		s := domain.Span{TraceID: "t", SpanID: id, ParentSpanID: parent, Name: name, Service: svc, Start: at(from), Received: at(900), Attributes: a}
		if to > 0 {
			s.End = at(to)
		}
		return s
	}
	claude := func(extra map[string]any) map[string]any {
		a := map[string]any{"span.type": "tool", "tool_name": "Bash", "full_command": "npm test",
			// Copied from the resource by ingest:
			"task.id": "T-1", "gen_ai.agent.name": "eng", "worker.id": "eng-1"}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	task := sp("task", "", "eng · Add login", "agentfall", 0, 0, map[string]any{"task.role": "eng", "task.id": "T-1", "work.feature": "login"})
	spans := []domain.Span{
		task,
		sp("bash", "turn", "claude_code.tool", "claude-code", 100, 200, claude(map[string]any{AttrTaskSpanID: "task"})),
		sp("exec", "bash", "claude_code.tool.execution", "claude-code", 110, 200, map[string]any{"span.type": "tool.execution", AttrTaskSpanID: "task"}),
		sp("llm", "turn", "claude_code.llm_request", "claude-code", 210, 300, map[string]any{"span.type": "llm_request", AttrTaskSpanID: "task", "task.id": "T-1"}),
		sp("lost", "elsewhere", "claude_code.tool", "claude-code", 50, 60, map[string]any{"span.type": "tool", "tool_name": "Read", "file_path": "/a/b.go"}),
	}
	v := buildTraceView("t", spans, viewOptions{now: at(1000), staleAfter: time.Hour})
	rows := map[string]traceSpanView{}
	for _, s := range v.Spans {
		rows[s.ID] = s
	}
	// Feature row, task, unattached row: no step is a row.
	if len(v.Spans) != 3 || v.Running != 1 || v.Errors != 0 {
		t.Fatalf("rows %d running %d errors %d: %+v", len(v.Spans), v.Running, v.Errors, v.Spans)
	}
	if rows["task"].Worker != "W1" {
		t.Fatalf("worker from steps: %q", rows["task"].Worker)
	}
	if s := rows["task"].Steps; len(s) != 2 || s[0].ID != "bash" || s[1].ID != "llm" {
		t.Fatalf("task steps: %+v", s)
	}
	if u := rows[unattachedID]; u.Task || u.Actor != "" || len(u.Steps) != 1 || u.Steps[0].ID != "lost" {
		t.Fatalf("unattached: %+v", u)
	}

	// The turn arrives (the run ended): steps follow their real parent.
	turn := sp("turn", "task", "claude_code.interaction", "claude-code", 90, 400, map[string]any{"span.type": "interaction", AttrTaskSpanID: "task"})
	v = buildTraceView("t", append(spans, turn), viewOptions{now: at(1000), staleAfter: time.Hour})
	for _, s := range v.Spans {
		if s.ID == "task" && len(s.Steps) != 2 {
			t.Fatalf("after the turn: %+v", s.Steps)
		}
	}
}

// The trace list and the trace view agree on the name (the first work.title)
// and on idle time. Steps and feature rows are not tasks, so neither fills a gap.
func TestTraceTitleAndIdleBreaks(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t0 := time.Unix(1_796_000_000, 0)
	sp := func(id, parent, name string, from, to int, a map[string]any) domain.Span {
		s := domain.Span{TraceID: "t", SpanID: id, ParentSpanID: parent, Name: name, Service: "obs", Start: t0.Add(time.Duration(from) * time.Minute), Attributes: a}
		if to > 0 {
			s.End = t0.Add(time.Duration(to) * time.Minute)
		}
		return s
	}
	if err := db.Append([]domain.Span{
		sp("row", "", "ci-speed", 0, 1000, map[string]any{"work.feature": "ci-speed", "work.kind": "feature"}),
		sp("later", "row", "b", 100, 200, map[string]any{"work.feature": "ci-speed", "work.title": "Second"}),
		sp("intake", "row", "a", 1, 100, map[string]any{"work.title": " Cut CI time ", "task.title": "Plan it"}),
		sp("step", "later", "claude_code.tool", 500, 600, map[string]any{"span.type": "tool", "task.id": "x"}),
		sp("live", "row", "c", 1000, 0, map[string]any{"work.feature": "ci-speed"}),
	}); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(1010 * time.Minute)
	list, err := db.ListTraces(domain.TraceQuery{Limit: 5}, now, 1e6*time.Hour)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	v := buildTraceView("t", spansOf(t, db, "t"), viewOptions{now: now, staleAfter: 1e6 * time.Hour})
	idle := float64(801 * time.Minute / time.Millisecond)
	if l := list[0]; l.Title != "Cut CI time" || l.IdleMs != idle || fmt.Sprint(l.Features) != "[ci-speed]" {
		t.Errorf("list: title %q idle %v features %v", l.Title, l.IdleMs, l.Features)
	}
	if v.Title != "Cut CI time" || v.IdleMs != idle || len(v.Breaks) != 1 || v.Breaks[0] != (breakView{200 * 60e3, 1000 * 60e3}) {
		t.Errorf("view: title %q idle %v breaks %v", v.Title, v.IdleMs, v.Breaks)
	}
}
