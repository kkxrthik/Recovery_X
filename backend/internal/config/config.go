package config

import (
	"errors"
	"os"
	"strings"
)

// Config holds all backend configuration loaded from environment variables.
type Config struct {
	DatabaseURL    string
	EtcdEndpoints  []string
	JWTSecret      string
	Port           string
	LogLevel       string
	Environment    string
	MigrationsPath string
}

// Load reads configuration from environment variables, sets defaults, and validates required fields.
func Load() (*Config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		return nil, errors.New("JWT_SECRET is required")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "info"
	}

	environment := os.Getenv("ENVIRONMENT")
	if environment == "" {
		environment = "development"
	}

	migrationsPath := os.Getenv("MIGRATIONS_PATH")
	if migrationsPath == "" {
		migrationsPath = "migrations"
	}

	var etcdEndpoints []string
	if rawEtcd := os.Getenv("ETCD_ENDPOINTS"); rawEtcd != "" {
		parts := strings.Split(rawEtcd, ",")
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				etcdEndpoints = append(etcdEndpoints, trimmed)
			}
		}
	}
	if len(etcdEndpoints) == 0 {
		etcdEndpoints = []string{"127.0.0.1:2379"}
	}

	return &Config{
		DatabaseURL:    databaseURL,
		EtcdEndpoints:  etcdEndpoints,
		JWTSecret:      jwtSecret,
		Port:           port,
		LogLevel:       logLevel,
		Environment:    environment,
		MigrationsPath: migrationsPath,
	}, nil
}
