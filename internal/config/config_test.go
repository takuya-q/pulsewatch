package config

import (
	"testing"
	"time"
)

func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/pulsewatch")
	t.Setenv("JWT_SECRET", "super-secret-key-1234")
}

func TestLoad_Defaults(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("WORKER_COUNT", "")
	t.Setenv("SCHEDULER_TICK", "")
	t.Setenv("ALLOW_PRIVATE_IPS", "")
	t.Setenv("NOTIFY_CONCURRENCY", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("expected HTTPAddr :8080, got %q", cfg.HTTPAddr)
	}
	if cfg.WorkerCount != 8 {
		t.Errorf("expected WorkerCount 8, got %d", cfg.WorkerCount)
	}
	if cfg.SchedulerTick != 2*time.Second {
		t.Errorf("expected SchedulerTick 2s, got %s", cfg.SchedulerTick)
	}
	if cfg.AllowPrivateIPs {
		t.Error("expected AllowPrivateIPs false by default")
	}
	if cfg.NotifyConcurrency != 10 {
		t.Errorf("expected NotifyConcurrency 10, got %d", cfg.NotifyConcurrency)
	}
}

func TestLoad_CustomValues(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("HTTP_ADDR", ":9090")
	t.Setenv("WORKER_COUNT", "16")
	t.Setenv("SCHEDULER_TICK", "500ms")
	t.Setenv("ALLOW_PRIVATE_IPS", "true")
	t.Setenv("NOTIFY_CONCURRENCY", "4")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPAddr != ":9090" || cfg.WorkerCount != 16 || cfg.SchedulerTick != 500*time.Millisecond || !cfg.AllowPrivateIPs || cfg.NotifyConcurrency != 4 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoad_ValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{
			name: "missing DATABASE_URL",
			env:  map[string]string{"DATABASE_URL": "", "JWT_SECRET": "super-secret-key-1234"},
		},
		{
			name: "short JWT_SECRET",
			env:  map[string]string{"DATABASE_URL": "postgres://db", "JWT_SECRET": "short"},
		},
		{
			name: "invalid WORKER_COUNT",
			env:  map[string]string{"DATABASE_URL": "postgres://db", "JWT_SECRET": "super-secret-key-1234", "WORKER_COUNT": "0"},
		},
		{
			name: "invalid SCHEDULER_TICK",
			env:  map[string]string{"DATABASE_URL": "postgres://db", "JWT_SECRET": "super-secret-key-1234", "SCHEDULER_TICK": "-1s"},
		},
		{
			name: "invalid ALLOW_PRIVATE_IPS",
			env:  map[string]string{"DATABASE_URL": "postgres://db", "JWT_SECRET": "super-secret-key-1234", "ALLOW_PRIVATE_IPS": "maybe"},
		},
		{
			name: "invalid NOTIFY_CONCURRENCY",
			env:  map[string]string{"DATABASE_URL": "postgres://db", "JWT_SECRET": "super-secret-key-1234", "NOTIFY_CONCURRENCY": "abc"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := Load(); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
