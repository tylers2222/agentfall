package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
)

var t0 = time.Unix(1_796_000_000, 0).UTC()

func open(t *testing.T, path string) *SQLite {
	t.Helper()
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func span(trace, id string, endMs int) domain.Span {
	s := domain.Span{TraceID: trace, SpanID: id, Name: id, Start: t0, Attributes: map[string]any{"task.id": "task-" + id}}
	if endMs > 0 {
		s.End = t0.Add(time.Duration(endMs) * time.Millisecond)
	}
	return s
}

func mustAppend(t *testing.T, db *SQLite, spans ...domain.Span) {
	t.Helper()
	if err := db.Append(spans); err != nil {
		t.Fatal(err)
	}
}

func TestEndPostReplacesRunningButNotTheReverse(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	mustAppend(t, db, span("t", "a", 0))
	got, _ := db.Trace("t")
	if !got[0].Running() {
		t.Fatal("first post should be running")
	}

	ended := span("t", "a", 500)
	ended.Status = domain.StatusOK
	mustAppend(t, db, ended)
	// A late duplicate of the start post must not reopen the span.
	mustAppend(t, db, span("t", "a", 0))

	got, _ = db.Trace("t")
	if len(got) != 1 || got[0].Running() || got[0].End.Sub(got[0].Start) != 500*time.Millisecond || got[0].Status != domain.StatusOK {
		t.Fatalf("got %+v", got)
	}
}

func TestPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "o.db")
	db := open(t, path)
	s := span("t", "a", 100)
	s.Links = []domain.Link{{TraceID: "t", SpanID: "b"}}
	mustAppend(t, db, s)
	db.Close()

	got, err := open(t, path).Trace("t")
	if err != nil || len(got) != 1 || got[0].Attributes["task.id"] != "task-a" || got[0].Links[0].SpanID != "b" {
		t.Fatalf("after reopen: %+v %v", got, err)
	}
}

func TestListTracesSummarisesInSQL(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	clock := t0
	db.now = func() time.Time { clock = clock.Add(time.Second); return clock }

	root := span("a", "root", 3000)
	root.Attributes = map[string]any{"work.feature": "home"}
	failed := span("a", "failed", 1000)
	failed.ParentSpanID, failed.Status = "root", domain.StatusError
	failed.Attributes = map[string]any{"work.feature": "home"}
	live := span("a", "live", 0) // running, with a 60s heartbeat
	live.ParentSpanID = "root"
	live.Attributes = map[string]any{"work.feature": "invites", "obs.heartbeat.interval": int64(60)}
	mustAppend(t, db, root, failed, live)
	other := span("b", "x", 500)
	other.Service = "svc"
	mustAppend(t, db, other)
	mustAppend(t, db, span("a", "late", 10)) // trace a gets the latest write

	now := clock.Add(time.Minute)
	list, err := db.ListTraces(domain.TraceQuery{Limit: 10}, now, 2*time.Hour)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
	a := list[0]
	if a.TraceID != "a" || a.Title != "Features home, invites" || a.SpanCount != 4 || a.Running != 1 || a.Errors != 1 {
		t.Errorf("trace a: %+v", a)
	}
	if want := float64(now.Sub(t0)) / float64(time.Millisecond); a.DurationMs != want {
		t.Errorf("running span should stretch the trace to now: %v, want %v", a.DurationMs, want)
	}
	if b := list[1]; b.Title != "x" || b.Service != "svc" || b.Running != 0 || b.DurationMs != 500 {
		t.Errorf("trace b: %+v", b)
	}
	// Three missed heartbeats (3 min): the running span is stale, an error, not running.
	later, _ := db.ListTraces(domain.TraceQuery{Limit: 10}, now.Add(4*time.Minute), 2*time.Hour)
	if later[0].Running != 0 || later[0].Errors != 2 {
		t.Errorf("after 3 missed heartbeats: %+v", later[0])
	}
	if one, _ := db.ListTraces(domain.TraceQuery{Limit: 1}, now, time.Hour); len(one) != 1 || one[0].TraceID != "a" {
		t.Errorf("limit: %+v", one)
	}
}

func TestRerunOfSameSpanID(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	first := span("t", "task", 1000) // run 1: t0 .. t0+1s
	mustAppend(t, db, first)

	rerun := span("t", "task", 0) // run 2 starts later and is running
	rerun.Start = t0.Add(time.Hour)
	mustAppend(t, db, rerun)
	got, _ := db.Trace("t")
	if !got[0].Running() || !got[0].Start.Equal(rerun.Start) {
		t.Fatalf("re-run should replace the old finished copy: %+v", got[0])
	}

	mustAppend(t, db, first) // a late (spooled) copy of run 1 arrives
	got, _ = db.Trace("t")
	if !got[0].Start.Equal(rerun.Start) {
		t.Fatalf("a late copy of the old run must not win: %+v", got[0])
	}
}

