package worker

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"

	"github.com/stretchr/testify/require"
)

func waitForStop(t *testing.T, p *Pool) {
	t.Helper()
	select {
	case <-p.Done():
	case <-time.After(time.Second):
		t.Fatal("pool did not stop")
	}
}

func TestPool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs bytes.Buffer
	started := make(chan int64, 3)
	p := startPool(ctx, 2, 1, slog.New(slog.NewJSONHandler(&logs, nil)), func(ctx context.Context, id int64) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})

	for id := int64(1); id <= 2; id++ {
		p.Enqueue(id)
		select {
		case got := <-started:
			require.Equal(t, id, got)
		case <-time.After(time.Second):
			t.Fatal("worker did not start")
		}
	}

	p.Enqueue(3)
	p.Enqueue(4)
	require.Len(t, p.jobs, 1)
	require.Equal(t, int64(3), <-p.jobs)
	cancel()

	waitForStop(t, p)
	require.Contains(t, logs.String(), "queue full")
	require.Contains(t, logs.String(), "worker_id")
}

func TestIdlePool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := Start(ctx, 2, 1, slog.Default())
	cancel()
	waitForStop(t, p)
}

func TestWorkerProcessesNextTask(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	processed := make(chan int64, 2)
	pool := startPool(ctx, 1, 1, slog.Default(), func(_ context.Context, id int64) error {
		processed <- id
		return nil
	})

	for _, id := range []int64{10, 20} {
		pool.Enqueue(id)
		select {
		case got := <-processed:
			require.Equal(t, id, got)
		case <-time.After(time.Second):
			t.Fatal("worker did not process order")
		}
	}

	cancel()
	waitForStop(t, pool)
}

func TestEnqueueAfterStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var logs bytes.Buffer
	pool := Start(ctx, 1, 1, slog.New(slog.NewJSONHandler(&logs, nil)))
	cancel()
	waitForStop(t, pool)

	pool.Enqueue(3)
	require.Empty(t, pool.jobs)
	require.Contains(t, logs.String(), "receipt skipped: stopped")
}

func TestReceiptAfterResponse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	release := make(chan struct{})
	sent := make(chan int64, 1)
	pool := startPool(ctx, 1, 1, logger, func(ctx context.Context, id int64) error {
		// Начинаем отправку только после завершения запроса.
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}

		if err := sendReceipt(ctx, id); nil != err {
			return err
		}
		sent <- id
		return nil
	})

	svc := service.NewOrderService(memory.NewOrderRepository(), pool.Enqueue)
	router := handler.NewRouter(svc, logger)
	body := `{"items":[{"name":"Keyboard","quantity":1,"price":500}]}`

	requestCtx, endRequest := context.WithCancel(context.Background())
	req := httptest.NewRequest("POST", "/api/v1/orders", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req.WithContext(requestCtx))
	endRequest()
	require.Equal(t, 201, rec.Code)

	close(release)
	select {
	case got := <-sent:
		require.Equal(t, int64(1), got)
	case <-time.After(2 * time.Second):
		t.Fatal("receipt was not sent")
	}

	cancel()
	waitForStop(t, pool)
	require.Contains(t, logs.String(), "receipt sent")
}

func TestCancelledReceipt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, sendReceipt(ctx, 1), context.Canceled)
}
