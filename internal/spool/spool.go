package spool

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tylers2222/agentfall/internal/env"
)

const (
	MaxFiles        = 10000
	DefaultMaxBytes = 256 << 20
	staleTemp       = 10 * time.Minute
)

var ErrFull = errors.New("spool: export is larger than the spool cap")

func Dir(getenv func(string) string) string {
	if d := env.Get(getenv, "SPOOL_DIR"); d != "" {
		return d
	}
	if d := getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "agentfall", "spool")
	}
	home := getenv("HOME")
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return ""
		}
	}
	return filepath.Join(home, ".local", "state", "agentfall", "spool")
}

const header = "#agentfall-spool endpoint="

const oldHeader = "#obs-spool endpoint="

func Write(dir, endpoint string, body []byte, maxBytes int64) (string, error) {
	if dir == "" {
		return "", errors.New("spool: no directory")
	}
	if strings.ContainsAny(endpoint, "\r\n") {
		return "", errors.New("spool: bad endpoint")
	}
	body = append([]byte(header+endpoint+"\n"), body...)
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if int64(len(body)) > maxBytes {
		return "", ErrFull
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	prune(dir, int64(len(body)), maxBytes)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	name := filepath.Join(dir, fmt.Sprintf("%020d-%s.json", time.Now().UnixNano(), hex.EncodeToString(b)))
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	if err := os.Rename(tmp.Name(), name); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return name, nil
}

func Read(name string) (endpoint string, body []byte, err error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return "", nil, err
	}
	rest, ok := bytes.CutPrefix(b, []byte(header))
	if !ok {
		rest, ok = bytes.CutPrefix(b, []byte(oldHeader))
	}
	if ok {
		line, body, found := bytes.Cut(rest, []byte("\n"))
		if !found {
			return "", nil, errors.New("spool: truncated header")
		}
		return string(line), body, nil
	}
	return "", b, nil
}

func MarkBad(name string) {
	_ = os.Rename(name, strings.TrimSuffix(name, ".json")+".bad")
}

type entry struct {
	path string
	size int64
}

func prune(dir string, incoming, maxBytes int64) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var bad, exports []entry
	var total int64
	for _, de := range des {
		info, err := de.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		p := filepath.Join(dir, de.Name())
		switch name := de.Name(); {
		case strings.HasPrefix(name, ".tmp-"):
			if time.Since(info.ModTime()) > staleTemp {
				_ = os.Remove(p)
				continue
			}
		case strings.HasSuffix(name, ".bad"):
			bad = append(bad, entry{p, info.Size()})
		case strings.HasSuffix(name, ".json"):
			exports = append(exports, entry{p, info.Size()})
		default:
			continue
		}
		total += info.Size()
	}
	sort.Slice(bad, func(i, j int) bool { return bad[i].path < bad[j].path })
	sort.Slice(exports, func(i, j int) bool { return exports[i].path < exports[j].path })
	for _, list := range []*[]entry{&bad, &exports} {
		for len(*list) > 0 && (total+incoming > maxBytes || len(bad)+len(exports)+1 > MaxFiles) {
			e := (*list)[0]
			*list = (*list)[1:]
			if os.Remove(e.path) == nil {
				total -= e.size
			}
		}
	}
}

func Files(dir string) []string {
	if dir == "" {
		return nil
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(names)
	return names
}
