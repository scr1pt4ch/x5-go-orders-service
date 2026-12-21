package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	repository order.Repository
	enqueue    func(int64)
}

func NewOrderService(repository order.Repository, enqueue func(int64)) *OrderService {
	return &OrderService{repository: repository, enqueue: enqueue}
}

func (s *OrderService) Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error) {
	if 0 == len(input.Items) {
		return order.Order{}, fmt.Errorf("%w: order must have at least one item", order.ErrInvalidOrder)
	}

	items := make([]order.Item, 0, len(input.Items))

	var total int64

	for i, item := range input.Items {
		num := i + 1

		item.Name = strings.TrimSpace(item.Name)

		if "" == item.Name {
			return order.Order{}, fmt.Errorf("%w: item %d: empty name", order.ErrInvalidOrder, num)
		}
		// PostgreSQL не принимает нулевой байт в поле TEXT.
		if strings.ContainsRune(item.Name, '\x00') {
			return order.Order{}, fmt.Errorf("%w: item %d: name contains a null character", order.ErrInvalidOrder, num)
		}

		if item.Quantity <= 0 {
			return order.Order{}, fmt.Errorf("%w: item %d: quantity <= 0", order.ErrInvalidOrder, num)
		}

		if item.Price <= 0 {
			return order.Order{}, fmt.Errorf("%w: item %d: price <= 0", order.ErrInvalidOrder, num)
		}

		if math.MaxInt64/int64(item.Quantity) < item.Price {
			return order.Order{}, fmt.Errorf("%w: item %d: price * quantity is too large", order.ErrInvalidOrder, num)
		}

		amount := item.Price * int64(item.Quantity)

		if math.MaxInt64-amount < total {
			return order.Order{}, fmt.Errorf("%w: total price is too large", order.ErrInvalidOrder)
		}

		total += amount

		items = append(items, item)
	}

	// Сохраняем одинаковую точность времени при создании и чтении заказа.
	now := time.Now().UTC().Truncate(time.Microsecond)

	newOrder := order.Order{
		Items:      items,
		TotalPrice: total,
		Status:     order.StatusNew,
		CreatedAt:  now,
		History: []order.StatusChange{
			{Status: order.StatusNew, ChangedAt: now},
		},
	}

	created, err := s.repository.Create(ctx, newOrder)

	if nil != err {
		return order.Order{}, fmt.Errorf("create order: %w", err)
	}

	if nil != s.enqueue {
		s.enqueue(created.ID)
	}

	return created, nil
}

func (s *OrderService) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return s.repository.GetByID(ctx, id)
}

func (s *OrderService) List(ctx context.Context) ([]order.Order, error) {
	return s.repository.List(ctx)
}

func (s *OrderService) UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error) {
	if !isKnownStatus(status) {
		return order.Order{}, fmt.Errorf("%w: %q", order.ErrInvalidStatus, status)
	}

	return s.repository.UpdateStatus(ctx, id, status)
}

func (s *OrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	return s.repository.History(ctx, id)
}

func isKnownStatus(status order.Status) bool {
	switch status {
	case order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled:
		return true
	default:
		return false
	}
}
