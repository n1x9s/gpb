package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/registry"
)

func env(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("Остановка сервиса", "error", err)
		os.Exit(1)
	}
}
func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if len(os.Args) != 2 {
		return fmt.Errorf("ожидается registry api или registry worker")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" && os.Getenv("PGHOST") == "" {
		dsn = "postgres://gpb:gpb@localhost:5432/gpb?sslmode=disable"
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	s := registry.Store{DB: pool, Files: env("FILES_DIR", "./var/files")}
	if err = s.Migrate(ctx); err != nil {
		return err
	}
	if err = s.Seed(ctx, os.Getenv("SEED_FILE")); err != nil {
		return err
	}
	switch os.Args[1] {
	case "api":
		server, err := registry.NewServer(s, env("APP_USERS", "author:author:demo-author,reviewer:reviewer:demo-reviewer,manager:manager:demo-manager"))
		if err != nil {
			return err
		}
		httpd := http.Server{Addr: env("LISTEN_ADDR", ":8080"), Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 70 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
		go func() {
			<-ctx.Done()
			stop, done := context.WithTimeout(context.Background(), 8*time.Second)
			defer done()
			_ = httpd.Shutdown(stop)
		}()
		slog.Info("API запущен", "address", httpd.Addr)
		err = httpd.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case "worker":
		count, err := strconv.Atoi(env("WORKERS", "2"))
		if err != nil || count < 1 || count > 16 {
			return fmt.Errorf("WORKERS должен быть от 1 до 16")
		}
		worker := registry.Worker{Store: s, Model: checks.Model{BaseURL: os.Getenv("LLM_BASE_URL"), Model: os.Getenv("LLM_MODEL"), Key: os.Getenv("LLM_API_KEY")}, Lease: 60 * time.Second, MaxAttempts: 3}
		slog.Info("Worker запущен", "concurrency", count, "model_configured", worker.Model.BaseURL != "" && worker.Model.Model != "")
		done := make(chan struct{}, count+1)
		go func() { worker.Reconcile(ctx); done <- struct{}{} }()
		for range count {
			go func() { worker.Run(ctx); done <- struct{}{} }()
		}
		for range count + 1 {
			<-done
		}
		return nil
	default:
		return fmt.Errorf("неизвестный режим %s", os.Args[1])
	}
}
