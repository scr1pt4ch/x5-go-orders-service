package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStopHTTP(t *testing.T) {
	for _, tt := range []struct {
		name        string
		timeout     time.Duration
		wantTimeout bool
	}{
		{"запрос успевает завершиться", 2 * time.Second, false},
		{"таймаут прерывает запрос", 100 * time.Millisecond, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			started := make(chan struct{})
			stopping := make(chan struct{})
			finished := make(chan struct{})

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(finished)
				close(started)
				if tt.wantTimeout {
					<-r.Context().Done()
					return
				}

				// Ответ должен уйти клиенту, даже если остановка уже началась.
				<-stopping
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			server.Config.RegisterOnShutdown(func() { close(stopping) })

			result := make(chan error, 1)
			go func() {
				select {
				case <-started:
					ctx, cancel := context.WithTimeout(context.Background(), tt.timeout)
					defer cancel()
					result <- stopHTTP(ctx, server.Config)
				case <-time.After(3 * time.Second):
					result <- context.DeadlineExceeded
				}
			}()

			client := server.Client()
			client.Timeout = 4 * time.Second
			resp, err := client.Get(server.URL)
			if nil != resp {
				resp.Body.Close()
			}

			shutdownErr := <-result
			if tt.wantTimeout {
				require.ErrorIs(t, shutdownErr, context.DeadlineExceeded)
				require.Error(t, err)
			} else {
				require.NoError(t, shutdownErr)
				require.NoError(t, err)
				require.Equal(t, http.StatusNoContent, resp.StatusCode)
			}

			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("handler did not stop")
			}
		})
	}
}
