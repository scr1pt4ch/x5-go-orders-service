package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
)

type panicService struct{ handler.OrderService }

func (panicService) List(context.Context) ([]order.Order, error) {
	panic("private panic details")
}

func TestRecoveryHidesPanic(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	router := handler.NewRouter(panicService{}, logger)

	req := httptest.NewRequest(http.MethodGet, orders, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.JSONEq(t, `{"error":"internal server error","code":"INTERNAL_ERROR"}`, rec.Body.String())
	require.NotContains(t, logs.String(), "private panic details")

	requestID := rec.Header().Get("X-Request-ID")
	require.NotEmpty(t, requestID)

	// Сначала recovery пишет ошибку, затем middleware логирует итог запроса.
	decoder := json.NewDecoder(&logs)
	var recovery map[string]any
	require.NoError(t, decoder.Decode(&recovery))
	require.Equal(t, "panic recovered", recovery["msg"])
	require.Equal(t, requestID, recovery["request_id"])
	require.NotContains(t, recovery, "panic")

	var access map[string]any
	require.NoError(t, decoder.Decode(&access))
	require.Equal(t, requestID, access["request_id"])
	require.Equal(t, float64(http.StatusInternalServerError), access["status"])

	require.JSONEq(t, `{"status":"ok"}`, request(t, router, "GET", "/health", "", 200))
}