func TestBadSpanIsSkippedNotTheBatch(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	bad := span("t", "bad", 10)
	bad.Attributes = map[string]any{"f": func() {}} // cannot be encoded as JSON
	err := db.Append([]domain.Span{span("t", "a", 10), bad, span("t", "b", 10)})
	if err == nil {
		t.Fatal("want an error reporting the skipped span")
	}
	if got, _ := db.Trace("t"); len(got) != 2 {
		t.Fatalf("stored %d spans, want the 2 good ones", len(got))
	}
}

func TestDeleteBefore(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	db.now = func() time.Time { return t0 }
	mustAppend(t, db, span("old", "a", 10), span("old", "b", 10))
	db.now = func() time.Time { return t0.Add(48 * time.Hour) }
	mustAppend(t, db, span("new", "a", 10))
	n, err := db.DeleteBefore(t0.Add(24 * time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if list, _ := db.ListTraces(domain.TraceQuery{Limit: 10}, t0, time.Hour); len(list) != 1 || list[0].TraceID != "new" {
		t.Fatalf("left %+v", list)
	}
}

func TestPRsPerRepo(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	merged := t0.Add(time.Hour)
	if err := db.UpsertPRs("o/a", []domain.PullRequest{
		{Number: 12, HeadRef: "home", BaseRef: "master", State: "MERGED", MergedAt: &merged},
		{Number: 13, HeadRef: "home-2", BaseRef: "home", State: "OPEN", BasePR: 12},
	}); err != nil {
		t.Fatal(err)
	}
	// Same number in another repo is a different PR.
	_ = db.UpsertPRs("o/b", []domain.PullRequest{{Number: 12, HeadRef: "x", BaseRef: "main", State: "OPEN"}})
	_ = db.UpsertPRs("o/a", []domain.PullRequest{{Number: 13, HeadRef: "home-2", BaseRef: "home", State: "MERGED", BasePR: 12}})

	got, _ := db.PRs()
	if len(got) != 3 {
		t.Fatalf("got %d PRs, want 3: %+v", len(got), got)
	}
	if got[0].Repo != "o/a" || got[0].Number != 13 || got[0].State != "MERGED" || got[0].BasePR != 12 {
		t.Errorf("o/a#13: %+v", got[0])
	}
	if !got[1].MergedAt.Equal(merged) || got[2].Repo != "o/b" {
		t.Errorf("%+v / %+v", got[1], got[2])
	}
}

// A version 1 database (PRs keyed by number, task-link columns) opens and is migrated.
func TestMigratesVersion1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o.db")
	db := open(t, path)
	mustAppend(t, db, span("t", "a", 10))
	_, _ = db.w.Exec(`DROP TABLE prs; CREATE TABLE prs (number INTEGER PRIMARY KEY, task_id TEXT); PRAGMA user_version = 0`)
	db.Close()

	db = open(t, path)
	if err := db.UpsertPRs("o/a", []domain.PullRequest{{Number: 1}}); err != nil {
		t.Fatalf("after migration: %v", err)
	}
	if spans, _ := db.Trace("t"); len(spans) != 1 {
		t.Fatal("spans must survive the migration")
	}
}

// R2-7: replaying an unchanged ended span is a no-op, so the trace keeps its
// place in the list and its retention clock. A change still lands.
func TestUnchangedReplayKeepsReceived(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	clock := t0
	db.now = func() time.Time { return clock }
	ended := span("t", "a", 500)
	mustAppend(t, db, ended)
	clock = t0.Add(time.Hour)
	mustAppend(t, db, ended)
	if got, _ := db.Trace("t"); !got[0].Received.Equal(t0) {
		t.Fatalf("replay bumped received to %v", got[0].Received)
	}
	if n, _ := db.DeleteBefore(t0.Add(time.Minute)); n != 1 {
		t.Fatalf("replay restarted the retention clock: deleted %d", n)
	}

	mustAppend(t, db, ended)
	changed := ended
	changed.Status = domain.StatusError
	clock = t0.Add(2 * time.Hour)
	mustAppend(t, db, changed)
	if got, _ := db.Trace("t"); !got[0].Received.Equal(clock) || got[0].Status != domain.StatusError {
		t.Fatalf("change not stored: %+v", got[0])
	}

	running := span("t", "b", 0)
	mustAppend(t, db, running)
	clock = clock.Add(time.Minute)
	mustAppend(t, db, running) // a heartbeat: same content, still counts
	for _, s := range must(db.Trace("t")) {
		if s.SpanID == "b" && !s.Received.Equal(clock) {
			t.Fatalf("heartbeat did not refresh received: %v", s.Received)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestDeleteTracesAndLookups(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	ids := []string{"b0000000aaaaaaaaaaaaaaaaaaaaaaaa", "b0000000bbbbbbbbbbbbbbbbbbbbbbbb", "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	for _, id := range ids {
		mustAppend(t, db, span(id, "a", 5), span(id, "b", 5))
	}
	if got := must(db.TraceIDsWithPrefix("b0000000")); len(got) != 2 {
		t.Fatalf("prefix: %v", got)
	}
	known := must(db.HasTraces([]string{ids[2], "ffffffffffffffffffffffffffffffff"}))
	if !known[ids[2]] || len(known) != 1 {
		t.Fatalf("HasTraces: %v", known)
	}
	tr, sp, err := db.DeleteTraces([]string{ids[0], ids[1], "ffffffffffffffffffffffffffffffff"})
	if err != nil || tr != 2 || sp != 4 {
		t.Fatalf("deleted %d traces %d spans: %v", tr, sp, err)
	}
	if left := must(db.TraceIDsBefore(time.Now().Add(time.Hour))); len(left) != 1 || left[0] != ids[2] {
		t.Fatalf("left %v", left)
	}
}

func TestListTracesActors(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	a, b, c := span("t", "a", 5), span("t", "b", 5), span("t", "c", 5)
	a.Attributes = map[string]any{"task.role": "design"}
	b.Attributes = map[string]any{"gen_ai.agent.name": "Eng", "task.role": "design"}
	b.Start = t0.Add(time.Millisecond)
	c.Service, c.Start = "obs", t0.Add(2*time.Millisecond)
	mustAppend(t, db, a, b, c)
	list := must(db.ListTraces(domain.TraceQuery{Limit: 5}, t0, time.Hour))
	if got := strings.Join(list[0].Actors, ","); got != "design,Eng,obs" {
		t.Fatalf("actors %q", got)
	}
}

func TestSidebarTitleDropsActorPrefix(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	s := span("t", "a", 5)
	s.Name, s.Attributes = "design · TEST obs3 e", map[string]any{"task.role": "design"}
	mustAppend(t, db, s)
	if got := must(db.ListTraces(domain.TraceQuery{Limit: 5}, t0, time.Hour))[0].Title; got != "TEST obs3 e" {
		t.Fatalf("title %q", got)
	}
	if got := stripActorPrefix("plan · x", []string{"design"}); got != "plan · x" {
		t.Fatalf("non-actor prefix stripped: %q", got)
	}
}

// An agent's own spans inside a task are not actors, running work or
// failures in the sidebar; task.title names the trace.
func TestListTracesIgnoresSteps(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	task := span("t", "a", 0)
	task.Name, task.Service = "Shared context: …", "obs"
	task.Attributes = map[string]any{"task.role": "eng", "task.title": "Add login form"}
	tool := span("t", "b", 5)
	tool.ParentSpanID, tool.Name, tool.Service, tool.Status = "a", "claude_code.tool", "claude-code", domain.StatusError
	tool.Attributes = map[string]any{"span.type": "tool"}
	llm := span("t", "c", 0)
	llm.ParentSpanID, llm.Name, llm.Service, llm.Attributes = "a", "claude_code.llm_request", "claude-code", map[string]any{}
	mustAppend(t, db, task, tool, llm)
	got := must(db.ListTraces(domain.TraceQuery{Limit: 5}, t0, time.Hour))[0]
	if got.Running != 1 || got.Errors != 0 || strings.Join(got.Actors, ",") != "eng" || got.Title != "Add login form" {
		t.Fatalf("running %d errors %d actors %v title %q", got.Running, got.Errors, got.Actors, got.Title)
	}
}

// A span that names its task (work.task.span_id) is a step even when its
// parent is not stored and it carries task.* attributes.
func TestTaggedStepsAreNotActors(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "o.db"))
	task := span("t", "a", 0)
	task.Service, task.Attributes = "agentfall", map[string]any{"task.role": "eng"}
	step := span("t", "b", 5)
	step.ParentSpanID, step.Service, step.Status = "open-turn", "claude-code", domain.StatusError
	step.Attributes = map[string]any{"work.task.span_id": "a", "task.id": "T-1", "gen_ai.agent.name": "claude"}
	mustAppend(t, db, task, step)
	got := must(db.ListTraces(domain.TraceQuery{Limit: 5}, t0, time.Hour))[0]
	if got.Running != 1 || got.Errors != 0 || strings.Join(got.Actors, ",") != "eng" {
		t.Fatalf("running %d errors %d actors %v", got.Running, got.Errors, got.Actors)
	}
}
