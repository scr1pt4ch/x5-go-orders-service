package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type Pool struct {
	jobs   chan int64
	logger *slog.Logger
	done   chan struct{}
}

// Start запускается один раз на всё приложение.
func Start(ctx context.Context, workers, queueSize int, logger *slog.Logger) *Pool {
	return startPool(ctx, workers, queueSize, logger, sendReceipt)
}

func startPool(ctx context.Context, workers, queueSize int, logger *slog.Logger, handle func(context.Context, int64) error) *Pool {
	p := &Pool{
		jobs:   make(chan int64, queueSize),
		logger: logger,
		done:   make(chan struct{}),
	}

	var wg sync.WaitGroup
	for id := 1; id <= workers; id++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.run(ctx, id, handle)
		}()
	}

	go func() {
		wg.Wait()
		close(p.done)
	}()
	return p
}

func (p *Pool) run(ctx context.Context, id int, handle func(context.Context, int64) error) {
	// При заполненной очереди после отмены не начинаем следующую итерацию.
	for nil == ctx.Err() {
		select {
		case <-ctx.Done():
			return
		case orderID := <-p.jobs:
			// Задача и сигнал отмены могли прийти одновременно.
			if nil != ctx.Err() {
				return
			}

			err := handle(ctx, orderID)
			if nil != err {
				p.logger.Warn("receipt cancelled", "order_id", orderID, "worker_id", id, "error", err)
				continue
			}

			p.logger.Info("receipt sent", "order_id", orderID, "worker_id", id)
		}
	}
}

func (p *Pool) Done() <-chan struct{} { return p.done }

// Заказ уже сохранён. Пропуск чека не должен приводить к повторному POST.
func (p *Pool) Enqueue(id int64) {
	// После остановки в очереди может оставаться место, поэтому проверяем done отдельно.
	select {
	case <-p.done:
		p.logger.Warn("receipt skipped: stopped", "order_id", id)
		return
	default:
	}

	select {
	case p.jobs <- id:
	default:
		p.logger.Warn("receipt skipped: queue full", "order_id", id)
	}
}

func sendReceipt(ctx context.Context, _ int64) error {
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
