package service_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
)

func addOrder(t *testing.T, repo order.Repository, status order.Status) int64 {
	t.Helper()
	now := time.Now().UTC()
	value, err := repo.Create(context.Background(), order.Order{
		Status:    status,
		CreatedAt: now,
		History:   []order.StatusChange{{Status: status, ChangedAt: now}},
	})
	require.NoError(t, err)
	return value.ID
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name      string
		items     []order.Item
		wantTotal int64
		wantName  string
	}{
		{"одна позиция", []order.Item{
			{Name: "Keyboard", Quantity: 1, Price: 500000},
		}, 500000, "Keyboard"},
		{"несколько штук одной позиции", []order.Item{
			{Name: "Mouse", Quantity: 3, Price: 150000},
		}, 450000, "Mouse"},
		{"несколько позиций", []order.Item{
			{Name: "Keyboard", Quantity: 1, Price: 500000},
			{Name: "Mouse", Quantity: 2, Price: 150000},
		}, 800000, "Keyboard"},
		{"пробелы в названии обрезаются", []order.Item{
			{Name: "   Keyboard ", Quantity: 1, Price: 100},
		}, 100, "Keyboard"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := service.NewOrderService(memory.NewOrderRepository(), nil)

			created, err := svc.Create(context.Background(), order.CreateOrderInput{Items: tt.items})

			require.NoError(t, err)
			assert.Equal(t, int64(1), created.ID)
			assert.Equal(t, tt.wantTotal, created.TotalPrice)
			assert.Equal(t, tt.wantName, created.Items[0].Name)
			assert.Equal(t, order.StatusNew, created.Status)
			require.Len(t, created.History, 1)
			assert.Equal(t, order.StatusNew, created.History[0].Status)
			assert.Equal(t, created.CreatedAt, created.History[0].ChangedAt)
		})
	}
}

func TestCreateValidation(t *testing.T) {
	tests := []struct {
		name  string
		items []order.Item
	}{
		{"нет позиций", nil},
		{"нулевой байт в названии", []order.Item{{Name: "Key\x00board", Quantity: 1, Price: 100}}},
		{"пустое название", []order.Item{{Name: " ", Quantity: 1, Price: 100}}},
		{"нулевое количество", []order.Item{{Name: "Mouse", Quantity: 0, Price: 100}}},
		{"отрицательное количество", []order.Item{{Name: "Mouse", Quantity: -1, Price: 100}}},
		{"нулевая цена", []order.Item{{Name: "Mouse", Quantity: 1, Price: 0}}},
		{"отрицательная цена", []order.Item{{Name: "Mouse", Quantity: 1, Price: -100}}},
		{"переполнение позиции", []order.Item{{Name: "Mouse", Quantity: math.MaxInt32, Price: math.MaxInt64 / 2}}},
		{"переполнение суммы", []order.Item{
			{Name: "Mouse", Quantity: 1, Price: math.MaxInt64},
			{Name: "Keyboard", Quantity: 1, Price: 1},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := service.NewOrderService(memory.NewOrderRepository(), nil)

			_, err := svc.Create(context.Background(), order.CreateOrderInput{Items: tt.items})

			assert.ErrorIs(t, err, order.ErrInvalidOrder)
		})
	}
}

func TestGetByID(t *testing.T) {
	repo := memory.NewOrderRepository()
	id := addOrder(t, repo, order.StatusNew)
	svc := service.NewOrderService(repo, nil)

	tests := []struct {
		name    string
		id      int64
		wantErr error
	}{
		{"существующий заказ", id, nil},
		{"несуществующий заказ", 999, order.ErrOrderNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found, err := svc.GetByID(context.Background(), tt.id)

			if nil != tt.wantErr {
				assert.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.id, found.ID)
		})
	}
}

