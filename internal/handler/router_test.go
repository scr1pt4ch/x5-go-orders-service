package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
)

const orders = "/api/v1/orders"

func request(t *testing.T, h http.Handler, method, path, body string, want int) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, want, rec.Code, rec.Body.String())
	assert.NotEmpty(t, rec.Header().Get("X-Request-ID"))
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	return rec.Body.String()
}

func TestOrders(t *testing.T) {
	svc := service.NewOrderService(memory.NewOrderRepository(), nil)
	h := handler.NewRouter(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	assert.JSONEq(t, `{"status":"ok"}`, request(t, h, "GET", "/health", "", 200))
	assert.JSONEq(t, "[]", request(t, h, "GET", orders, "", 200))

	input := `{"items":[{"name":"Keyboard","quantity":2,"price":500}]}`
	body := request(t, h, "POST", orders, input, 201)
	var got order.Order
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	assert.Equal(t, int64(1), got.ID)
	assert.Equal(t, int64(1000), got.TotalPrice)
	assert.Equal(t, order.StatusNew, got.Status)
	assert.NotContains(t, body, "history")
	assert.JSONEq(t, body, request(t, h, "GET", orders+"/1", "", 200))
	assert.JSONEq(t, "["+body+"]", request(t, h, "GET", orders, "", 200))

	status := orders + "/1/status"
	body = request(t, h, "PATCH", status, `{"status":"processing"}`, 200)
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	assert.Equal(t, order.StatusProcessing, got.Status)

	for _, tt := range []struct {
		method, path, body string
		want               int
		code               string
	}{
		{"POST", orders, "{", 400, "INVALID_JSON"},
		{"POST", orders, input + input, 400, "INVALID_JSON"},
		{"POST", orders, `{"items":[{"name":"Key\u0000board","quantity":1,"price":100}]}`, 400, "INVALID_ORDER"},
		{"POST", orders, `{"items":[]}`, 400, "INVALID_ORDER"},
		{"GET", orders + "/0", "", 400, "INVALID_ID"},
		{"GET", orders + "/2", "", 404, "ORDER_NOT_FOUND"},
		{"GET", orders + "/2/history", "", 404, "ORDER_NOT_FOUND"},
		{"PATCH", status, `{"status":"unknown"}`, 400, "INVALID_STATUS"},
		{"PATCH", status, `{"status":"processing"}`, 409, "INVALID_STATUS_TRANSITION"},
	} {
		t.Run(tt.code, func(t *testing.T) {
			raw := request(t, h, tt.method, tt.path, tt.body, tt.want)
			var fields map[string]string
			require.NoError(t, json.Unmarshal([]byte(raw), &fields))
			assert.Equal(t, tt.code, fields["code"])
			assert.NotEmpty(t, fields["error"])
		})
	}

	body = request(t, h, "GET", orders+"/1/history", "", 200)
	var history []order.StatusChange
	require.NoError(t, json.Unmarshal([]byte(body), &history))
	require.Len(t, history, 2)
	assert.Equal(t, order.StatusNew, history[0].Status)
	assert.Equal(t, order.StatusProcessing, history[1].Status)
}

type brokenService struct {
	handler.OrderService
	err error
}

func (s brokenService) List(context.Context) ([]order.Order, error) {
	return nil, s.err
}

func TestInternalError(t *testing.T) {
	h := handler.NewRouter(brokenService{err: errors.New("private SQL details")}, slog.Default())
	body := request(t, h, "GET", orders, "", 500)
	assert.JSONEq(t, `{"error":"internal server error","code":"INTERNAL_ERROR"}`, body)
}

func TestRequestBody(t *testing.T) {
	const limit = 64 * 1024
	body := `{"items":[{"name":"Mouse","quantity":1,"price":100}]}`
	patch := `{"status":"processing"}`
	fullOrder := body + strings.Repeat(" ", limit-len(body))
	fullPatch := patch + strings.Repeat(" ", limit-len(patch))

	for _, tt := range []struct {
		name, method, path, contentType, body string
		status                                int
		code                                  string
	}{
		{"missing header", "POST", orders, "", body, 415, "UNSUPPORTED_MEDIA_TYPE"},
		{"wrong type", "PATCH", orders + "/1/status", "text/plain", `{"status":"processing"}`, 415, "UNSUPPORTED_MEDIA_TYPE"},
		{"large order", "POST", orders, "application/json", fullOrder + " ", 413, "BODY_TOO_LARGE"},
		{"large patch", "PATCH", orders + "/1/status", "application/json", fullPatch + " ", 413, "BODY_TOO_LARGE"},
		{"order at limit", "POST", orders, "application/json; charset=utf-8", fullOrder, 201, ""},
		{"patch at limit", "PATCH", orders + "/1/status", "application/json", fullPatch, 200, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc := service.NewOrderService(memory.NewOrderRepository(), nil)
			h := handler.NewRouter(svc, slog.Default())
			if "PATCH" == tt.method {
				request(t, h, "POST", orders, body, 201)
			}

			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.ContentLength = -1
			if "" != tt.contentType {
				req.Header.Set("Content-Type", tt.contentType)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			require.Equal(t, tt.status, rec.Code)
			if "" != tt.code {
				var fields map[string]string
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &fields))
				require.Equal(t, tt.code, fields["code"])
				require.NotEmpty(t, fields["error"])
			}
		})
	}
}

func TestRequestContext(t *testing.T) {
	timeout := brokenService{err: fmt.Errorf("query: %w", context.DeadlineExceeded)}
	h := handler.NewRouter(timeout, slog.Default())
	body := request(t, h, "GET", orders, "", 504)
	require.JSONEq(t, `{"error":"database timeout","code":"DATABASE_TIMEOUT"}`, body)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h = handler.NewRouter(brokenService{err: fmt.Errorf("query: %w", ctx.Err())}, slog.Default())
	req := httptest.NewRequest("GET", orders, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Empty(t, rec.Body.String())
	require.Empty(t, rec.Header().Get("Content-Type"))
}
