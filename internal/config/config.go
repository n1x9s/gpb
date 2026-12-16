// Package config reads process settings shared by the API and worker.
package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	DatabaseURL           string
	FilesDir              string
	SeedFile              string
	Accounts              string
	ListenAddr            string
	Workers               int
	ModelURL              string
	ModelName             string
	ModelKey              string
	PrecheckDir           string
	PrecheckPy            string
	ManualReviewWithoutAI bool
}

func Load() (Config, error) {
	cfg := Config{
		DatabaseURL: os.Getenv("DATABASE_URL"),
		FilesDir:    env("FILES_DIR", "./var/files"),
		SeedFile:    os.Getenv("SEED_FILE"),
		Accounts:    env("APP_USERS", "author:author:demo-author,reviewer:reviewer:demo-reviewer,manager:manager:demo-manager"),
		ListenAddr:  env("LISTEN_ADDR", ":8080"),
		ModelURL:    os.Getenv("LLM_BASE_URL"),
		ModelName:   os.Getenv("LLM_MODEL"),
		ModelKey:    os.Getenv("LLM_API_KEY"),
		PrecheckDir: env("PRECHECK_ADAPTER_DIR", "python-adapter"),
		PrecheckPy:  env("PRECHECK_PYTHON", "python3"),
	}
	if raw := os.Getenv("MANUAL_REVIEW_WITHOUT_AI"); raw != "" {
		manual, err := strconv.ParseBool(raw)
		if err != nil {
			return cfg, fmt.Errorf("MANUAL_REVIEW_WITHOUT_AI должен быть true или false")
		}
		cfg.ManualReviewWithoutAI = manual
	}
	// An empty connection string lets pgx use the standard PG* settings from Compose.
	if cfg.DatabaseURL == "" && os.Getenv("PGHOST") == "" {
		cfg.DatabaseURL = "postgres://gpb:gpb@localhost:5432/gpb?sslmode=disable"
	}
	workers, err := strconv.Atoi(env("WORKERS", "2"))
	if err != nil || workers < 1 || workers > 16 {
		return cfg, fmt.Errorf("WORKERS должен быть от 1 до 16")
	}
	cfg.Workers = workers
	return cfg, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
