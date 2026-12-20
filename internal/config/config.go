package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	defaultHTTPAddr          = ":8080"
	defaultWorkerCount       = 8
	defaultSchedulerTick     = 2 * time.Second
	defaultNotifyConcurrency = 10
	minJWTSecretLen          = 16
)

type Config struct {
	HTTPAddr          string
	DatabaseURL       string
	JWTSecret         string
	WorkerCount       int
	SchedulerTick     time.Duration
	AllowPrivateIPs   bool
	NotifyConcurrency int
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:          envOrDefault("HTTP_ADDR", defaultHTTPAddr),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		JWTSecret:         os.Getenv("JWT_SECRET"),
		WorkerCount:       defaultWorkerCount,
		SchedulerTick:     defaultSchedulerTick,
		AllowPrivateIPs:   false,
		NotifyConcurrency: defaultNotifyConcurrency,
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if len(cfg.JWTSecret) < minJWTSecretLen {
		return Config{}, fmt.Errorf("JWT_SECRET must be at least %d bytes", minJWTSecretLen)
	}

	var err error
	if cfg.WorkerCount, err = parsePositiveInt("WORKER_COUNT", defaultWorkerCount); err != nil {
		return Config{}, err
	}
	if cfg.SchedulerTick, err = parsePositiveDuration("SCHEDULER_TICK", defaultSchedulerTick); err != nil {
		return Config{}, err
	}
	if cfg.AllowPrivateIPs, err = parseBool("ALLOW_PRIVATE_IPS", false); err != nil {
		return Config{}, err
	}
	if cfg.NotifyConcurrency, err = parsePositiveInt("NOTIFY_CONCURRENCY", defaultNotifyConcurrency); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func parsePositiveInt(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s must be a positive integer, got %q", key, raw)
	}
	return n, nil
}

func parsePositiveDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration, got %q", key, raw)
	}
	return d, nil
}

func parseBool(key string, fallback bool) (bool, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean, got %q", key, raw)
	}
	return b, nil
}