func TestList(t *testing.T) {
	repo := memory.NewOrderRepository()
	addOrder(t, repo, order.StatusNew)
	addOrder(t, repo, order.StatusProcessing)
	svc := service.NewOrderService(repo, nil)

	list, err := svc.List(context.Background())

	require.NoError(t, err)
	assert.Len(t, list, 2)
}

func TestUpdateStatus(t *testing.T) {
	tests := []struct {
		name    string
		from    order.Status
		to      order.Status
		wantErr error
	}{
		{"from new to processing", order.StatusNew, order.StatusProcessing, nil},
		{"from new to cancelled", order.StatusNew, order.StatusCancelled, nil},
		{"from processing to completed", order.StatusProcessing, order.StatusCompleted, nil},
		{"from processing to cancelled", order.StatusProcessing, order.StatusCancelled, nil},
		{"from new to completed", order.StatusNew, order.StatusCompleted, order.ErrInvalidStatusTransition},
		{"from processing to new", order.StatusProcessing, order.StatusNew, order.ErrInvalidStatusTransition},
		{"from completed to cancelled", order.StatusCompleted, order.StatusCancelled, order.ErrInvalidStatusTransition},
		{"from cancelled to processing", order.StatusCancelled, order.StatusProcessing, order.ErrInvalidStatusTransition},
		{"unknown status", order.StatusNew, "shipped", order.ErrInvalidStatus},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := memory.NewOrderRepository()
			id := addOrder(t, repo, tt.from)
			svc := service.NewOrderService(repo, nil)

			updated, err := svc.UpdateStatus(context.Background(), id, tt.to)

			history, historyErr := svc.History(context.Background(), id)
			require.NoError(t, historyErr)

			if nil != tt.wantErr {
				assert.ErrorIs(t, err, tt.wantErr)
				assert.Len(t, history, 1)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.to, updated.Status)
			assert.Len(t, history, 2)
		})
	}
}

func TestHistory(t *testing.T) {
	svc := service.NewOrderService(memory.NewOrderRepository(), nil)
	ctx := context.Background()

	created, err := svc.Create(ctx, order.CreateOrderInput{
		Items: []order.Item{{Name: "Keyboard", Quantity: 1, Price: 500000}},
	})
	require.NoError(t, err)

	_, err = svc.UpdateStatus(ctx, created.ID, order.StatusProcessing)
	require.NoError(t, err)
	_, err = svc.UpdateStatus(ctx, created.ID, order.StatusCompleted)
	require.NoError(t, err)

	history, err := svc.History(ctx, created.ID)
	require.NoError(t, err)

	require.Len(t, history, 3)
	assert.Equal(t, order.StatusNew, history[0].Status)
	assert.Equal(t, order.StatusProcessing, history[1].Status)
	assert.Equal(t, order.StatusCompleted, history[2].Status)
	assert.False(t, history[2].ChangedAt.Before(history[1].ChangedAt))
	assert.False(t, history[1].ChangedAt.Before(history[0].ChangedAt))
}

func TestHistoryNotFound(t *testing.T) {
	svc := service.NewOrderService(memory.NewOrderRepository(), nil)

	_, err := svc.History(context.Background(), 999)

	assert.ErrorIs(t, err, order.ErrOrderNotFound)
}

type failedRepository struct{ order.Repository }

func (failedRepository) Create(context.Context, order.Order) (order.Order, error) {
	return order.Order{}, context.Canceled
}

func TestReceiptAfterCreate(t *testing.T) {
	input := order.CreateOrderInput{Items: []order.Item{{Name: "Mouse", Quantity: 1, Price: 50}}}
	var ids []int64
	enqueue := func(id int64) { ids = append(ids, id) }
	ctx := context.Background()

	_, err := service.NewOrderService(failedRepository{}, enqueue).Create(ctx, input)
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, ids)

	created, err := service.NewOrderService(memory.NewOrderRepository(), enqueue).Create(ctx, input)
	require.NoError(t, err)
	assert.Equal(t, []int64{created.ID}, ids)
}
