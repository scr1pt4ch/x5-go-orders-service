package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInvalidSettings(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/orders")
	t.Setenv("DB_MAX_OPEN_CONNS", "10")
	for _, tt := range []struct{ key, value string }{
		{"DATABASE_URL", ""},
		{"WORKER_COUNT", "0"},
		{"QUEUE_SIZE", "-1"},
		{"DB_TIMEOUT", "3"},
		{"SHUTDOWN_TIMEOUT", "0s"},
		{"DB_MAX_IDLE_CONNS", "11"},
	} {
		t.Run(tt.key, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)
			_, err := Load()
			require.ErrorContains(t, err, tt.key)
		})
	}
}

func TestLoad(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/orders")
	t.Setenv("WORKER_COUNT", "2")
	t.Setenv("QUEUE_SIZE", "8")
	t.Setenv("DB_TIMEOUT", "500ms")

	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 2, cfg.Workers)
	require.Equal(t, 8, cfg.QueueSize)
	require.Equal(t, 500*time.Millisecond, cfg.DBTimeout)
}
