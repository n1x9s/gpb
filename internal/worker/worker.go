// Package worker schedules leased jobs. Business transitions are owned by the pipeline service.
package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/service"
)

type Queue interface {
	Claim(context.Context, time.Duration) (domain.Job, error)
	Renew(context.Context, domain.Job, time.Duration) (bool, error)
}

type Worker struct {
	Queue    Queue
	Pipeline *service.Pipeline
	Lease    time.Duration
}

func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		worked, err := w.Next(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("Обработка очереди", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w Worker) Next(ctx context.Context) (bool, error) {
	j, err := w.Queue.Claim(ctx, w.Lease)
	if errors.Is(err, domain.ErrQueueEmpty) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	attempt, cancel := context.WithTimeout(ctx, 240*time.Second)
	defer cancel()
	stop := make(chan struct{})
	defer close(stop)
	go w.heartbeat(attempt, j, cancel, stop)
	start := time.Now()
	result, cause := w.Pipeline.Execute(attempt, j)
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	duration := time.Since(start)
	err = w.Pipeline.Finish(ctx, j, result, cause, duration)
	if errors.Is(err, domain.ErrLease) {
		return true, nil
	}
	if err == nil {
		slog.Info("Шаг обработки", "task_id", j.ID, "step", j.Step, "attempt", j.Attempt, "duration_ms", duration.Milliseconds(), "success", cause == nil)
	}
	return true, err
}

func (w Worker) heartbeat(ctx context.Context, j domain.Job, cancel context.CancelFunc, stop <-chan struct{}) {
	tick := time.NewTicker(max(w.Lease/4, time.Millisecond))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case <-tick.C:
			owned, err := w.Queue.Renew(ctx, j, w.Lease)
			if err != nil || !owned {
				cancel()
				return
			}
		}
	}
}

func (w Worker) Reconcile(ctx context.Context) {
	var cursor string
	for ctx.Err() == nil {
		next, err := w.Pipeline.ReconcilePage(ctx, cursor, 32)
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Warn("Сверка архива", "error", err)
		} else {
			cursor = next
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
