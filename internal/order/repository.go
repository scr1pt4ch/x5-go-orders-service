package order

import "context"

type Repository interface {
	Create(ctx context.Context, value Order) (Order, error)
	GetByID(ctx context.Context, id int64) (Order, error)
	List(ctx context.Context) ([]Order, error)
	History(ctx context.Context, id int64) ([]StatusChange, error)
	UpdateStatus(ctx context.Context, id int64, status Status) (Order, error)
}
