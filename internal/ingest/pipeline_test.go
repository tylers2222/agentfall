package ingest

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
)

// recorder is a SpanWriter that records what it was given and can be made to
// block, to simulate slow storage.
type recorder struct {
	mu      sync.Mutex
	spans   []domain.Span
	entered chan struct{} // receives once per Append call, if non-nil
	release chan struct{} // Append waits on this, if non-nil
}

func (r *recorder) Append(spans []domain.Span) error {
	if r.entered != nil {
		select { // signal, but never block once nobody is listening
		case r.entered <- struct{}{}:
		default:
		}
	}
	if r.release != nil {
		<-r.release
	}
	r.mu.Lock()
	r.spans = append(r.spans, spans...)
	r.mu.Unlock()
	return nil
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.spans)
}

func batch(n int) []domain.Span { return make([]domain.Span, n) }

func TestCloseDrainsQueuedSpans(t *testing.T) {
	rec := &recorder{}
	p := New(rec, Options{QueueBytes: 1 << 20, MaxBatch: 1000, FlushInterval: time.Hour})
	for range 10 {
		if err := p.Submit(batch(3), 100); err != nil {
			t.Fatal(err)
		}
	}
	p.Close()
	if got := rec.count(); got != 30 {
		t.Fatalf("stored %d spans after Close, want 30", got)
	}
}

// The queue is bounded by bytes, not by request count.
func TestQueueIsBoundedByBytes(t *testing.T) {
	rec := &recorder{entered: make(chan struct{}, 10), release: make(chan struct{})}
	p := New(rec, Options{QueueBytes: 100, MaxBatch: 1, FlushInterval: time.Hour})

	if err := p.Submit(batch(1), 60); err != nil {
		t.Fatal(err)
	}
	<-rec.entered // writer took it and is now stuck inside Append

	if err := p.Submit(batch(1), 60); err != nil { // queue empty: always fits
		t.Fatalf("second submit: %v", err)
	}
	if err := p.Submit(batch(1), 50); !errors.Is(err, ErrQueueFull) { // 60 + 50 > 100
		t.Fatalf("third submit: got %v, want ErrQueueFull", err)
	}
	for range 30 { // many tiny requests still fit in the remaining 40 bytes
		if err := p.Submit(batch(1), 1); err != nil {
			t.Fatalf("tiny submit: %v", err)
		}
	}

	close(rec.release)
	p.Close()
	if got := rec.count(); got != 32 {
		t.Fatalf("stored %d spans, want 32", got)
	}
}

func TestSubmitAfterCloseIsRejected(t *testing.T) {
	p := New(&recorder{}, Options{})
	p.Close()
	if err := p.Submit(batch(1), 1); !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v, want ErrClosed", err)
	}
	p.Close() // idempotent
}

func TestPartialBatchFlushesOnInterval(t *testing.T) {
	rec := &recorder{}
	p := New(rec, Options{MaxBatch: 1000, FlushInterval: 10 * time.Millisecond})
	defer p.Close()
	_ = p.Submit(batch(2), 1)
	deadline := time.Now().Add(2 * time.Second)
	for rec.count() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("partial batch was not flushed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
