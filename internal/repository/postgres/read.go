package postgres

import (
	"context"
	"database/sql"

	"example.com/order-service/internal/order"
)

const selectOrders = `
    SELECT o.id, o.total_price, o.status, o.created_at, i.name, i.quantity, i.price
    FROM orders o
    JOIN order_items i ON i.order_id = o.id`

// Один запрос используется и в транзакции смены статуса, и при обычном чтении.
type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readOrders(ctx context.Context, db querier, query string, args ...any) ([]order.Order, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if nil != err {
		return nil, dbError(ctx, "query orders", err)
	}
	defer rows.Close()

	orders := make([]order.Order, 0)
	for rows.Next() {
		var value order.Order
		var item order.Item
		err = rows.Scan(
			&value.ID, &value.TotalPrice, &value.Status, &value.CreatedAt,
			&item.Name, &item.Quantity, &item.Price,
		)
		if nil != err {
			return nil, dbError(ctx, "scan order", err)
		}

		// Благодаря ORDER BY позиции одного заказа идут подряд.
		if 0 == len(orders) || orders[len(orders)-1].ID != value.ID {
			value.CreatedAt = value.CreatedAt.UTC()
			orders = append(orders, value)
		}

		last := &orders[len(orders)-1]
		last.Items = append(last.Items, item)
	}

	if err = rows.Err(); nil != err {
		return nil, dbError(ctx, "read orders", err)
	}
	return orders, nil
}

func getByID(ctx context.Context, db querier, id int64) (order.Order, error) {
	values, err := readOrders(ctx, db, selectOrders+" WHERE o.id = $1 ORDER BY i.position", id)
	if nil != err {
		return order.Order{}, err
	}
	if 0 == len(values) {
		return order.Order{}, order.ErrOrderNotFound
	}

	return values[0], nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return getByID(ctx, r.db, id)
}

func (r *OrderRepository) List(ctx context.Context) ([]order.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return readOrders(ctx, r.db, selectOrders+" ORDER BY o.id, i.position")
}

func (r *OrderRepository) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	rows, err := r.db.QueryContext(ctx, `
        SELECT status, changed_at
        FROM order_status_history
        WHERE order_id = $1
        ORDER BY id`, id)
	if nil != err {
		return nil, dbError(ctx, "query history", err)
	}
	defer rows.Close()

	var history []order.StatusChange
	for rows.Next() {
		var event order.StatusChange
		if err = rows.Scan(&event.Status, &event.ChangedAt); nil != err {
			return nil, dbError(ctx, "scan history", err)
		}

		event.ChangedAt = event.ChangedAt.UTC()
		history = append(history, event)
	}

	if err = rows.Err(); nil != err {
		return nil, dbError(ctx, "read history", err)
	}

	// Первая запись создаётся в одной транзакции с заказом.
	if 0 == len(history) {
		return nil, order.ErrOrderNotFound
	}
	return history, nil
}
