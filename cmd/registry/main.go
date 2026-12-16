package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/config"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/service"
	"github.com/n1x9s/gpb/internal/storage"
	"github.com/n1x9s/gpb/internal/transport/httpapi"
	"github.com/n1x9s/gpb/internal/worker"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("Остановка сервиса", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 1 || (args[0] != "api" && args[0] != "worker") {
		return fmt.Errorf("ожидается registry api или registry worker")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := postgres.New(pool)
	if err = repo.Migrate(ctx); err != nil {
		return err
	}
	archive := storage.Directory{Root: cfg.FilesDir}
	catalog := service.Initiatives{Repo: repo}
	if cfg.SeedFile != "" {
		file, err := os.Open(cfg.SeedFile)
		if err != nil {
			return err
		}
		err = catalog.Import(ctx, file)
		file.Close()
		if err != nil {
			return fmt.Errorf("стартовый реестр: %w", err)
		}
	}
	if args[0] == "api" {
		server, err := httpapi.New(catalog, service.Files{Repo: repo, Archive: archive}, service.Tasks{Repo: repo}, repo.Ping, cfg.Accounts)
		if err != nil {
			return err
		}
		return serve(ctx, cfg.ListenAddr, server.Handler())
	}
	model := checks.Model{BaseURL: cfg.ModelURL, Model: cfg.ModelName, Key: cfg.ModelKey}
	precheck := checks.Adapter{Dir: cfg.PrecheckDir, Python: cfg.PrecheckPy, Timeout: 60 * time.Second}
	pipeline := &service.Pipeline{Repo: repo, Archive: archive, Analyzer: model, Precheck: precheck, ModelName: cfg.ModelName, MaxAttempts: 3, ManualReviewWithoutAI: cfg.ManualReviewWithoutAI}
	jobs := worker.Worker{Queue: repo, Pipeline: pipeline, Lease: time.Minute}
	slog.Info("Воркер запущен", "concurrency", cfg.Workers, "model_configured", cfg.ModelURL != "" && cfg.ModelName != "")
	var group sync.WaitGroup
	group.Go(func() { jobs.Reconcile(ctx) })
	for range cfg.Workers {
		group.Go(func() { jobs.Run(ctx) })
	}
	group.Wait()
	return nil
}

func serve(ctx context.Context, addr string, handler http.Handler) error {
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 70 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := server.Shutdown(stop); err != nil {
			slog.Error("Завершение HTTP-сервера", "error", err)
		}
	}()
	slog.Info("API запущен", "address", addr)
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		<-finished
		return nil
	}
	return err
}
