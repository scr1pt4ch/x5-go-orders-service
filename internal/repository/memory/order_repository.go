package memory

import (
	"context"
	"fmt"
	"sync"
	"time"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	mu     sync.RWMutex
	items  []order.Order
	nextID int64
}

func NewOrderRepository() *OrderRepository {
	return &OrderRepository{
		items:  make([]order.Order, 0),
		nextID: 1,
	}
}

func (r *OrderRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	toSave := cloneOrder(value)
	toSave.ID = r.nextID
	r.nextID++

	r.items = append(r.items, toSave)

	return cloneOrder(toSave), nil
}

func (r *OrderRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, item := range r.items {
		if id == item.ID {
			return cloneOrder(item), nil
		}
	}

	return order.Order{}, fmt.Errorf("order %d: %w", id, order.ErrOrderNotFound)
}

func (r *OrderRepository) List(_ context.Context) ([]order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	res := make([]order.Order, 0, len(r.items))

	for _, item := range r.items {
		res = append(res, cloneOrder(item))
	}

	return res, nil
}

func (r *OrderRepository) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	value, err := r.GetByID(ctx, id)
	return value.History, err
}

func (r *OrderRepository) UpdateStatus(_ context.Context, id int64, status order.Status) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for i := range r.items {
		value := &r.items[i]
		if id != value.ID {
			continue
		}

		if err := order.CheckTransition(value.Status, status); nil != err {
			return order.Order{}, err
		}

		value.Status = status
		value.History = append(value.History, order.StatusChange{Status: status, ChangedAt: time.Now().UTC()})
		return cloneOrder(*value), nil
	}

	return order.Order{}, fmt.Errorf("order %d: %w", id, order.ErrOrderNotFound)
}

// Инкапсулируем, чтобы нельзя было менять заказы внутри репозитория
func cloneOrder(o order.Order) order.Order {
	cloned := o

	if nil != o.Items {
		cloned.Items = make([]order.Item, len(o.Items))
		copy(cloned.Items, o.Items)
	}

	if nil != o.History {
		cloned.History = make([]order.StatusChange, len(o.History))
		copy(cloned.History, o.History)
	}

	return cloned
}
