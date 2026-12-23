package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Address         string
	DatabaseURL     string
	MaxOpen         int
	MaxIdle         int
	Workers         int
	QueueSize       int
	DBTimeout       time.Duration
	ShutdownTimeout time.Duration
}

func Load() (Config, error) {
	cfg := Config{Address: os.Getenv("HTTP_ADDR"), DatabaseURL: os.Getenv("DATABASE_URL")}
	if "" == cfg.Address {
		cfg.Address = ":8080"
	}
	if "" == cfg.DatabaseURL {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	var err error
	cfg.MaxOpen, err = envInt("DB_MAX_OPEN_CONNS", 10)
	if nil != err {
		return Config{}, err
	}

	cfg.MaxIdle, err = envInt("DB_MAX_IDLE_CONNS", 5)
	if nil != err {
		return Config{}, err
	}

	if cfg.MaxOpen < cfg.MaxIdle {
		return Config{}, fmt.Errorf("DB_MAX_IDLE_CONNS exceeds DB_MAX_OPEN_CONNS")
	}

	cfg.Workers, err = envInt("WORKER_COUNT", 3)
	if nil != err {
		return Config{}, err
	}

	cfg.QueueSize, err = envInt("QUEUE_SIZE", 32)
	if nil != err {
		return Config{}, err
	}

	cfg.DBTimeout, err = envDuration("DB_TIMEOUT", 3*time.Second)
	if nil != err {
		return Config{}, err
	}

	cfg.ShutdownTimeout, err = envDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	if nil != err {
		return Config{}, err
	}

	return cfg, nil
}

func envInt(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}

	n, err := strconv.Atoi(raw)
	if nil != err || n <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}

	return n, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}

	d, err := time.ParseDuration(raw)
	if nil != err || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", key)
	}

	return d, nil
}
