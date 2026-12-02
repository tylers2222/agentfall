// Package obsrun implements `agentfall run`: wrap any command in an OpenTelemetry
// span. The span is exported over OTLP/HTTP JSON when the command starts (no
// end time, so it shows as running), again on every heartbeat while it runs,
// and once more when it exits. The command always runs, whether or not a
// collector is listening; an end export that cannot be delivered is retried
// and then spooled to disk for a later agentfall run or obs serve to deliver.
package obsrun

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
	envvar "github.com/tylers2222/agentfall/internal/env"
	"github.com/tylers2222/agentfall/internal/spool"
)

const usage = `usage: agentfall run [flags] -- <command> [args...]

Runs the command inside a span. The child gets TRACEPARENT pointing at that
span, so anything it starts (including another agentfall run) nests under it.

Flags:
`

// maxAttrsFile bounds how much of $AGENTFALL_ATTRS_FILE is read.
const maxAttrsFile = 16 << 20

// Config is a parsed `agentfall run` invocation.
type Config struct {
	Name, Feature, Kind, PR, Branch string
	SpanID                          string   // optional fixed span id
	Attrs                           []string // k=v
	Links                           [][2]string
	Endpoint                        string // full URL of the /v1/traces endpoint
	Service                         string
	Heartbeat                       time.Duration // 0: no heartbeat
	RetryFor                        time.Duration // how long to retry the end export before spooling
	SpoolDir                        string
	SpoolMax                        int64 // spool size cap in bytes; 0: the default
	Args                            []string
	Debug                           bool
}

// Main parses args (everything after "run") and runs the command. It returns
// the process exit code.
func Main(args []string, env []string, stderr io.Writer) int {
	cfg, err := Parse(args, env, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "agentfall run:", err)
		return 2
	}
	sigs := make(chan os.Signal, 8)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGUSR1, syscall.SIGUSR2)
	defer signal.Stop(sigs)
	return Run(cfg, env, sigs, os.Stdin, os.Stdout, stderr)
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func Parse(args []string, env []string, stderr io.Writer) (Config, error) {
	var c Config
	var attrs, links multi
	fs := flag.NewFlagSet("agentfall run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage); fs.PrintDefaults() }
	fs.StringVar(&c.Name, "name", "", "span name (default: the command's name)")
	fs.StringVar(&c.Feature, "feature", "", "work.feature: groups spans under one feature row")
	fs.StringVar(&c.Kind, "kind", "", "work.kind, e.g. plan, slice, integrate, qa")
	fs.StringVar(&c.PR, "pr", "", `work.pr: PR number, "owner/name#N" or URL`)
	fs.StringVar(&c.Branch, "branch", "", "work.branch: links the span to the PR with this head branch")
	fs.StringVar(&c.SpanID, "span-id", "", "use this span id (16 hex chars) instead of a random one")
	fs.Var(&attrs, "attr", "extra attribute k=v (repeatable)")
	fs.Var(&links, "link", "extra parent: a traceparent, or a 16-hex span id in this trace (repeatable)")
	fs.StringVar(&c.Endpoint, "endpoint", "", "OTLP/HTTP traces URL (default: $OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, $OTEL_EXPORTER_OTLP_ENDPOINT/v1/traces, or http://127.0.0.1:4318/v1/traces)")
	fs.DurationVar(&c.Heartbeat, "heartbeat", envDuration(env, "HEARTBEAT", time.Minute), "re-send the running span this often; the UI marks it stale after 3 missed ($AGENTFALL_HEARTBEAT; 0 disables)")
	fs.DurationVar(&c.RetryFor, "retry-for", envDuration(env, "RETRY_FOR", 30*time.Second), "retry the end export this long before spooling it ($AGENTFALL_RETRY_FOR)")
	fs.StringVar(&c.SpoolDir, "spool-dir", spool.Dir(func(k string) string { return getenv(env, k) }), "where undelivered exports wait ($AGENTFALL_SPOOL_DIR)")
	fs.Var(sizeFlag{&c.SpoolMax}, "spool-max", "cap the spool at this size, e.g. 256M ($AGENTFALL_SPOOL_MAX; default 256M)")
	fs.BoolVar(&c.Debug, "debug", envvar.Get(lookup(env), "DEBUG") != "", "print export errors to stderr ($AGENTFALL_DEBUG)")
	if v := envvar.Get(lookup(env), "SPOOL_MAX"); v != "" {
		if err := (sizeFlag{&c.SpoolMax}).Set(v); err != nil {
			return c, fmt.Errorf("AGENTFALL_SPOOL_MAX: %v", err)
		}
	}
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	c.Attrs = attrs
	c.Args = fs.Args()
	if len(c.Args) == 0 {
		fs.Usage()
		return c, errors.New("no command given")
	}
	for _, a := range c.Attrs {
		if k, _, ok := strings.Cut(a, "="); !ok || strings.TrimSpace(k) == "" {
			return c, fmt.Errorf("--attr %q: want k=v", a)
		}
	}
	if c.SpanID != "" {
		c.SpanID = strings.ToLower(c.SpanID)
		if !validID(c.SpanID, 16) {
			return c, fmt.Errorf("--span-id %q: want 16 hex characters, not all zero", c.SpanID)
		}
	}
	for _, l := range links {
		l = strings.ToLower(strings.TrimSpace(l))
		if trace, span, _, ok := parseTraceparent(l); ok {
			c.Links = append(c.Links, [2]string{trace, span})
		} else if validID(l, 16) {
			c.Links = append(c.Links, [2]string{"", l}) // same trace as this span
		} else {
			return c, fmt.Errorf("--link %q: want a traceparent or a 16-hex span id", l)
		}
	}
	if c.Heartbeat < 0 || (c.Heartbeat > 0 && c.Heartbeat < time.Second) {
		return c, fmt.Errorf("--heartbeat %v: want 0 or at least 1s", c.Heartbeat)
	}
	if c.Endpoint == "" {
		c.Endpoint = endpointFromEnv(env)
	}
	c.Service = getenv(env, "OTEL_SERVICE_NAME") // empty: resource service.name, then "agentfall"
	if c.Name == "" {
		c.Name = filepath.Base(c.Args[0])
	}
	return c, nil
}

// sizeFlag parses a byte count with an optional K, M or G suffix (powers of
// 1024).
type sizeFlag struct{ p *int64 }

func (f sizeFlag) String() string {
	if f.p == nil {
		return "0"
	}
	return strconv.FormatInt(*f.p, 10)
}

func (f sizeFlag) Set(v string) error {
	s := strings.TrimSuffix(strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(v)), "B"), "I")
	mult := int64(1)
	if n := len(s); n > 0 {
		switch s[n-1] {
		case 'K':
			mult = 1 << 10
		case 'M':
			mult = 1 << 20
		case 'G':
			mult = 1 << 30
		}
		if mult > 1 {
			s = s[:n-1]
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return fmt.Errorf("%q: want a size such as 256M", v)
	}
	*f.p = n * mult
	return nil
}

