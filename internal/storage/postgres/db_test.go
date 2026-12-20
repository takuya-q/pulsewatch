package postgres

import (
	"strings"
	"testing"
)

func TestLoadMigrations(t *testing.T) {
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(migrations) == 0 {
		t.Fatal("expected at least one embedded migration")
	}

	first := migrations[0]
	if first.version != "migrations/001_init.sql" {
		t.Fatalf("expected first migration migrations/001_init.sql, got %q", first.version)
	}
	if strings.TrimSpace(first.sql) == "" {
		t.Fatal("expected non-empty migration SQL")
	}

	requiredTokens := []string{
		"CREATE TABLE users",
		"CREATE TABLE monitors",
		"CREATE TABLE check_results",
		"CREATE TABLE incidents",
		"idx_check_results_monitor_time",
		"idx_monitors_due",
		"uq_incidents_open_monitor",
	}
	for _, token := range requiredTokens {
		if !strings.Contains(first.sql, token) {
			t.Errorf("migration %s missing expected token %q", first.version, token)
		}
	}
}
