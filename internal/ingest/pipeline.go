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
	QueueBytes    int64
	MaxBatch      int
	FlushInterval time.Duration
	OnWriteError  func(err error, spans int)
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

	mu     sync.Mutex
	closed bool
	queued int64
}

func New(out domain.SpanWriter, opts Options) *Pipeline {
	opts = opts.withDefaults()
	p := &Pipeline{
		opts:  opts,
		out:   out,
		queue: make(chan item, 1<<16),
		done:  make(chan struct{}),
	}
	go p.run()
	return p
}

func (p *Pipeline) Submit(spans []domain.Span, size int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrClosed
	}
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

func (p *Pipeline) Close() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.queue)
	}
	p.mu.Unlock()
	<-p.done
}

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