// envDuration reads AGENTFALL_<key> (or OBS_<key>) as a duration.
func envDuration(environ []string, key string, def time.Duration) time.Duration {
	if v := envvar.Get(lookup(environ), key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

func endpointFromEnv(env []string) string {
	if v := getenv(env, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"); v != "" {
		return v
	}
	if v := getenv(env, "OTEL_EXPORTER_OTLP_ENDPOINT"); v != "" {
		return strings.TrimRight(v, "/") + "/v1/traces"
	}
	return "http://127.0.0.1:4318/v1/traces"
}

var traceparentRe = regexp.MustCompile(`^([0-9a-f]{2})-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$`)

// parseTraceparent returns the trace id, parent span id and flags of a W3C
// traceparent, or ok=false if it is missing or invalid.
func parseTraceparent(tp string) (traceID, spanID, flags string, ok bool) {
	m := traceparentRe.FindStringSubmatch(strings.TrimSpace(strings.ToLower(tp)))
	if m == nil || m[1] == "ff" || !validID(m[2], 32) || !validID(m[3], 16) {
		return "", "", "", false
	}
	return m[2], m[3], m[4], true
}

// Run starts the command and returns its exit code. Signals received on sigs
// are forwarded to the child.
func Run(c Config, env []string, sigs <-chan os.Signal, stdin io.Reader, stdout, stderr io.Writer) int {
	traceID, parentID, flags, ok := parseTraceparent(getenv(env, "TRACEPARENT"))
	if !ok {
		traceID, parentID, flags = randomID(16), "", "01"
	}
	spanID := firstNonEmpty(c.SpanID, randomID(8))
	exp := exporter{endpoint: c.Endpoint, service: c.Service, resource: resourceAttrs(env), debug: c.Debug, stderr: stderr}

	sp := span{
		TraceID: traceID, SpanID: spanID, ParentSpanID: parentID, Name: c.Name,
		Start: time.Now(), Attrs: startAttrs(c),
	}
	for _, l := range c.Links {
		sp.Links = append(sp.Links, [2]string{firstNonEmpty(l[0], traceID), l[1]})
	}

	// stop closes on a signal that arrives after the command exits: agentfall run
	// then stops retrying and exits at once, leaving the end span spooled.
	stop, exited := make(chan struct{}), make(chan struct{})

	// Deliver what earlier runs spooled, in the background.
	flushed := make(chan struct{})
	runStart := time.Now()
	go func() { defer close(flushed); exp.flushSpool(c.SpoolDir, runStart, stop) }()

	// Export the start without delaying the command. Each export gets its own
	// copy of the span, because sp changes while it sends.
	started := make(chan struct{})
	first := sp.clone()
	go func() { defer close(started); _ = exp.send(first, time.Second) }()

	childEnv := setenv(env, "TRACEPARENT", "00-"+traceID+"-"+spanID+"-"+flags)
	attrsFile := ""
	if f, err := os.CreateTemp("", "agentfall-attrs-*"); err == nil {
		attrsFile = f.Name()
		f.Close()
		defer os.Remove(attrsFile)
		childEnv = setenv(childEnv, "AGENTFALL_ATTRS_FILE", attrsFile)
		childEnv = setenv(childEnv, "OBS_ATTRS_FILE", attrsFile) // older scripts

	}

	cmd := exec.Command(c.Args[0], c.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env = stdin, stdout, stderr, childEnv

	code, statusErr := 0, ""
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "agentfall run: %v\n", err)
		code, statusErr = 127, err.Error()
		if errors.Is(err, os.ErrPermission) {
			code = 126
		}
	} else {
		sp.Attrs = append(sp.Attrs, intAttr("process.pid", int64(cmd.Process.Pid)))
		done := make(chan struct{})
		go forward(sigs, cmd.Process, isTerminal(stdin), done)
		if c.Heartbeat > 0 {
			go heartbeat(exp, sp.clone(), c.Heartbeat, done)
		}
		err := cmd.Wait()
		close(done)
		code, statusErr = exitStatus(cmd.ProcessState, err)
	}

	sp.End = time.Now()
	sp.Attrs = append(sp.Attrs, intAttr("process.exit.code", int64(code)))
	sp.StatusCode, sp.StatusMsg = 1, ""
	if statusErr != "" {
		sp.StatusCode, sp.StatusMsg = 2, statusErr
	}
	core := len(sp.Attrs) // the attributes agentfall run set; the file's come after
	if attrsFile != "" {
		applyAttrsFile(&sp, attrsFile, stderr)
	}

	go func() {
		select {
		case <-sigs:
			close(stop)
		case <-exited:
		}
	}()
	defer close(exited)
	deadline := time.Now().Add(c.RetryFor)
	c.deliverEnd(exp, sp, core, deadline, stop, started, stderr)
	select { // let the spool flush finish, within what is left of the budget
	case <-flushed:
	case <-stop:
	case <-time.After(time.Until(deadline)):
	}
	return code
}

// deliverEnd records the end span. It spools it first, so a kill at any
// point leaves it on disk, then retries delivery for RetryFor and deletes the
// spooled copy once delivered. If the collector rejects the span for good,
// it is sent once more with only the core attributes.
func (c Config) deliverEnd(exp exporter, sp span, core int, deadline time.Time, stop, started <-chan struct{}, stderr io.Writer) {
	body, err := exp.body(sp)
	if err != nil {
		fmt.Fprintf(stderr, "agentfall run: span %s: %v\n", sp.SpanID, err)
		return
	}
	path, serr := spool.Write(c.SpoolDir, exp.endpoint, body, c.SpoolMax)
	select { // keep the end export after the start export
	case <-started:
	case <-stop:
	}
	err = exp.sendUntil(body, deadline, stop)
	if errors.Is(err, errPermanent) {
		// Most likely an attribute from AGENTFALL_ATTRS_FILE. Keep the end, the
		// status and the attributes agentfall run set itself.
		fmt.Fprintf(stderr, "agentfall run: span %s rejected (%v); sending it without the extra attributes\n", sp.SpanID, err)
		slim := sp.clone()
		slim.Attrs = append(slim.Attrs[:core:core], strAttr("agentfall.attrs.dropped", err.Error()))
		if body, err = exp.body(slim); err == nil {
			err = exp.postStop(body, 2*time.Second, stop)
			exp.debugf(err)
		}
		if err != nil && path != "" {
			spool.MarkBad(path)
			path = ""
		}
	}
	switch {
	case err == nil:
		if path != "" {
			_ = os.Remove(path)
		}
	case serr != nil:
		fmt.Fprintf(stderr, "agentfall run: span %s not delivered (%v) and not spooled: %v\n", sp.SpanID, err, serr)
	case path == "":
		fmt.Fprintf(stderr, "agentfall run: span %s not delivered: %v\n", sp.SpanID, err)
	case c.Debug:
		fmt.Fprintf(stderr, "agentfall run: span %s spooled to %s: %v\n", sp.SpanID, path, err)
	}
}

// heartbeat re-sends the running span until done, so a lost start export
// heals and the UI can tell a live run from a dead one.
func heartbeat(exp exporter, sp span, every time.Duration, done <-chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			_ = exp.send(sp, 2*time.Second)
		}
	}
}

