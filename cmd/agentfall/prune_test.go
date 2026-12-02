package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
	"github.com/tylers2222/agentfall/internal/store"
)

func TestPrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, id := range []string{"b0000000" + strings.Repeat("1", 24), "b0000000" + strings.Repeat("2", 24), strings.Repeat("c", 32)} {
		if err := db.Append([]domain.Span{{TraceID: id, SpanID: "0000000000000001", Name: "x", Start: now, End: now}}); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	run := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := prune(append([]string{"-db", path}, args...), &out, &errb)
		return code, out.String() + errb.String()
	}
	if code, out := run("--trace", "b0000000*", "--dry-run"); code != 0 || !strings.Contains(out, "would delete 2 traces") {
		t.Fatalf("dry run: %d %q", code, out)
	}
	if code, out := run("--trace", "b0000000*"); code != 0 || !strings.Contains(out, "deleted 2 traces (2 spans)") {
		t.Fatalf("prefix: %d %q", code, out)
	}
	if code, out := run("--older-than", "1h"); code != 0 || !strings.Contains(out, "deleted 0 traces") {
		t.Fatalf("older-than keeps fresh: %d %q", code, out)
	}
	if code, out := run("--trace", strings.Repeat("c", 32)); code != 0 || !strings.Contains(out, "deleted 1 traces") {
		t.Fatalf("exact: %d %q", code, out)
	}
	for _, bad := range [][]string{{}, {"--trace", "xyz"}, {"--trace", "abc"}, {"--trace", "*"}} {
		if code, _ := run(bad...); code != 2 {
			t.Errorf("%v: want exit 2, got %d", bad, code)
		}
	}
	if code := prune([]string{"-db", filepath.Join(t.TempDir(), "missing.db"), "--older-than", "1d"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 1 {
		t.Errorf("missing db: %d", code)
	}
}
