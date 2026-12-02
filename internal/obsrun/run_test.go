package obsrun

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// collector records every exported span.
type collector struct {
	mu    sync.Mutex
	spans []map[string]any
	srv   *httptest.Server
}

func newCollector(t *testing.T) *collector {
	c := &collector{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ResourceSpans []struct {
				Resource   struct{ Attributes []map[string]any }
				ScopeSpans []struct{ Spans []map[string]any }
			}
		}
		if r.URL.Path != "/v1/traces" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad request", 400)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		c.mu.Lock()
		for _, rs := range req.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				for _, s := range ss.Spans {
					s["_resource"] = rs.Resource.Attributes
					c.spans = append(c.spans, s)
				}
			}
		}
		c.mu.Unlock()
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *collector) got() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]any(nil), c.spans...)
}

func attrs(s map[string]any) map[string]string {
	out := map[string]string{}
	list, _ := s["attributes"].([]any)
	for _, a := range list {
		m := a.(map[string]any)
		v := m["value"].(map[string]any)
		for _, k := range []string{"stringValue", "intValue"} {
			if x, ok := v[k].(string); ok {
				out[m["key"].(string)] = x
			}
		}
	}
	return out
}

// testEnv isolates the spool and keeps retries short.
func testEnv(t *testing.T, endpoint string, extra ...string) []string {
	return append([]string{"PATH=" + os.Getenv("PATH"), "OTEL_EXPORTER_OTLP_ENDPOINT=" + endpoint,
		"AGENTFALL_SPOOL_DIR=" + t.TempDir(), "AGENTFALL_RETRY_FOR=1s"}, extra...)
}