// forward relays signals to the child until it exits. When agentfall run's stdin is
// a terminal, keyboard signals (Ctrl-C, Ctrl-\) already reach the child
// through its process group, so they are not sent a second time.
func forward(sigs <-chan os.Signal, p *os.Process, tty bool, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case s := <-sigs:
			if tty && (s == syscall.SIGINT || s == syscall.SIGQUIT) {
				continue
			}
			_ = p.Signal(s)
		}
	}
}

// isTerminal is a real isatty: /dev/null is a character device too, so the
// file mode is not enough.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && isatty(f.Fd())
}

// exitStatus maps a finished child to a shell-style exit code and, for a
// failure, a status message.
func exitStatus(ps *os.ProcessState, err error) (int, string) {
	if ps == nil {
		return 1, fmt.Sprint(err)
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()), "signal: " + ws.Signal().String()
	}
	if code := ps.ExitCode(); code != 0 {
		return code, fmt.Sprintf("exit status %d", code)
	}
	return 0, ""
}

func startAttrs(c Config) []attr {
	var as []attr
	add := func(k, v string) {
		if v != "" {
			as = append(as, strAttr(k, v))
		}
	}
	add("work.feature", c.Feature)
	add("work.kind", c.Kind)
	add("work.pr", c.PR)
	add("work.branch", c.Branch)
	add("process.executable.name", filepath.Base(c.Args[0]))
	if c.Heartbeat > 0 {
		as = append(as, intAttr(domain.AttrHeartbeat, int64((c.Heartbeat+time.Second-1)/time.Second)))
	}
	for _, kv := range c.Attrs {
		k, v, _ := strings.Cut(kv, "=")
		as = setAttr(as, strings.TrimSpace(k), v)
	}
	return as
}

