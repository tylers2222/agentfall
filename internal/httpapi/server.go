// Package httpapi exposes the domain over HTTP and serves the embedded frontend.
package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
)

type Options struct {
	StaleAfter time.Duration
	// Token, when set, is required for everything but /api/health: as a
	// Bearer token, an X-Agentfall-Token header, or ?token= (which sets a cookie).
	Token string
	Now   func() time.Time // for tests; defaults to time.Now
}

type Server struct {
	system *domain.SystemService
	spans  domain.SpanReader
	prs    domain.PRStore
	assets fs.FS
	opts   Options
	log    *slog.Logger
}

func New(system *domain.SystemService, spans domain.SpanReader, prs domain.PRStore, assets fs.FS, log *slog.Logger, opts Options) *Server {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.StaleAfter <= 0 {
		opts.StaleAfter = 2 * time.Hour
	}
	return &Server{system: system, spans: spans, prs: prs, assets: assets, opts: opts, log: log}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/system", s.systemInfo)
	mux.HandleFunc("GET /api/traces", s.listTraces)
	mux.HandleFunc("GET /api/traces/{id}", s.getTrace)
	mux.HandleFunc("GET /api/prs", s.listPRs)
	mux.HandleFunc("/api/", apiFallback)  // unknown API paths
	mux.Handle("/", spaHandler(s.assets)) // GET/HEAD only; anything else is 405
	return s.auth(mux)
}

// apiFallback answers what no API route matched: 405 for a method this port
// never accepts, 404 for an unknown read.
func apiFallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	http.NotFound(w, r)
}

const tokenCookie = "agentfall_token"

func (s *Server) auth(next http.Handler) http.Handler {
	if s.opts.Token == "" {
		return next
	}
	want := []byte(s.opts.Token)
	ok := func(got string) bool { return got != "" && subtle.ConstantTimeCompare([]byte(got), want) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}
		if q := r.URL.Query().Get("token"); q != "" {
			if !ok(q) {
				http.Error(w, "invalid token", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: tokenCookie, Value: q, Path: "/", HttpOnly: true,
				SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600})
			u := *r.URL
			qs := u.Query()
			qs.Del("token")
			u.RawQuery = qs.Encode()
			http.Redirect(w, r, u.RequestURI(), http.StatusSeeOther) // drop the token from the address bar
			return
		}
		bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		cookie := ""
		if c, err := r.Cookie(tokenCookie); err == nil {
			cookie = c.Value
		}
		if ok(bearer) || ok(r.Header.Get("X-Agentfall-Token")) || ok(r.Header.Get("X-Obs-Token")) || ok(cookie) {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "unauthorized: open this page with ?token=<token>", http.StatusUnauthorized)
	})
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) systemInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.system.Info())
}

// Trace list paging: ?limit=N (default 100, at most 1000) and
// ?before=<cursor>, where the cursor is the X-Next-Cursor header of the
// previous page. The body stays a plain array.
const (
	defaultListLimit = 100
	maxListLimit     = 1000
)

func (s *Server) listTraces(w http.ResponseWriter, r *http.Request) {
	q := domain.TraceQuery{Limit: defaultListLimit}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			http.Error(w, "limit: want a positive integer", http.StatusBadRequest)
			return
		}
		q.Limit = min(n, maxListLimit)
	}
	if v := r.URL.Query().Get("before"); v != "" {
		c, ok := parseCursor(v)
		if !ok {
			http.Error(w, "before: want a cursor from X-Next-Cursor", http.StatusBadRequest)
			return
		}
		q.Before = &c
	}
	list, err := s.spans.ListTraces(q, s.opts.Now(), s.opts.StaleAfter)
	if err != nil {
		s.fail(w, err)
		return
	}
	if list == nil {
		list = []domain.TraceSummary{}
	}
	if len(list) == q.Limit {
		last := list[len(list)-1]
		w.Header().Set("X-Next-Cursor", strconv.FormatInt(last.Updated.UnixNano(), 10)+"-"+last.TraceID)
	}
	writeJSON(w, http.StatusOK, list)
}

func parseCursor(v string) (domain.TraceCursor, bool) {
	ns, id, ok := strings.Cut(v, "-")
	n, err := strconv.ParseInt(ns, 10, 64)
	if !ok || err != nil || n <= 0 || id == "" || len(id) > 64 {
		return domain.TraceCursor{}, false
	}
	return domain.TraceCursor{Updated: time.Unix(0, n), TraceID: id}, true
}

func (s *Server) getTrace(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(r.PathValue("id"))
	prs, err := s.prs.PRs()
	if err != nil {
		s.fail(w, err)
		return
	}
	spans, err := s.spans.Trace(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(spans) == 0 {
		http.Error(w, "trace not found", http.StatusNotFound)
		return
	}
	o := viewOptions{now: s.opts.Now(), staleAfter: s.opts.StaleAfter, prs: newPRIndex(prs), known: s.linkedTraces(id, spans)}
	writeJSON(w, http.StatusOK, buildTraceView(id, spans, o))
}

// traceLookup is implemented by stores that can say which traces exist.
type traceLookup interface {
	HasTraces(ids []string) (map[string]bool, error)
}

// linkedTraces reports which traces that spans link to are stored, so the
// details panel can make those links clickable. Errors just mean no links.
func (s *Server) linkedTraces(self string, spans []domain.Span) map[string]bool {
	lookup, ok := s.spans.(traceLookup)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	var ids []string
	for _, sp := range spans {
		for _, l := range sp.Links {
			if l.TraceID != self && !seen[l.TraceID] && len(ids) < 500 {
				seen[l.TraceID] = true
				ids = append(ids, l.TraceID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	known, err := lookup.HasTraces(ids)
	if err != nil {
		s.log.Warn("link lookup", "err", err)
		return nil
	}
	return known
}

func (s *Server) listPRs(w http.ResponseWriter, _ *http.Request) {
	prs, err := s.prs.PRs()
	if err != nil {
		s.fail(w, err)
		return
	}
	if prs == nil {
		prs = []domain.PullRequest{}
	}
	writeJSON(w, http.StatusOK, prs)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("api", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
