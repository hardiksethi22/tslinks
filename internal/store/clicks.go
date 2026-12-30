package store

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultClickQueueSize     = 4096
	defaultClickBatchSize     = 128
	defaultClickFlushInterval = time.Second
)

// ClickWriterOptions configures a bounded, batching click recorder.
type ClickWriterOptions struct {
	QueueSize     int
	BatchSize     int
	FlushInterval time.Duration
	Logger        *log.Logger
}

// ClickWriter queues redirect click IDs in memory and flushes aggregated batches
// through a single goroutine so bursts never spawn unbounded goroutines or
// contend on SQLite's single writer connection.
type ClickWriter struct {
	store         *Store
	queue         chan int64
	batchSize     int
	flushInterval time.Duration
	logger        *log.Logger

	startOnce sync.Once
	closeOnce sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   atomic.Bool

	dropped     atomic.Int64
	flushed     atomic.Int64
	writeErrors atomic.Int64
}

// NewClickWriter constructs a ClickWriter. Call Start to begin draining batches.
func NewClickWriter(s *Store, opts ClickWriterOptions) *ClickWriter {
	qSize := opts.QueueSize
	if qSize <= 0 {
		qSize = defaultClickQueueSize
	}
	bSize := opts.BatchSize
	if bSize <= 0 {
		bSize = defaultClickBatchSize
	}
	interval := opts.FlushInterval
	if interval <= 0 {
		interval = defaultClickFlushInterval
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	return &ClickWriter{
		store:         s,
		queue:         make(chan int64, qSize),
		batchSize:     bSize,
		flushInterval: interval,
		logger:        logger,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
}

// Start spawns the single background writer goroutine (idempotent).
func (w *ClickWriter) Start() {
	w.startOnce.Do(func() {
		w.started.Store(true)
		go w.loop()
	})
}

// Enqueue attempts to queue one click without blocking the redirect handler.
// If the queue is full or the writer is shutting down, it increments Dropped and returns false.
func (w *ClickWriter) Enqueue(linkID int64) bool {
	if w == nil || linkID <= 0 {
		return false
	}
	select {
	case <-w.stopCh:
		w.dropped.Add(1)
		return false
	default:
	}
	select {
	case w.queue <- linkID:
		return true
	default:
		w.dropped.Add(1)
		return false
	}
}

// Dropped returns the total number of clicks dropped due to a full queue or shutdown.
func (w *ClickWriter) Dropped() int64 {
	if w == nil {
		return 0
	}
	return w.dropped.Load()
}

// Flushed returns the total number of clicks committed to SQLite.
func (w *ClickWriter) Flushed() int64 {
	if w == nil {
		return 0
	}
	return w.flushed.Load()
}

// WriteErrors returns the number of failed batch writes.
func (w *ClickWriter) WriteErrors() int64 {
	if w == nil {
		return 0
	}
	return w.writeErrors.Load()
}

// QueueDepth returns the current number of buffered, unflushed clicks.
func (w *ClickWriter) QueueDepth() int {
	if w == nil {
		return 0
	}
	return len(w.queue)
}

// Close stops accepting new clicks, flushes remaining buffered clicks, and waits
// until the writer goroutine exits or ctx expires.
func (w *ClickWriter) Close(ctx context.Context) error {
	if w == nil {
		return nil
	}
	w.closeOnce.Do(func() {
		close(w.stopCh)
	})
	if !w.started.Load() {
		return nil
	}
	select {
	case <-w.doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *ClickWriter) loop() {
	defer close(w.doneCh)
	ticker := time.NewTicker(w.flushInterval)
	defer ticker.Stop()

	batch := make(map[int64]int64, w.batchSize)
	buffered := 0

	flush := func() {
		if buffered == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := w.store.RecordClickBatch(ctx, batch)
		cancel()
		if err != nil {
			w.writeErrors.Add(1)
			w.logger.Printf("click writer flush error (%d clicks across %d link(s)): %v", buffered, len(batch), err)
		} else {
			w.flushed.Add(int64(buffered))
		}
		clear(batch)
		buffered = 0
	}

	for {
		select {
		case id := <-w.queue:
			batch[id]++
			buffered++
			if buffered >= w.batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-w.stopCh:
			for {
				select {
				case id := <-w.queue:
					batch[id]++
					buffered++
					if buffered >= w.batchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}