// applyAttrsFile reads k=v lines the child appended to $AGENTFALL_ATTRS_FILE. Later
// lines win. "status=ok" or "status=error[:message]" overrides the exit-code
// status. Lines of any length are read; the file is read up to 16 MiB.
func applyAttrsFile(sp *span, path string, stderr io.Writer) {
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintf(stderr, "agentfall run: AGENTFALL_ATTRS_FILE: %v\n", err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAttrsFile+1))
	if err != nil {
		fmt.Fprintf(stderr, "agentfall run: AGENTFALL_ATTRS_FILE: %v\n", err)
	}
	if len(data) > maxAttrsFile {
		fmt.Fprintf(stderr, "agentfall run: AGENTFALL_ATTRS_FILE is over %d bytes; the rest is ignored\n", maxAttrsFile)
		data = data[:maxAttrsFile]
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k == "status" {
			state, msg, _ := strings.Cut(v, ":")
			switch strings.TrimSpace(state) {
			case "ok":
				sp.StatusCode, sp.StatusMsg = 1, ""
			case "error":
				sp.StatusCode, sp.StatusMsg = 2, firstNonEmpty(strings.TrimSpace(msg), "error")
			}
			continue
		}
		sp.Attrs = setAttr(sp.Attrs, k, v)
	}
}

// resourceAttrs parses OTEL_RESOURCE_ATTRIBUTES (k=v,k=v, values URL-encoded).
func resourceAttrs(env []string) []attr {
	var as []attr
	for _, kv := range strings.Split(getenv(env, "OTEL_RESOURCE_ATTRIBUTES"), ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(k) == "" {
			continue
		}
		if u, err := url.PathUnescape(strings.TrimSpace(v)); err == nil {
			v = u
		}
		as = setAttr(as, strings.TrimSpace(k), v)
	}
	return as
}

func lookup(environ []string) func(string) string {
	return func(k string) string { return getenv(environ, k) }
}

func getenv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

func setenv(env []string, key, val string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); k != key {
			out = append(out, kv)
		}
	}
	return append(out, key+"="+val)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
