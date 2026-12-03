// Package store persists spans and pull requests in SQLite.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go driver, so the binary cross-compiles without cgo

	"github.com/tylers2222/agentfall/internal/domain"
)

const schema = `
CREATE TABLE IF NOT EXISTS spans (
	trace_id       TEXT    NOT NULL,
	span_id        TEXT    NOT NULL,
	parent_span_id TEXT    NOT NULL DEFAULT '',
	name           TEXT    NOT NULL,
	service        TEXT    NOT NULL DEFAULT '',
	start_ns       INTEGER NOT NULL,
	end_ns         INTEGER NOT NULL DEFAULT 0, -- 0 while running
	status         INTEGER NOT NULL DEFAULT 0,
	status_message TEXT    NOT NULL DEFAULT '',
	attributes     TEXT    NOT NULL DEFAULT '{}',
	links          TEXT    NOT NULL DEFAULT '[]',
	received_ns    INTEGER NOT NULL,
	PRIMARY KEY (trace_id, span_id)
);
CREATE INDEX IF NOT EXISTS spans_by_received ON spans (trace_id, received_ns);
CREATE INDEX IF NOT EXISTS spans_received ON spans (received_ns);

CREATE TABLE IF NOT EXISTS prs (
	repo       TEXT    NOT NULL,
	number     INTEGER NOT NULL,
	title      TEXT    NOT NULL,
	url        TEXT    NOT NULL,
	head_ref   TEXT    NOT NULL,
	base_ref   TEXT    NOT NULL,
	state      TEXT    NOT NULL,
	merged_at  INTEGER,
	base_pr    INTEGER NOT NULL DEFAULT 0,
	updated_ns INTEGER NOT NULL,
	PRIMARY KEY (repo, number)
);
PRAGMA user_version = 2;
`

// SQLite stores spans and PRs. Writes go through one connection, so the ingest
// writer and the PR poller never contend for SQLite's write lock; reads use a
// separate pool and, with WAL, run alongside writes.
type SQLite struct {
	w   *sql.DB
	r   *sql.DB
	now func() time.Time
}

