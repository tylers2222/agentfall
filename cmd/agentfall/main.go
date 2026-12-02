package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
	envvar "github.com/tylers2222/agentfall/internal/env"
	"github.com/tylers2222/agentfall/internal/github"
	"github.com/tylers2222/agentfall/internal/httpapi"
	"github.com/tylers2222/agentfall/internal/ingest"
	"github.com/tylers2222/agentfall/internal/obsrun"
	"github.com/tylers2222/agentfall/internal/store"
	"github.com/tylers2222/agentfall/web"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

type config struct {
	uiAddr, otlpAddr string
	queueBytes       int64
	dbPath           string
	staleAfter       time.Duration
	retain           dayDuration
	uiToken          string
	spoolDir         string
	repos            repoList
	gh               string
	prPoll           time.Duration
	prLimit          int
}

// dayDuration is a duration flag that also accepts days, e.g. "30d".
type dayDuration time.Duration

func (d *dayDuration) String() string { return time.Duration(*d).String() }
func (d *dayDuration) Set(v string) error {
	if n, ok := strings.CutSuffix(v, "d"); ok {
		days, err := strconv.ParseFloat(n, 64)
		if err != nil || days < 0 {
			return fmt.Errorf("invalid days %q", v)
		}
		*d = dayDuration(time.Duration(days * 24 * float64(time.Hour)))
		return nil
	}
	x, err := time.ParseDuration(v)
	*d = dayDuration(x)
	return err
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

const pruneUsage = `usage: agentfall prune [flags]

Deletes traces from the database, all spans of each. Safe while agentfall serve
runs. Give --older-than, --trace, or both.

Flags:
`

// prune deletes traces by age or by id. It returns the exit code.
func prune(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agentfall prune", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, pruneUsage); fs.PrintDefaults() }
	dbPath := fs.String("db", firstNonEmpty(envvar.Get(os.Getenv, "DB"), "agentfall.db"), "SQLite database file ($AGENTFALL_DB)")
	var older dayDuration
	fs.Var(&older, "older-than", "delete traces with no write for this long, e.g. 7d or 12h")
	var traces multiFlag
	fs.Var(&traces, "trace", `delete this trace id (repeatable); end it with "*" to match a prefix, e.g. b0000000*`)
	dry := fs.Bool("dry-run", false, "print what would be deleted, and delete nothing")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if older <= 0 && len(traces) == 0 || fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	if _, err := os.Stat(*dbPath); err != nil {
		fmt.Fprintf(stderr, "agentfall prune: %v\n", err) // don't create an empty database
		return 1
	}
	db, err := store.OpenSQLite(*dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "agentfall prune: %v\n", err)
		return 1
	}
	defer db.Close()

	var ids []string
	if older > 0 {
		found, err := db.TraceIDsBefore(time.Now().Add(-time.Duration(older)))
		if err != nil {
			fmt.Fprintf(stderr, "agentfall prune: %v\n", err)
			return 1
		}
		ids = append(ids, found...)
	}
	for _, t := range traces {
		t = strings.ToLower(strings.TrimSpace(t))
		prefix, isPrefix := strings.CutSuffix(t, "*")
		if !isHex(prefix) || prefix == "" || (!isPrefix && len(prefix) != 32) || len(prefix) > 32 {
			fmt.Fprintf(stderr, "agentfall prune: --trace %q: want 32 hex characters, or a hex prefix ending in *\n", t)
			return 2
		}
		if !isPrefix {
			ids = append(ids, prefix)
			continue
		}
		found, err := db.TraceIDsWithPrefix(prefix)
		if err != nil {
			fmt.Fprintf(stderr, "agentfall prune: %v\n", err)
			return 1
		}
		ids = append(ids, found...)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)

	if *dry {
		known, err := db.HasTraces(ids)
		if err != nil {
			fmt.Fprintf(stderr, "agentfall prune: %v\n", err)
			return 1
		}
		for _, id := range ids {
			if known[id] {
				fmt.Fprintln(stdout, id)
			}
		}
		fmt.Fprintf(stdout, "would delete %d traces\n", len(known))
		return 0
	}
	nTraces, nSpans, err := db.DeleteTraces(ids)
	if err != nil {
		fmt.Fprintf(stderr, "agentfall prune: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "deleted %d traces (%d spans)\n", nTraces, nSpans)
	return 0
}

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

type repoList []string

func (r *repoList) String() string { return strings.Join(*r, ",") }
func (r *repoList) Set(v string) error {
	if strings.Count(v, "/") != 1 || strings.HasPrefix(v, "/") || strings.HasSuffix(v, "/") {
		return fmt.Errorf("want owner/name, got %q", v)
	}
	*r = append(*r, v)
	return nil
}

const topUsage = `usage:
  agentfall serve [flags]                      run the collector and UI (the default)
  agentfall run [flags] -- <command> [args...] run a command inside a span
  agentfall prune [flags]                      delete traces: --older-than <dur> or --trace <id>

Run "agentfall serve -h", "agentfall run -h" or "agentfall prune -h" for flags.
Installed or linked as "obs", the binary acts as "agentfall run": "obs run ..."
and "obs -- <command>" both work.
`

func main() {
	args := os.Args[1:]
	// Called as "obs" (a symlink), the binary is the run command: "obs run
	// ...", "obs prune ..." and "obs serve" still work, and "obs <flags> --
	// <command>" means "agentfall run".
	asObs := filepath.Base(os.Args[0]) == "obs"
	if len(args) > 0 {
		switch args[0] {
		case "run":
			os.Exit(obsrun.Main(args[1:], os.Environ(), os.Stderr))
		case "prune":
			os.Exit(prune(args[1:], os.Stdout, os.Stderr))
		case "serve":
			args = args[1:]
			asObs = false
		case "help", "-h", "--help":
			fmt.Print(topUsage)
			return
		}
	}
	if asObs {
		if len(args) == 0 { // "obs" alone: no implicit server
			fmt.Fprint(os.Stderr, topUsage)
			os.Exit(2)
		}
		os.Exit(obsrun.Main(args, os.Environ(), os.Stderr))
	}
	serve(args)
}

func serve(args []string) {
	c := config{retain: dayDuration(30 * 24 * time.Hour)}
	fs := flag.NewFlagSet("agentfall serve", flag.ExitOnError)
	fs.StringVar(&c.uiAddr, "addr", "127.0.0.1:8080", "UI and API listen address")
	fs.StringVar(&c.otlpAddr, "otlp-addr", "127.0.0.1:4318", `OTLP/HTTP ingest listen address (":0" lets the OS pick a free port)`)
	fs.Int64Var(&c.queueBytes, "queue-bytes", 64<<20, "bytes of decoded exports that may wait for the writer before ingest answers 503")
	fs.StringVar(&c.dbPath, "db", firstNonEmpty(envvar.Get(os.Getenv, "DB"), "agentfall.db"), "SQLite database file ($AGENTFALL_DB)")
	fs.DurationVar(&c.staleAfter, "stale-after", 2*time.Hour, "show a running span as stale after this long with no update (spans with a heartbeat: 3 missed heartbeats)")
	fs.Var(&c.retain, "retain", "delete traces with no write for this long, e.g. 30d; 0 keeps everything")
	// No env default here: flag prints defaults on -h and on a bad flag.
	fs.StringVar(&c.uiToken, "ui-token", "", "require this token for the UI and API (default $AGENTFALL_UI_TOKEN)")
	fs.StringVar(&c.spoolDir, "spool-dir", ingest.DefaultSpoolDir(), "ingest exports that agentfall run spooled while the collector was down; empty disables")
	fs.Var(&c.repos, "repo", "GitHub owner/name to poll for pull requests (repeatable); polling is off without it")
	fs.StringVar(&c.gh, "gh", "gh", "path to the gh CLI")
	fs.DurationVar(&c.prPoll, "pr-poll", time.Minute, "pull request poll interval")
	fs.IntVar(&c.prLimit, "pr-limit", 100, "PRs per query; the newest and the most recently updated are both read")
	_ = fs.Parse(args)
	if c.uiToken == "" {
		c.uiToken = envvar.Get(os.Getenv, "UI_TOKEN")
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(logger, c); err != nil {
		logger.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger, c config) error {
	db, err := store.OpenSQLite(c.dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	pipeline := ingest.New(db, ingest.Options{
		QueueBytes: c.queueBytes,
		OnWriteError: func(err error, n int) {
			logger.Error("store write", "batch", n, "err", err)
		},
	})
	// Bind both ports before serving so a port conflict fails at startup, and
	// so the real port is known when the OS picked it.
	uiLn, err := net.Listen("tcp", c.uiAddr)
	if err != nil {
		return err
	}
	otlpLn, err := net.Listen("tcp", c.otlpAddr)
	if err != nil {
		uiLn.Close()
		return err
	}
	if n, bad := ingest.FlushSpool(c.spoolDir, ingest.EndpointMatcher(otlpLn.Addr()), pipeline); n+bad > 0 {
		logger.Info("ingested spooled exports", "dir", c.spoolDir, "files", n, "unreadable", bad)
	}

	api := httpapi.New(domain.NewSystemService(version), db, db, web.Assets(), logger,
		httpapi.Options{StaleAfter: c.staleAfter, Token: c.uiToken})
	uiSrv := &http.Server{Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second}
	otlpSrv := &http.Server{Handler: ingest.Handler(pipeline, logger), ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serve := func(name string, srv *http.Server, ln net.Listener) {
		logger.Info("listening", "server", name, "addr", ln.Addr().String())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "server", name, "err", err)
			stop()
		}
	}
	// Retention must not delete a live span before the UI calls it stale.
	if c.retain > 0 && time.Duration(c.retain) < c.staleAfter {
		logger.Warn("-retain is shorter than -stale-after; using -stale-after", "retain", c.retain.String(), "stale_after", c.staleAfter)
		c.retain = dayDuration(c.staleAfter)
	}
	logger.Info("starting", "version", version, "db", c.dbPath, "retain", c.retain.String(), "ui_token", c.uiToken != "")
	go serve("ui", uiSrv, uiLn)
	go serve("otlp", otlpSrv, otlpLn)

	if c.retain > 0 {
		go retainLoop(ctx, db, time.Duration(c.retain), logger)
	}

	pollDone := make(chan struct{})
	if len(c.repos) > 0 {
		p := &github.Poller{Repos: c.repos, Interval: c.prPoll, Limit: c.prLimit, Store: db, Run: github.ExecRunner(c.gh), Log: logger}
		logger.Info("polling pull requests", "repos", c.repos.String(), "every", c.prPoll)
		go func() { defer close(pollDone); p.Start(ctx) }()
	} else {
		close(pollDone)
	}

	<-ctx.Done()
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Order matters: stop taking exports and let in-flight handlers finish,
	// then drain the queue into the store, then stop the poller and reads.
	if err := otlpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("otlp shutdown", "err", err)
	}
	pipeline.Close()
	<-pollDone
	if err := uiSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("ui shutdown", "err", err)
	}
	return nil
}

// retainLoop deletes traces older than retain at start and then hourly.
func retainLoop(ctx context.Context, db *store.SQLite, retain time.Duration, logger *slog.Logger) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if n, err := db.DeleteBefore(time.Now().Add(-retain)); err != nil {
			logger.Error("retention", "err", err)
		} else if n > 0 {
			logger.Info("retention: deleted old spans", "spans", n, "older_than", retain)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
