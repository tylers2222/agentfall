// Package ingest accepts OTLP trace exports and funnels them through a bounded
// queue into a single writer goroutine.
//
//	HTTP handlers (concurrent) ──Submit──▶ [bounded queue] ──▶ writer goroutine ──▶ SpanWriter
//
// Handlers never touch storage. They decode, sanitize, enqueue, and answer
// straight away, so a sender's latency is decode time, not storage time. The
// queue is bounded by bytes. When it is full, Submit fails fast and the
// handler answers 503, which OTLP exporters treat as "back off and retry".
package ingest

import (
	"errors"
	"sync"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
)

var (
	ErrQueueFull = errors.New("ingest: queue full")
	ErrClosed    = errors.New("ingest: pipeline closed")
)

type Options struct {
	// QueueBytes bounds the decoded size of requests waiting for the writer.
	QueueBytes int64
	// MaxBatch flushes to the store once this many spans are buffered.
	MaxBatch int
	// FlushInterval flushes a partial batch after this long.
	FlushInterval time.Duration
	// OnWriteError is called, from the writer goroutine, when the store
	// reports an error for a batch. The sender already got its 200.
	OnWriteError func(err error, spans int)
}

func (o Options) withDefaults() Options {
	if o.QueueBytes <= 0 {
		o.QueueBytes = 64 << 20
	}
	if o.MaxBatch <= 0 {
		o.MaxBatch = 512
	}
	if o.FlushInterval <= 0 {
		o.FlushInterval = 200 * time.Millisecond
	}
	if o.OnWriteError == nil {
		o.OnWriteError = func(error, int) {}
	}
	return o
}

type item struct {
	spans []domain.Span
	bytes int64
}

type Pipeline struct {
	opts  Options
	out   domain.SpanWriter
	queue chan item
	done  chan struct{}

	mu     sync.Mutex // guards closed, queued, and orders Submit against close(queue)
	closed bool
	queued int64 // bytes in the queue
}

// New starts the writer goroutine. Call Close to drain and stop it.
func New(out domain.SpanWriter, opts Options) *Pipeline {
	opts = opts.withDefaults()
	p := &Pipeline{
		opts: opts,
		out:  out,
		// The byte budget is the real bound; the channel only needs room for
		// many small requests.
		queue: make(chan item, 1<<16),
		done:  make(chan struct{}),
	}
	go p.run()
	return p
}

// Submit enqueues spans without blocking. size is the request's decoded size
// in bytes. It returns ErrQueueFull when the writer is behind, and ErrClosed
// after Close.
func (p *Pipeline) Submit(spans []domain.Span, size int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrClosed
	}
	// An empty queue always takes one request, so a request bigger than the
	// whole budget is not refused forever.
	if p.queued > 0 && p.queued+size > p.opts.QueueBytes {
		return ErrQueueFull
	}
	select {
	case p.queue <- item{spans, size}:
		p.queued += size
		return nil
	default:
		return ErrQueueFull
	}
}

// Close stops accepting spans, writes everything already queued, and returns
// once the writer has finished.
func (p *Pipeline) Close() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.queue)
	}
	p.mu.Unlock()
	<-p.done
}

// run is the single writer. It is the only goroutine that calls p.out.Append.
func (p *Pipeline) run() {
	defer close(p.done)
	ticker := time.NewTicker(p.opts.FlushInterval)
	defer ticker.Stop()

	var buf []domain.Span
	flush := func() {
		if len(buf) > 0 {
			if err := p.out.Append(buf); err != nil {
				p.opts.OnWriteError(err, len(buf))
			}
			buf = nil
		}
	}
	for {
		select {
		case it, ok := <-p.queue:
			if !ok {
				flush()
				return
			}
			p.mu.Lock()
			p.queued -= it.bytes
			p.mu.Unlock()
			buf = append(buf, it.spans...)
			if len(buf) >= p.opts.MaxBatch {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}
