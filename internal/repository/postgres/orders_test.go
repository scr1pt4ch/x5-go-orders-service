package postgres_test

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/postgres"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if "" == dsn {
		t.Skip("задайте TEST_DATABASE_URL для отдельной БД с миграциями")
	}

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })

	var name string
	err = db.QueryRowContext(context.Background(), "SELECT current_database()").Scan(&name)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(name, "_test"), "имя тестовой базы должно заканчиваться на _test")
	return db
}

func testOrder() order.Order {
	now := time.Now().UTC().Truncate(time.Microsecond)
	return order.Order{
		Status:     order.StatusNew,
		CreatedAt:  now,
		TotalPrice: 1100,
		Items: []order.Item{
			{Name: "Keyboard", Quantity: 2, Price: 500},
			{Name: "Mouse", Quantity: 1, Price: 100},
		},
		History: []order.StatusChange{{Status: order.StatusNew, ChangedAt: now}},
	}
}

func createTestOrder(t *testing.T, db *sql.DB) order.Order {
	t.Helper()
	ctx := context.Background()
	repo := postgres.NewOrderRepository(db, 3*time.Second)
	created, err := repo.Create(ctx, testOrder())
	require.NoError(t, err)

	t.Cleanup(func() {
		for _, query := range []string{
			"DELETE FROM order_status_history WHERE order_id = $1",
			"DELETE FROM order_items WHERE order_id = $1",
			"DELETE FROM orders WHERE id = $1",
		} {
			_, err := db.ExecContext(ctx, query, created.ID)
			assert.NoError(t, err)
		}
	})

	return created
}

func TestCreateAndRead(t *testing.T) {
	ctx := context.Background()
	created := createTestOrder(t, openTestDB(t))

	// Читаем через новый пул соединений.
	repo := postgres.NewOrderRepository(openTestDB(t), 3*time.Second)
	got, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	history, err := repo.History(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, created.History, history)

	created.History = nil
	assert.Equal(t, created, got)
	list, err := repo.List(ctx)
	require.NoError(t, err)
	assert.Contains(t, list, got)
}

func failHistoryInsert(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	// NOT VALID оставляет прежние строки и запрещает вставку нового события.
	_, err := db.ExecContext(ctx, `
 ALTER TABLE order_status_history
 ADD CONSTRAINT test_fail_history CHECK (false) NOT VALID`)
	require.NoError(t, err)

	t.Cleanup(func() {
		_, err := db.ExecContext(ctx, "ALTER TABLE order_status_history DROP CONSTRAINT test_fail_history")
		require.NoError(t, err)
	})
}

func checkHistoryError(t *testing.T, err error) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "test_fail_history", pgErr.ConstraintName)
}

func rowCounts(t *testing.T, db *sql.DB) [3]int {
	t.Helper()
	var orders, items, events int
	err := db.QueryRowContext(context.Background(), `
 SELECT (SELECT count(*) FROM orders),
        (SELECT count(*) FROM order_items),
        (SELECT count(*) FROM order_status_history)`).Scan(&orders, &items, &events)
	require.NoError(t, err)
	return [3]int{orders, items, events}
}

func TestCreateRollback(t *testing.T) {
	db := openTestDB(t)
	repo := postgres.NewOrderRepository(db, 3*time.Second)
	failHistoryInsert(t, db)
	before := rowCounts(t, db)

	_, err := repo.Create(context.Background(), testOrder())
	checkHistoryError(t, err)
	assert.Equal(t, before, rowCounts(t, db))
}

func TestUpdateStatusRollback(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := postgres.NewOrderRepository(db, 3*time.Second)
	created := createTestOrder(t, db)
	failHistoryInsert(t, db)

	_, err := repo.UpdateStatus(ctx, created.ID, order.StatusProcessing)
	checkHistoryError(t, err)

	got, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, order.StatusNew, got.Status)
	history, err := repo.History(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, created.History, history)
}

func TestContextCancellation(t *testing.T) {
	repo := postgres.NewOrderRepository(openTestDB(t), 3*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := repo.List(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestLockTimeout(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	created := createTestOrder(t, db)
	repo := postgres.NewOrderRepository(db, 150*time.Millisecond)

	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "SELECT id FROM orders WHERE id = $1 FOR UPDATE", created.ID)
	require.NoError(t, err)

	_, err = repo.UpdateStatus(ctx, created.ID, order.StatusCancelled)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestConcurrentStatusUpdate(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := postgres.NewOrderRepository(db, 3*time.Second)
	id := createTestOrder(t, db).ID
	_, err := repo.UpdateStatus(ctx, id, order.StatusProcessing)
	require.NoError(t, err)

	start := make(chan struct{})
	results := make(chan error, 2)
	for _, status := range []order.Status{order.StatusCompleted, order.StatusCancelled} {
		go func() {
			<-start
			_, err := repo.UpdateStatus(ctx, id, status)
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if nil != first {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, order.ErrInvalidStatusTransition)

	got, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	history, err := repo.History(ctx, id)
	require.NoError(t, err)
	require.Len(t, history, 3)
	assert.Equal(t, order.StatusProcessing, history[1].Status)
	assert.Equal(t, got.Status, history[2].Status)
}
