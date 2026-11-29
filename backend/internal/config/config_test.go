package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/recoverx?sslmode=disable")
	t.Setenv("JWT_SECRET", "super-secret-key-12345")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error loading config: %v", err)
	}

	if cfg.DatabaseURL != "postgres://user:pass@localhost:5432/recoverx?sslmode=disable" {
		t.Errorf("unexpected DatabaseURL: %s", cfg.DatabaseURL)
	}
	if cfg.JWTSecret != "super-secret-key-12345" {
		t.Errorf("unexpected JWTSecret: %s", cfg.JWTSecret)
	}
	if cfg.Port != "8080" {
		t.Errorf("expected default Port '8080', got %s", cfg.Port)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("expected default LogLevel 'info', got %s", cfg.LogLevel)
	}
	if cfg.Environment != "development" {
		t.Errorf("expected default Environment 'development', got %s", cfg.Environment)
	}
	if cfg.MigrationsPath != "migrations" {
		t.Errorf("expected default MigrationsPath 'migrations', got %s", cfg.MigrationsPath)
	}

	expectedEtcd := []string{"127.0.0.1:2379"}
	if !reflect.DeepEqual(cfg.EtcdEndpoints, expectedEtcd) {
		t.Errorf("expected default EtcdEndpoints %v, got %v", expectedEtcd, cfg.EtcdEndpoints)
	}
}

func TestLoadMissingDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("JWT_SECRET", "secret")

	cfg, err := Load()
	if err == nil {
		t.Fatal("expected error when DATABASE_URL is missing, got nil")
	}
	if !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Errorf("expected error message to mention DATABASE_URL, got: %v", err)
	}
	if cfg != nil {
		t.Errorf("expected nil config on error, got %v", cfg)
	}
}

func TestLoadMissingJWTSecret(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost:5432/recoverx")
	t.Setenv("JWT_SECRET", "")

	cfg, err := Load()
	if err == nil {
		t.Fatal("expected error when JWT_SECRET is missing, got nil")
	}
	if !strings.Contains(err.Error(), "JWT_SECRET is required") {
		t.Errorf("expected error message to mention JWT_SECRET, got: %v", err)
	}
	if cfg != nil {
		t.Errorf("expected nil config on error, got %v", cfg)
	}
}

func TestLoadEtcdEndpoints(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost:5432/recoverx")
	t.Setenv("JWT_SECRET", "secret")
	t.Setenv("ETCD_ENDPOINTS", "10.0.0.1:2379, 10.0.0.2:2379,10.0.0.3:2379")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error loading config: %v", err)
	}

	expected := []string{"10.0.0.1:2379", "10.0.0.2:2379", "10.0.0.3:2379"}
	if !reflect.DeepEqual(cfg.EtcdEndpoints, expected) {
		t.Errorf("expected %v, got %v", expected, cfg.EtcdEndpoints)
	}
}
