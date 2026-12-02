package spool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sizeOf(t *testing.T, dir string) (total int64, names []string) {
	t.Helper()
	des, _ := os.ReadDir(dir)
	for _, de := range des {
		info, _ := de.Info()
		total += info.Size()
		names = append(names, de.Name())
	}
	return total, names
}

// R2-6: the byte cap counts .json, .bad and temp files, prunes .bad first,
// then the oldest exports, and removes stale temp files.
func TestWritePrunesToByteCap(t *testing.T) {
	dir := t.TempDir()
	body := []byte(strings.Repeat("x", 100))
	first, _ := Write(dir, "http://c/v1/traces", body, 1000)
	for range 3 {
		if _, err := Write(dir, "http://c/v1/traces", body, 1000); err != nil {
			t.Fatal(err)
		}
	}
	MarkBad(first)
	stale := filepath.Join(dir, ".tmp-dead")
	_ = os.WriteFile(stale, make([]byte, 300), 0o600)
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(stale, old, old)
	fresh := filepath.Join(dir, ".tmp-live")
	_ = os.WriteFile(fresh, make([]byte, 100), 0o600)

	var last string
	for range 10 {
		var err error
		if last, err = Write(dir, "http://c/v1/traces", body, 1000); err != nil {
			t.Fatal(err)
		}
	}
	total, names := sizeOf(t, dir)
	if total > 1000 {
		t.Fatalf("spool is %d bytes: %v", total, names)
	}
	for _, n := range names {
		if strings.HasSuffix(n, ".bad") || n == ".tmp-dead" {
			t.Errorf("%s should have been pruned first", n)
		}
	}
	files := Files(dir)
	if len(files) != 900/(100+len(header+"http://c/v1/traces\n")) || files[len(files)-1] != last { // what fits beside the 100-byte live temp file
		t.Fatalf("kept %d exports, newest %v", len(files), files)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a temp file still being written must be kept")
	}
	if _, err := Write(dir, "", make([]byte, 1001), 1000); err != ErrFull {
		t.Errorf("oversized export: %v", err)
	}
}

// Files spooled by earlier versions (header "#obs-spool") still read.
func TestReadsOldHeader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(p, []byte("#obs-spool endpoint=http://h:4318/v1/traces\n{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	ep, body, err := Read(p)
	if err != nil || ep != "http://h:4318/v1/traces" || string(body) != "{}" {
		t.Fatalf("%q %q %v", ep, body, err)
	}
}
