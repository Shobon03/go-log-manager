package ingest

import (
	"context"
	"errors"
	"go-log-manager/internal/domain"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

type BatchInserter interface {
	BatchInsert(ctx context.Context, logs []domain.LogEntry) error
}

type Ingestor struct {
	queue         chan []domain.LogEntry
	maxQueueLogs  int64
	queuedLogs    atomic.Int64
	numWorkers    int
	batchSize     int
	flushInterval time.Duration
	inserter      BatchInserter
	wg            sync.WaitGroup
	mu            sync.RWMutex
	closed        bool
}

var (
	ErrQueueFull      = errors.New("ingest queue full")
	ErrIngestorClosed = errors.New("ingestor closed")
)

func NewIngestor(inserter BatchInserter, maxQueueLogs, numWorkers, batchSize int, flushInterval time.Duration) *Ingestor {
	queue := make(chan []domain.LogEntry, max(1024, maxQueueLogs/10))
	return &Ingestor{
		queue:         queue,
		maxQueueLogs:  int64(maxQueueLogs),
		numWorkers:    numWorkers,
		batchSize:     batchSize,
		flushInterval: flushInterval,
		inserter:      inserter,
	}
}

func (i *Ingestor) EnqueueBatch(entries []domain.LogEntry) error {
	if len(entries) == 0 {
		return nil
	}

	i.mu.RLock()
	defer i.mu.RUnlock()

	if i.closed {
		return ErrIngestorClosed
	}

	n := int64(len(entries))
	for {
		cur := i.queuedLogs.Load()
		if cur+n > i.maxQueueLogs {
			return ErrQueueFull
		}

		if i.queuedLogs.CompareAndSwap(cur, cur+n) {
			break
		}
	}

	select {
	case i.queue <- entries:
		return nil
	default:
		i.queuedLogs.Add(-n)
		return ErrQueueFull
	}
}

func (i *Ingestor) flush(id int, batch []domain.LogEntry) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := i.inserter.BatchInsert(ctx, batch)
	if err != nil {
		slog.Error("failed to flush log batch", "err", err, "worker_id", id, "batch_size", len(batch))
	}
}

func (i *Ingestor) worker(id int) {
	defer i.wg.Done()

	batch := make([]domain.LogEntry, 0, i.batchSize)
	ticker := time.NewTicker(i.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case entries, ok := <-i.queue:
			if !ok {
				if len(batch) > 0 {
					i.flush(id, batch)
				}

				return
			}

			i.queuedLogs.Add(-int64(len(entries)))
			batch = append(batch, entries...)

			if len(batch) >= i.batchSize {
				i.flush(id, batch)

				clear(batch)
				batch = batch[:0]

				ticker.Reset(i.flushInterval)
			}
		case <-ticker.C:
			if len(batch) > 0 {
				i.flush(id, batch)

				clear(batch)
				batch = batch[:0]
			}
		}
	}
}

func (i *Ingestor) Start() {
	for id := range i.numWorkers {
		i.wg.Add(1)
		go i.worker(id)
	}
}

func (i *Ingestor) Shutdown() {
	i.mu.Lock()

	if i.closed {
		i.mu.Unlock()
		return
	}

	i.closed = true
	close(i.queue)

	i.mu.Unlock()
	i.wg.Wait()
}
