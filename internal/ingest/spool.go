package ingest

import (
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/tylers2222/agentfall/internal/spool"
)

// DefaultSpoolDir is the spool agentfall run writes to, for this process's user.
func DefaultSpoolDir() string { return spool.Dir(os.Getenv) }

// FlushSpool ingests every spooled OTLP/JSON export in dir that was meant
// for this collector (mine reports whether an endpoint URL is), straight into
// the pipeline, and deletes each file once queued. Exports for other
// collectors are left alone. It returns how many files were ingested and how
// many were unreadable (those are moved aside as *.bad).
// EndpointMatcher reports whether an OTLP traces URL points at a collector
// listening on addr: same port, and a loopback host, the listen host, or (for
// a wildcard listen address) one of this machine's addresses or its name.
func EndpointMatcher(addr net.Addr) func(string) bool {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		return func(string) bool { return false }
	}
	hostname, _ := os.Hostname()
	return func(endpoint string) bool {
		u, err := url.Parse(endpoint)
		if err != nil || u.Hostname() == "" {
			return false
		}
		port := u.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
		}
		if port != strconv.Itoa(tcp.Port) {
			return false
		}
		host := u.Hostname()
		if strings.EqualFold(host, "localhost") {
			return tcp.IP.IsLoopback() || tcp.IP.IsUnspecified()
		}
		ip := net.ParseIP(host)
		switch {
		case ip != nil && ip.Equal(tcp.IP):
			return true
		case !tcp.IP.IsUnspecified():
			return false
		case ip == nil:
			return strings.EqualFold(host, hostname)
		case ip.IsLoopback():
			return true
		}
		addrs, _ := net.InterfaceAddrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return true
			}
		}
		return false
	}
}

func FlushSpool(dir string, mine func(endpoint string) bool, p *Pipeline) (ingested, bad int) {
	if dir == "" {
		return 0, 0
	}
	for _, name := range spool.Files(dir) {
		endpoint, body, err := spool.Read(name)
		if err != nil {
			continue
		}
		if endpoint != "" && !mine(endpoint) {
			continue
		}
		spans, err := decodeJSON(body)
		if err != nil {
			bad++
			spool.MarkBad(name)
			continue
		}
		spans, _, _ = sanitize(spans)
		if len(spans) > 0 {
			if err := p.Submit(spans, int64(len(body))); err != nil {
				return ingested, bad // queue full: leave the rest for next time
			}
		}
		_ = os.Remove(name)
		ingested++
	}
	return ingested, bad
}