func run(t *testing.T, env []string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cfg, err := Parse(args, env, io.Discard)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var out, errb bytes.Buffer
	code = Run(cfg, env, make(chan os.Signal), strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestStartAndEndExportsAndTraceparent(t *testing.T) {
	c := newCollector(t)
	env := testEnv(t, c.srv.URL, "OTEL_SERVICE_NAME=my-agents")
	code, out, _ := run(t, env, "--feature", "home", "--kind", "slice", "--pr", "12", "--name", "slice 1",
		"--attr", "team=a", "--", "sh", "-c", `echo "$TRACEPARENT"`)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	spans := c.got()
	if len(spans) != 2 {
		t.Fatalf("got %d exports, want start + end", len(spans))
	}
	start, end := spans[0], spans[1]
	if _, has := start["endTimeUnixNano"]; has {
		t.Error("start export must have no end time")
	}
	if start["spanId"] != end["spanId"] || end["endTimeUnixNano"] == nil {
		t.Fatalf("start %v / end %v", start["spanId"], end)
	}
	if _, has := start["parentSpanId"]; has {
		t.Error("no inherited TRACEPARENT: span should be a root")
	}
	want := "00-" + start["traceId"].(string) + "-" + start["spanId"].(string) + "-01"
	if strings.TrimSpace(out) != want {
		t.Errorf("child TRACEPARENT %q, want %q", strings.TrimSpace(out), want)
	}
	a := attrs(end)
	if a["work.feature"] != "home" || a["work.kind"] != "slice" || a["work.pr"] != "12" || a["team"] != "a" || a["process.exit.code"] != "0" {
		t.Errorf("attrs %v", a)
	}
	if end["name"] != "slice 1" || end["status"].(map[string]any)["code"] != float64(1) {
		t.Errorf("name/status: %v %v", end["name"], end["status"])
	}
	if res := end["_resource"].([]map[string]any); res[0]["value"].(map[string]any)["stringValue"] != "my-agents" {
		t.Errorf("service.name: %v", res)
	}
}

func TestInheritsParentAndFixedSpanID(t *testing.T) {
	c := newCollector(t)
	const trace, parent = "0af7651916cd43dd8448eb211c80319c", "b7ad6b7169203331"
	env := testEnv(t, "http://unused", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT="+c.srv.URL+"/v1/traces",
		"TRACEPARENT=00-"+trace+"-"+parent+"-01")
	_, out, _ := run(t, env, "--span-id", "00F067AA0BA902B7", "sh", "-c", `echo "$TRACEPARENT"`)
	s := c.got()[1]
	if s["traceId"] != trace || s["parentSpanId"] != parent || s["spanId"] != "00f067aa0ba902b7" {
		t.Fatalf("ids: %v %v %v", s["traceId"], s["parentSpanId"], s["spanId"])
	}
	if strings.TrimSpace(out) != "00-"+trace+"-00f067aa0ba902b7-01" {
		t.Errorf("child TRACEPARENT %q", out)
	}
}

func TestInvalidInput(t *testing.T) {
	for _, args := range [][]string{
		{"--span-id", "0000000000000000", "true"},
		{"--span-id", "xyz", "true"},
		{"--attr", "novalue", "true"},
		{"--name", "x"}, // no command
	} {
		if _, err := Parse(args, nil, io.Discard); err == nil {
			t.Errorf("%v: want an error", args)
		}
	}
	// An invalid inherited TRACEPARENT starts a new trace instead of failing.
	c := newCollector(t)
	env := testEnv(t, c.srv.URL, "TRACEPARENT=garbage")
	if code, _, _ := run(t, env, "true"); code != 0 || len(c.got()[0]["traceId"].(string)) != 32 {
		t.Fatalf("code %d spans %v", code, c.got())
	}
}

func TestExitCodeAndAttrsFile(t *testing.T) {
	c := newCollector(t)
	env := testEnv(t, c.srv.URL)

	code, _, _ := run(t, env, "sh", "-c", "exit 3")
	end := c.got()[1]
	if code != 3 || attrs(end)["process.exit.code"] != "3" || end["status"].(map[string]any)["message"] != "exit status 3" {
		t.Fatalf("code %d end %v", code, end)
	}

	// The child reports its real outcome: exit 0, but the work failed.
	code, _, _ = run(t, env, "sh", "-c",
		`printf 'work.pr=14\nstatus=error:ci says failed\n# comment\nbad line\n=x\n' >> "$AGENTFALL_ATTRS_FILE"`)
	end = c.got()[3]
	st := end["status"].(map[string]any)
	if code != 0 || st["code"] != float64(2) || st["message"] != "ci says failed" || attrs(end)["work.pr"] != "14" {
		t.Fatalf("code %d status %v attrs %v", code, st, attrs(end))
	}

	// And the reverse: a non-zero exit the child marks ok.
	code, _, _ = run(t, env, "sh", "-c", `echo status=ok >> "$AGENTFALL_ATTRS_FILE"; exit 1`)
	if st := c.got()[5]["status"].(map[string]any); code != 1 || st["code"] != float64(1) {
		t.Fatalf("code %d status %v", code, st)
	}
}

func TestRunsWithoutCollectorAndSpools(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	// Port 1 refuses connections; 192.0.2.1 (TEST-NET) never answers.
	for _, ep := range []string{"http://127.0.0.1:1", "http://192.0.2.1:4318"} {
		spoolDir := t.TempDir()
		env := testEnv(t, ep, "AGENTFALL_SPOOL_DIR="+spoolDir)
		os.Remove(marker)
		began := time.Now()
		code, _, stderr := run(t, env, "sh", "-c", "touch "+marker+"; exit 7")
		if _, err := os.Stat(marker); err != nil || code != 7 || stderr != "" {
			t.Fatalf("%s: code %d stderr %q ran=%v", ep, code, stderr, err == nil)
		}
		// The retry budget (1s here) bounds the delay at exit.
		if d := time.Since(began); d > 4*time.Second {
			t.Errorf("%s: took %v", ep, d)
		}
		if files, _ := filepath.Glob(filepath.Join(spoolDir, "*.json")); len(files) != 1 {
			t.Errorf("%s: want the end export spooled, got %v", ep, files)
		}
	}
}

// A: the collector is down while a run ends, then comes back. The next obs
// run delivers the spooled end export.
func TestSpoolIsFlushedByTheNextRun(t *testing.T) {
	c := newCollector(t)
	var down atomic.Bool
	down.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		c.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	spoolDir := t.TempDir()
	env := testEnv(t, srv.URL, "AGENTFALL_SPOOL_DIR="+spoolDir)
	code, _, _ := run(t, env, "--name", "lost end", "true")
	// R3-2: an export spooled for another collector is not sent here.
	other, _, _ := run(t, testEnv(t, "http://127.0.0.1:1", "AGENTFALL_SPOOL_DIR="+spoolDir), "--name", "other collector", "true")
	if files, _ := filepath.Glob(filepath.Join(spoolDir, "*.json")); code != 0 || other != 0 || len(files) != 2 {
		t.Fatalf("not spooled: %v", files)
	}

	down.Store(false)
	run(t, env, "--name", "next", "true")
	names := map[string]bool{}
	for _, s := range c.got() {
		if s["endTimeUnixNano"] != nil {
			names[s["name"].(string)] = true
		}
	}
	if !names["lost end"] || !names["next"] || names["other collector"] {
		t.Fatalf("delivered ends: %v", names)
	}
	if files, _ := filepath.Glob(filepath.Join(spoolDir, "*.json")); len(files) != 1 {
		t.Fatalf("want only the other collector's export left: %v", files)
	}
}

// A: transient failures at exit are retried, not spooled.
func TestEndExportIsRetried(t *testing.T) {
	c := newCollector(t)
	var mu sync.Mutex
	fails := 0
	flaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		isEnd := bytes.Contains(body, []byte("endTimeUnixNano"))
		fail := isEnd && fails < 2
		if fail {
			fails++
		}
		mu.Unlock()
		if fail {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		req, _ := http.NewRequest(http.MethodPost, c.srv.URL+"/v1/traces", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}))
	defer flaky.Close()
	spoolDir := t.TempDir()
	run(t, testEnv(t, flaky.URL, "AGENTFALL_SPOOL_DIR="+spoolDir, "AGENTFALL_RETRY_FOR=10s"), "true")
	got := c.got()
	if len(got) != 2 || got[1]["endTimeUnixNano"] == nil || fails != 2 {
		t.Fatalf("exports %d, fails %d", len(got), fails)
	}
	if files, _ := filepath.Glob(filepath.Join(spoolDir, "*.json")); len(files) != 0 {
		t.Fatalf("delivered after retries, so nothing should be spooled: %v", files)
	}
}

// 6: the running span is re-sent as a heartbeat, carrying its interval.
func TestHeartbeat(t *testing.T) {
	c := newCollector(t)
	run(t, testEnv(t, c.srv.URL, "AGENTFALL_HEARTBEAT=1s"), "sh", "-c", "sleep 2.4")
	running := 0
	for _, s := range c.got() {
		if s["endTimeUnixNano"] == nil {
			running++
			if attrs(s)["agentfall.heartbeat.interval"] != "1" {
				t.Errorf("heartbeat interval attr: %v", attrs(s))
			}
		}
	}
	if running < 3 { // start + 2 heartbeats
		t.Fatalf("running exports %d, want >= 3", running)
	}
	if _, err := Parse([]string{"--heartbeat", "10ms", "true"}, nil, io.Discard); err == nil {
		t.Error("sub-second heartbeat should be rejected")
	}
}

// 10: a huge line in AGENTFALL_ATTRS_FILE does not hide the lines after it.
func TestAttrsFileLongLine(t *testing.T) {
	c := newCollector(t)
	_, _, stderr := run(t, testEnv(t, c.srv.URL), "sh", "-c",
		`{ printf 'big='; head -c 200000 /dev/zero | tr '\0' x; printf '\nstatus=error:after the big line\n'; } >> "$AGENTFALL_ATTRS_FILE"`)
	end := c.got()[1]
	// Values are cut to 8 KiB before sending, so the export stays small.
	if st := end["status"].(map[string]any); st["message"] != "after the big line" || len(attrs(end)["big"]) != maxValueBytes ||
		!strings.HasSuffix(attrs(end)["big"], "…") || stderr != "" {
		t.Fatalf("status %v big %d stderr %q", st, len(attrs(end)["big"]), stderr)
	}
}

// 13: --link adds extra parents as span links.
func TestLinks(t *testing.T) {
	c := newCollector(t)
	const trace = "0af7651916cd43dd8448eb211c80319c"
	run(t, testEnv(t, c.srv.URL, "TRACEPARENT=00-"+trace+"-b7ad6b7169203331-01"),
		"--link", "00f067aa0ba902b7", "--link", "00-11111111111111111111111111111111-2222222222222222-01", "true")
	links, _ := c.got()[1]["links"].([]any)
	if len(links) != 2 {
		t.Fatalf("links %v", c.got()[1]["links"])
	}
	l0, l1 := links[0].(map[string]any), links[1].(map[string]any)
	if l0["traceId"] != trace || l0["spanId"] != "00f067aa0ba902b7" || l1["traceId"] != "11111111111111111111111111111111" {
		t.Fatalf("links %v %v", l0, l1)
	}
	if _, err := Parse([]string{"--link", "nope", "true"}, nil, io.Discard); err == nil {
		t.Error("bad --link should be rejected")
	}
}

// 2: /dev/null is a character device but not a terminal, so SIGINT must be
// forwarded when stdin is /dev/null (headless runs).
func TestSIGINTForwardedWithDevNullStdin(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if isTerminal(null) {
		t.Fatal("/dev/null reported as a terminal")
	}
	c := newCollector(t)
	env := testEnv(t, c.srv.URL)
	cfg, _ := Parse([]string{"sh", "-c", `trap 'exit 43' INT; while :; do sleep 0.05; done`}, env, io.Discard)
	sigs := make(chan os.Signal, 1)
	result := make(chan int)
	go func() { result <- Run(cfg, env, sigs, null, io.Discard, io.Discard) }()
	time.Sleep(300 * time.Millisecond)
	sigs <- syscall.SIGINT
	select {
	case code := <-result:
		if code != 43 {
			t.Fatalf("exit %d, want 43", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SIGINT was not forwarded")
	}
}

func TestCommandNotFound(t *testing.T) {
	c := newCollector(t)
	env := testEnv(t, c.srv.URL)
	code, _, stderr := run(t, env, "definitely-not-a-command-xyz")
	if code != 127 || !strings.Contains(stderr, "not found") || c.got()[1]["status"].(map[string]any)["code"] != float64(2) {
		t.Fatalf("code %d stderr %q", code, stderr)
	}
}

func TestForwardsSignals(t *testing.T) {
	c := newCollector(t)
	env := testEnv(t, c.srv.URL)
	cfg, _ := Parse([]string{"sh", "-c", `trap 'exit 42' TERM; while :; do sleep 0.05; done`}, env, io.Discard)
	sigs := make(chan os.Signal, 1)
	result := make(chan int)
	go func() { result <- Run(cfg, env, sigs, strings.NewReader(""), io.Discard, io.Discard) }()

	// Wait for the child to start (the start export carries no pid; the
	// child needs a moment to install its trap).
	time.Sleep(300 * time.Millisecond)
	sigs <- syscall.SIGTERM
	select {
	case code := <-result:
		if code != 42 {
			t.Fatalf("exit %d, want 42 from the child's TERM trap", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child did not get SIGTERM")
	}

	// A child killed by a signal exits 128+n, like a shell.
	cfg, _ = Parse([]string{"sh", "-c", `kill -KILL $$`}, env, io.Discard)
	if code := Run(cfg, env, make(chan os.Signal), strings.NewReader(""), io.Discard, io.Discard); code != 137 {
		t.Fatalf("killed child: exit %d, want 137", code)
	}
}

// R2-1: with the collector down, the end span is on disk before the first
// retry, and a signal ends the retrying at once.
func TestEndSpooledFirstAndSignalStopsRetry(t *testing.T) {
	spoolDir := t.TempDir()
	env := testEnv(t, "http://127.0.0.1:1", "AGENTFALL_SPOOL_DIR="+spoolDir, "AGENTFALL_RETRY_FOR=30s")
	cfg, err := Parse([]string{"true"}, env, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	sigs := make(chan os.Signal, 1)
	done := make(chan int)
	go func() { done <- Run(cfg, env, sigs, strings.NewReader(""), io.Discard, io.Discard) }()
	var files []string
	for range 100 { // spooled while still retrying: a SIGKILL now loses nothing
		if files, _ = filepath.Glob(filepath.Join(spoolDir, "*.json")); len(files) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(files) != 1 {
		t.Fatalf("not spooled during the retry window: %v", files)
	}
	began := time.Now()
	sigs <- syscall.SIGTERM
	select {
	case code := <-done:
		if code != 0 || time.Since(began) > time.Second {
			t.Fatalf("code %d after %v", code, time.Since(began))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM did not stop the retry")
	}
	if files, _ := filepath.Glob(filepath.Join(spoolDir, "*.json")); len(files) != 1 {
		t.Fatalf("spooled copy lost: %v", files)
	}
}

// R2-1: once delivered, the spooled copy is deleted.
func TestSpoolCopyDeletedOnDelivery(t *testing.T) {
	c := newCollector(t)
	spoolDir := t.TempDir()
	run(t, testEnv(t, c.srv.URL, "AGENTFALL_SPOOL_DIR="+spoolDir), "true")
	if left, _ := os.ReadDir(spoolDir); len(c.got()) != 2 || len(left) != 0 {
		t.Fatalf("got %d spans, spool %v", len(c.got()), left)
	}
}

// R2-4: a 4xx on the end export still records the end, without the
// attributes from AGENTFALL_ATTRS_FILE, and leaves nothing in the spool.
func TestRejectedEndIsResentWithCoreAttrs(t *testing.T) {
	c := newCollector(t)
	var rejected int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte("poison")) {
			mu.Lock()
			rejected++
			mu.Unlock()
			http.Error(w, "too big", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		c.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	spoolDir := t.TempDir()
	code, _, _ := run(t, testEnv(t, srv.URL, "AGENTFALL_SPOOL_DIR="+spoolDir), "--feature", "home", "sh", "-c",
		`echo "x=poison" >> "$AGENTFALL_ATTRS_FILE"; echo "status=error:bad ci" >> "$AGENTFALL_ATTRS_FILE"; exit 3`)
	var end map[string]any
	for _, s := range c.got() {
		if s["endTimeUnixNano"] != nil {
			end = s
		}
	}
	if end == nil || rejected != 1 || code != 3 {
		t.Fatalf("end %v rejected %d code %d", end, rejected, code)
	}
	a := attrs(end)
	if a["x"] != "" || a["work.feature"] != "home" || a["process.exit.code"] != "3" || a["agentfall.attrs.dropped"] == "" ||
		end["status"].(map[string]any)["message"] != "bad ci" {
		t.Errorf("end attrs %v status %v", a, end["status"])
	}
	if left, _ := os.ReadDir(spoolDir); len(left) != 0 {
		t.Errorf("spool %v", left)
	}
}

// R2-3/4: hundreds of attributes are capped client-side, keeping work.*.
func TestManyAttrsKeepWorkAttrs(t *testing.T) {
	c := newCollector(t)
	run(t, testEnv(t, c.srv.URL), "--feature", "home", "sh", "-c",
		`i=0; while [ $i -lt 300 ]; do echo "a$i=v" >> "$AGENTFALL_ATTRS_FILE"; i=$((i+1)); done; echo "work.pr=12" >> "$AGENTFALL_ATTRS_FILE"`)
	end := c.got()[1]
	a := attrs(end)
	if len(end["attributes"].([]any)) != maxAttrs || a["work.feature"] != "home" || a["work.pr"] != "12" || a["process.exit.code"] != "0" {
		t.Fatalf("%d attrs: feature %q pr %q", len(end["attributes"].([]any)), a["work.feature"], a["work.pr"])
	}
}

func TestSizeFlag(t *testing.T) {
	for in, want := range map[string]int64{"256M": 256 << 20, "1GiB": 1 << 30, "10k": 10 << 10, "4096": 4096} {
		var n int64
		if err := (sizeFlag{&n}).Set(in); err != nil || n != want {
			t.Errorf("%s: %d %v", in, n, err)
		}
	}
	if err := (sizeFlag{new(int64)}).Set("lots"); err == nil {
		t.Error("want an error")
	}
}
