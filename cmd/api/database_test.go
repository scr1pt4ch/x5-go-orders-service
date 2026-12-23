package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/config"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestConnectionError(t *testing.T) {
	cfg := config.Config{DatabaseURL: "postgres://user:test-secret@localhost:invalid/orders", DBTimeout: time.Second}
	db, err := openDB(context.Background(), cfg)
	require.Nil(t, db)
	var parseErr *pgconn.ParseConfigError
	require.ErrorAs(t, err, &parseErr)
	require.NotContains(t, err.Error(), "test-secret")

	cause := &pgconn.PgError{Code: "28P01", Message: "test-secret"}
	var logs strings.Builder
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	err = connectionError{cause: cause}
	logger.Error("startup failed", "error", err)
	require.ErrorIs(t, err, cause)
	require.Contains(t, logs.String(), "28P01")
	require.NotContains(t, logs.String(), "test-secret")
	require.ErrorIs(t, connectionError{cause: context.DeadlineExceeded}, context.DeadlineExceeded)
}