func OpenSQLite(path string) (*SQLite, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + url.PathEscape(path) +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	w, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	if err := migrate(w); err != nil {
		w.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if _, err := w.Exec(schema); err != nil {
		w.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	r, err := sql.Open("sqlite", dsn)
	if err != nil {
		w.Close()
		return nil, err
	}
	return &SQLite{w: w, r: r, now: time.Now}, nil
}

// migrate brings an older database up to the current schema. Version 1 keyed
// PRs by number alone and stored task links; PRs are a cache of the
// GitHub poll, so the table is dropped and refilled on the next poll.
func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v < 2 {
		_, err := db.Exec(`DROP TABLE IF EXISTS prs`)
		return err
	}
	return nil
}

func (s *SQLite) Close() error {
	return errors.Join(s.r.Close(), s.w.Close())
}

// Append upserts spans. Same trace and span id with the same start time is
// the same run: an ended copy replaces a running one, never the reverse, and
// a running copy replaces a running one (a heartbeat). A copy with a later
// start is a new run of that span id and replaces whatever is stored; one
// with an earlier start is a late copy of an old run and is ignored.
//
// A span that cannot be stored is skipped, not the batch; Append reports how
// many were skipped after committing the rest.
func (s *SQLite) Append(spans []domain.Span) error {
	tx, err := s.w.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`
		INSERT INTO spans (trace_id, span_id, parent_span_id, name, service, start_ns, end_ns,
		                   status, status_message, attributes, links, received_ns)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (trace_id, span_id) DO UPDATE SET
			parent_span_id = excluded.parent_span_id, name = excluded.name, service = excluded.service,
			start_ns = excluded.start_ns, end_ns = excluded.end_ns, status = excluded.status,
			status_message = excluded.status_message, attributes = excluded.attributes,
			links = excluded.links, received_ns = excluded.received_ns
		WHERE CASE
			WHEN excluded.start_ns > spans.start_ns THEN 1
			WHEN excluded.start_ns < spans.start_ns THEN 0
			ELSE (excluded.end_ns <> 0 OR spans.end_ns = 0)
			 -- an unchanged ended replay is a no-op: it keeps its place in the
			 -- list and its retention clock. A running copy (a heartbeat) always
			 -- counts, because it refreshes received_ns.
			 AND NOT (excluded.end_ns <> 0
			          AND excluded.end_ns IS spans.end_ns
			          AND excluded.parent_span_id IS spans.parent_span_id
			          AND excluded.name IS spans.name
			          AND excluded.service IS spans.service
			          AND excluded.status IS spans.status
			          AND excluded.status_message IS spans.status_message
			          AND excluded.attributes IS spans.attributes
			          AND excluded.links IS spans.links)
		END`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := s.now().UnixNano()
	var skipped int
	var firstErr error
	for _, sp := range spans {
		err := s.appendOne(stmt, sp, now)
		if err != nil {
			skipped++
			if firstErr == nil {
				firstErr = fmt.Errorf("span %s/%s: %w", sp.TraceID, sp.SpanID, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if skipped > 0 {
		return fmt.Errorf("skipped %d of %d spans; first: %w", skipped, len(spans), firstErr)
	}
	return nil
}

func (s *SQLite) appendOne(stmt *sql.Stmt, sp domain.Span, now int64) error {
	attrs, err := json.Marshal(nonNilMap(sp.Attributes))
	if err != nil {
		return err
	}
	links, err := json.Marshal(nonNilLinks(sp.Links))
	if err != nil {
		return err
	}
	_, err = stmt.Exec(sp.TraceID, sp.SpanID, sp.ParentSpanID, sp.Name, sp.Service,
		nanos(sp.Start), nanos(sp.End), int(sp.Status), sp.StatusMessage, string(attrs), string(links), now)
	return err
}

// ListTraces summarises traces in SQL, without decoding span attributes in Go.
func (s *SQLite) ListTraces(q domain.TraceQuery, now time.Time, staleAfter time.Duration) ([]domain.TraceSummary, error) {
	var beforeNs int64
	var beforeID string
	if q.Before != nil {
		beforeNs, beforeID = q.Before.Updated.UnixNano(), q.Before.TraceID
	}
	rows, err := s.r.Query(`
		WITH recent AS (
			SELECT trace_id, max(received_ns) AS last FROM spans
			GROUP BY trace_id
			HAVING :bns = 0 OR last < :bns OR (last = :bns AND trace_id < :bid)
			ORDER BY last DESC, trace_id DESC LIMIT :limit
		), s AS (
			SELECT sp.trace_id, sp.span_id, sp.parent_span_id, sp.name, sp.service, sp.start_ns,
			       sp.end_ns, sp.status, sp.received_ns, recent.last,
			       NULLIF(trim(CAST(json_extract(sp.attributes, '$."work.feature"') AS TEXT)), '') AS feature,
			       COALESCE(NULLIF(trim(CAST(json_extract(sp.attributes, '$."gen_ai.agent.name"') AS TEXT)), ''),
			                NULLIF(trim(CAST(json_extract(sp.attributes, '$."task.role"') AS TEXT)), ''),
			                NULLIF(trim(sp.service), '')) AS actor,
			       CASE WHEN typeof(COALESCE(json_extract(sp.attributes, '$."agentfall.heartbeat.interval"'), json_extract(sp.attributes, '$."obs.heartbeat.interval"'))) IN ('integer', 'real')
			                 AND COALESCE(json_extract(sp.attributes, '$."agentfall.heartbeat.interval"'), json_extract(sp.attributes, '$."obs.heartbeat.interval"')) > 0
			                 AND COALESCE(json_extract(sp.attributes, '$."agentfall.heartbeat.interval"'), json_extract(sp.attributes, '$."obs.heartbeat.interval"')) < 604800
			            THEN CAST(3e9 * COALESCE(json_extract(sp.attributes, '$."agentfall.heartbeat.interval"'), json_extract(sp.attributes, '$."obs.heartbeat.interval"')) AS INTEGER)
			            ELSE :stale END AS stale_ns,
			       COALESCE(NULLIF(trim(CAST(json_extract(sp.attributes, '$."task.title"') AS TEXT)), ''),
			                NULLIF(trim(CAST(json_extract(sp.attributes, '$."work.title"') AS TEXT)), ''),
			                sp.name) AS title,
			       -- An agent's own spans inside a task (see httpapi/steps.go): not
			       -- counted as actors, running work or failures.
			       (json_type(sp.attributes, '$."work.task.span_id"') IS NOT NULL
			        OR (sp.parent_span_id <> ''
			            AND (sp.name LIKE 'claude\_code.%' ESCAPE '\' OR json_type(sp.attributes, '$."span.type"') IS NOT NULL))) AS step,
			       NULLIF(trim(CAST(json_extract(sp.attributes, '$."work.title"') AS TEXT)), '') AS trace_title,
			       -- A task, by the same rule as httpapi's isTaskSpan.
			       (json_type(sp.attributes, '$."work.task.span_id"') IS NULL
			        AND json_type(sp.attributes, '$."span.type"') IS NULL
			        AND sp.name NOT LIKE 'claude\_code.%' ESCAPE '\'
			        AND COALESCE(trim(CAST(json_extract(sp.attributes, '$."work.kind"') AS TEXT)), '') <> 'feature'
			        AND EXISTS (SELECT 1 FROM json_each(sp.attributes) WHERE key LIKE 'work.%' OR key LIKE 'task.%')) AS task
			FROM spans sp JOIN recent ON recent.trace_id = sp.trace_id
		)
		SELECT trace_id, min(start_ns),
		       max(CASE WHEN end_ns <> 0 THEN end_ns
		                WHEN :now - received_ns <= stale_ns THEN :now
		                ELSE received_ns + stale_ns END),
		       count(*),
		       sum(NOT step AND end_ns = 0 AND :now - received_ns <= stale_ns),
		       sum(NOT step AND (status = 2 OR (end_ns = 0 AND :now - received_ns > stale_ns))),
		       json_group_array(DISTINCT feature) FILTER (WHERE feature IS NOT NULL),
		       (SELECT json_group_array(actor) FROM (SELECT x.actor FROM s x WHERE x.trace_id = s.trace_id AND x.actor IS NOT NULL AND NOT x.step
		            GROUP BY x.actor ORDER BY min(x.start_ns) LIMIT 8)),
		       max(last),
		       (SELECT x.service FROM s x WHERE x.trace_id = s.trace_id AND x.service <> ''
		        ORDER BY x.start_ns LIMIT 1),
		       (SELECT x.title FROM s x WHERE x.trace_id = s.trace_id AND (x.parent_span_id = ''
		            OR NOT EXISTS (SELECT 1 FROM s y WHERE y.trace_id = x.trace_id AND y.span_id = x.parent_span_id))
		        ORDER BY x.start_ns LIMIT 1),
		       (SELECT x.trace_title FROM s x WHERE x.trace_id = s.trace_id AND x.trace_title IS NOT NULL
		        ORDER BY x.start_ns, x.span_id LIMIT 1),
		       json_group_array(json_array(start_ns, CASE WHEN end_ns <> 0 THEN end_ns
		                WHEN :now - received_ns <= stale_ns THEN :now
		                ELSE received_ns + stale_ns END)) FILTER (WHERE task)
		FROM s GROUP BY trace_id ORDER BY max(last) DESC, trace_id DESC`,
		sql.Named("limit", q.Limit), sql.Named("bns", beforeNs), sql.Named("bid", beforeID), sql.Named("now", now.UnixNano()), sql.Named("stale", staleAfter.Nanoseconds()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.TraceSummary
	for rows.Next() {
		var t domain.TraceSummary
		var start, end, last int64
		var features, actors, tasks string
		var service, root, title sql.NullString
		if err := rows.Scan(&t.TraceID, &start, &end, &t.SpanCount, &t.Running, &t.Errors,
			&features, &actors, &last, &service, &root, &title, &tasks); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(features), &t.Features)
		_ = json.Unmarshal([]byte(actors), &t.Actors)
		slices.Sort(t.Features)
		t.Start, t.Updated, t.Service = fromNanos(start), fromNanos(last), service.String
		t.DurationMs = float64(end-start) / float64(time.Millisecond)
		var pairs [][2]int64
		_ = json.Unmarshal([]byte(tasks), &pairs)
		busy := make([]domain.Interval, len(pairs))
		for i, p := range pairs {
			busy[i] = domain.Interval{Start: p[0], End: p[1]}
		}
		_, idle := domain.IdleBreaks(busy, start, end)
		t.IdleMs = float64(idle) / float64(time.Millisecond)
		switch {
		case title.String != "":
			t.Title = title.String
		case len(t.Features) == 1:
			t.Title = "Feature " + t.Features[0]
		case len(t.Features) > 1:
			t.Title = "Features " + strings.Join(t.Features, ", ")
		default:
			t.Title = stripActorPrefix(root.String, t.Actors)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// HasTraces reports which of ids have at least one stored span.
func (s *SQLite) HasTraces(ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(ids)
	rows, err := s.r.Query(`SELECT DISTINCT trace_id FROM spans WHERE trace_id IN (SELECT value FROM json_each(?))`, string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// DeleteTraces removes the traces with these ids, and returns how many
// traces and spans it removed.
func (s *SQLite) DeleteTraces(ids []string) (traces, spans int64, err error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	b, _ := json.Marshal(ids)
	q := `SELECT value FROM json_each(?)`
	if err = s.r.QueryRow(`SELECT count(DISTINCT trace_id) FROM spans WHERE trace_id IN (`+q+`)`, string(b)).Scan(&traces); err != nil {
		return 0, 0, err
	}
	res, err := s.w.Exec(`DELETE FROM spans WHERE trace_id IN (`+q+`)`, string(b))
	if err != nil {
		return 0, 0, err
	}
	spans, err = res.RowsAffected()
	return traces, spans, err
}

// TraceIDsBefore lists traces whose last write is older than cutoff.
func (s *SQLite) TraceIDsBefore(cutoff time.Time) ([]string, error) {
	return s.ids(`SELECT trace_id FROM spans GROUP BY trace_id HAVING max(received_ns) < ?`, cutoff.UnixNano())
}

func (s *SQLite) ids(query string, args ...any) ([]string, error) {
	rows, err := s.r.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// TraceIDsWithPrefix lists stored trace ids that start with prefix (hex).
func (s *SQLite) TraceIDsWithPrefix(prefix string) ([]string, error) {
	return s.ids(`SELECT DISTINCT trace_id FROM spans WHERE substr(trace_id, 1, length(?)) = ?`, prefix, prefix)
}

// stripActorPrefix drops a leading "<actor> · " from a title, since the UI
// shows the actor as a colored dot.
func stripActorPrefix(title string, actors []string) string {
	head, rest, ok := strings.Cut(title, " · ")
	if !ok || strings.TrimSpace(rest) == "" {
		return title
	}
	for _, a := range actors {
		if strings.EqualFold(strings.TrimSpace(head), a) {
			return strings.TrimSpace(rest)
		}
	}
	return title
}

// DeleteBefore removes every trace whose last write is older than cutoff, and
// returns how many traces it removed.
func (s *SQLite) DeleteBefore(cutoff time.Time) (int64, error) {
	res, err := s.w.Exec(`
		WITH old AS (SELECT trace_id FROM spans GROUP BY trace_id HAVING max(received_ns) < ?)
		DELETE FROM spans WHERE trace_id IN (SELECT trace_id FROM old)`, cutoff.UnixNano())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *SQLite) Trace(traceID string) ([]domain.Span, error) {
	rows, err := s.r.Query(`
		SELECT span_id, parent_span_id, name, service, start_ns, end_ns, status, status_message,
		       attributes, links, received_ns
		FROM spans WHERE trace_id = ? ORDER BY start_ns LIMIT ?`, traceID, domain.MaxTraceSpans)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Span
	for rows.Next() {
		sp := domain.Span{TraceID: traceID}
		var start, end, received int64
		var status int
		var attrs, links string
		if err := rows.Scan(&sp.SpanID, &sp.ParentSpanID, &sp.Name, &sp.Service, &start, &end,
			&status, &sp.StatusMessage, &attrs, &links, &received); err != nil {
			return nil, err
		}
		sp.Start, sp.End, sp.Received = fromNanos(start), fromNanos(end), fromNanos(received)
		sp.Status = domain.StatusCode(status)
		if err := json.Unmarshal([]byte(attrs), &sp.Attributes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(links), &sp.Links); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

func (s *SQLite) UpsertPRs(repo string, prs []domain.PullRequest) error {
	tx, err := s.w.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`
		INSERT INTO prs (repo, number, title, url, head_ref, base_ref, state, merged_at, base_pr, updated_ns)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (repo, number) DO UPDATE SET
			title = excluded.title, url = excluded.url, head_ref = excluded.head_ref,
			base_ref = excluded.base_ref, state = excluded.state, merged_at = excluded.merged_at,
			base_pr = excluded.base_pr, updated_ns = excluded.updated_ns`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := s.now().UnixNano()
	for _, p := range prs {
		var merged any
		if p.MergedAt != nil {
			merged = p.MergedAt.UnixNano()
		}
		if _, err := stmt.Exec(repo, p.Number, p.Title, p.URL, p.HeadRef, p.BaseRef, p.State, merged, p.BasePR, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLite) PRs() ([]domain.PullRequest, error) {
	rows, err := s.r.Query(`
		SELECT repo, number, title, url, head_ref, base_ref, state, merged_at, base_pr
		FROM prs ORDER BY repo, number DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PullRequest
	for rows.Next() {
		var p domain.PullRequest
		var merged sql.NullInt64
		if err := rows.Scan(&p.Repo, &p.Number, &p.Title, &p.URL, &p.HeadRef, &p.BaseRef, &p.State, &merged, &p.BasePR); err != nil {
			return nil, err
		}
		if merged.Valid {
			t := fromNanos(merged.Int64)
			p.MergedAt = &t
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func nanos(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func fromNanos(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n).UTC()
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func nonNilLinks(l []domain.Link) []domain.Link {
	if l == nil {
		return []domain.Link{}
	}
	return l
}
