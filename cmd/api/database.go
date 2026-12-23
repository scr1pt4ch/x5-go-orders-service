package main

import (
	"context"
	"database/sql"
	"errors"
	"syscall"
	"time"

	"example.com/order-service/internal/config"
	"github.com/jackc/pgx/v5/pgconn"
)

// В тексте ошибки драйвера могут быть параметры подключения.
// Сохраняем причину для errors.Is и errors.As, а в лог выводим только безопасные данные.
type connectionError struct {
	cause error
}

func (e connectionError) Unwrap() error { return e.cause }

func (e connectionError) Error() string {
	var pgErr *pgconn.PgError
	var parseErr *pgconn.ParseConfigError
	switch {
	case errors.As(e.cause, &parseErr):
		return "invalid DATABASE_URL"
	case errors.Is(e.cause, context.DeadlineExceeded):
		return "PostgreSQL connection timed out"
	case errors.Is(e.cause, context.Canceled):
		return "PostgreSQL connection cancelled"
	case errors.Is(e.cause, syscall.ECONNREFUSED):
		return "PostgreSQL connection refused"
	case errors.As(e.cause, &pgErr):
		return "PostgreSQL connection failed (SQLSTATE " + pgErr.Code + ")"
	default:
		return "PostgreSQL unavailable, check DATABASE_URL"
	}
}

func openDB(ctx context.Context, cfg config.Config) (*sql.DB, error) {
	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if nil != err {
		return nil, connectionError{cause: err}
	}

	db.SetMaxOpenConns(cfg.MaxOpen)
	db.SetMaxIdleConns(cfg.MaxIdle)
	db.SetConnMaxLifetime(30 * time.Minute)

	ping, cancel := context.WithTimeout(ctx, cfg.DBTimeout)
	defer cancel()

	err = db.PingContext(ping)
	if nil != err {
		db.Close()
		return nil, connectionError{cause: err}
	}

	return db, nil
}
