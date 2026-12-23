package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"example.com/order-service/internal/order"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type OrderRepository struct {
	db      *sql.DB
	timeout time.Duration
}

func NewOrderRepository(db *sql.DB, timeout time.Duration) *OrderRepository {
	return &OrderRepository{db: db, timeout: timeout}
}

// Драйвер может вернуть ошибку соединения при отмене запроса.
func dbError(ctx context.Context, op string, err error) error {
	if nil != ctx.Err() {
		err = ctx.Err()
	}
	return fmt.Errorf("%s: %w", op, err)
}

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	if 1 != len(value.History) || value.Status != value.History[0].Status {
		return order.Order{}, fmt.Errorf("%w: invalid initial history", order.ErrInvalidOrder)
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	tx, err := r.db.BeginTx(ctx, nil)
	if nil != err {
		return order.Order{}, dbError(ctx, "begin create", err)
	}
	defer tx.Rollback()

	err = tx.QueryRowContext(ctx, `
        INSERT INTO orders (total_price, status, created_at)
        VALUES ($1, $2, $3)
        RETURNING id`, value.TotalPrice, value.Status, value.CreatedAt).Scan(&value.ID)
	if nil != err {
		return order.Order{}, dbError(ctx, "insert order", err)
	}

	for i, item := range value.Items {
		_, err = tx.ExecContext(ctx, `
            INSERT INTO order_items (order_id, position, name, quantity, price)
            VALUES ($1, $2, $3, $4, $5)`, value.ID, i+1, item.Name, item.Quantity, item.Price)
		if nil != err {
			return order.Order{}, dbError(ctx, "insert item", err)
		}
	}

	if err = addEvent(ctx, tx, value.ID, value.History[0]); nil != err {
		return order.Order{}, err
	}

	if err = tx.Commit(); nil != err {
		return order.Order{}, dbError(ctx, "commit create", err)
	}

	return value, nil
}

func addEvent(ctx context.Context, tx *sql.Tx, id int64, event order.StatusChange) error {
	_, err := tx.ExecContext(ctx, `
        INSERT INTO order_status_history (order_id, status, changed_at)
        VALUES ($1, $2, $3)`, id, event.Status, event.ChangedAt)
	if nil != err {
		return dbError(ctx, "insert history", err)
	}

	return nil
}

func (r *OrderRepository) UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	tx, err := r.db.BeginTx(ctx, nil)
	if nil != err {
		return order.Order{}, dbError(ctx, "begin status update", err)
	}
	defer tx.Rollback()

	// Второй запрос дождётся первого и проверит уже новый статус.
	var current order.Status
	err = tx.QueryRowContext(ctx, "SELECT status FROM orders WHERE id = $1 FOR UPDATE", id).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}
	if nil != err {
		return order.Order{}, dbError(ctx, "lock order", err)
	}

	if err = order.CheckTransition(current, status); nil != err {
		return order.Order{}, err
	}

	_, err = tx.ExecContext(ctx, "UPDATE orders SET status = $1 WHERE id = $2", status, id)
	if nil != err {
		return order.Order{}, dbError(ctx, "update status", err)
	}

	event := order.StatusChange{Status: status, ChangedAt: time.Now().UTC()}
	if err = addEvent(ctx, tx, id, event); nil != err {
		return order.Order{}, err
	}

	value, err := getByID(ctx, tx, id)
	if nil != err {
		return order.Order{}, err
	}

	if err = tx.Commit(); nil != err {
		return order.Order{}, dbError(ctx, "commit status", err)
	}

	return value, nil
}
