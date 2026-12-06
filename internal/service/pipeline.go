package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository"
	"github.com/n1x9s/gpb/internal/storage"
)

type Analyzer interface {
	Novelty(context.Context, domain.Card, []domain.Card) (checks.Novelty, error)
	Finance(context.Context, domain.Card, checks.Book) (checks.Finance, error)
}

type Pipeline struct {
	Repo        repository.Pipeline
	Archive     storage.Archive
	Analyzer    Analyzer
	ModelName   string
	MaxAttempts int
}

type StepResult struct {
	Publication map[string]string
	Novelty     *checks.Novelty
	Finance     *checks.Finance
}

func (p *Pipeline) Execute(ctx context.Context, j domain.Job) (StepResult, error) {
	var result StepResult
	if j.Attempt > p.MaxAttempts {
		return result, checks.Invalid("retry_exhausted", "Исчерпаны попытки восстановления шага.")
	}
	switch j.Step {
	case "publish":
		f, b, err := p.Repo.Publication(ctx, j.Version)
		if err != nil {
			return result, err
		}
		if err = p.Archive.Publish(f.Key, f.Hash, b); err != nil {
			return result, err
		}
		result.Publication = map[string]string{"sha256": f.Hash, "storage_key": f.Key}
	case "novelty":
		n, err := p.compareRegistry(ctx, j)
		if err != nil {
			return result, err
		}
		result.Novelty = &n
	case "finance":
		c, b, err := p.Repo.FinanceInput(ctx, j.ID)
		if err != nil {
			return result, err
		}
		f, err := p.Analyzer.Finance(ctx, c, b)
		if err != nil {
			return result, err
		}
		result.Finance = &f
	default:
		return result, fmt.Errorf("неизвестный шаг %s", j.Step)
	}
	return result, nil
}

func (p *Pipeline) Finish(ctx context.Context, j domain.Job, result StepResult, cause error, duration time.Duration) error {
	return p.Repo.WithinTx(ctx, func(tx repository.Tx) error {
		owned, err := tx.OwnsLease(ctx, j)
		if err != nil {
			return err
		}
		if !owned {
			return domain.ErrLease
		}
		if cause != nil {
			return p.failure(ctx, tx, j, cause, duration)
		}
		status, next := "completed", "done"
		model := ""
		var output any
		details := map[string]any{"step": j.Step, "attempt": j.Attempt, "duration_ms": duration.Milliseconds()}
		switch j.Step {
		case "publish":
			c, err := tx.LockCard(ctx, j.Initiative)
			if err != nil {
				return err
			}
			base, err := tx.PublishVersion(ctx, j.Version)
			if err != nil {
				return err
			}
			if c.Version != base {
				if err = tx.Checkpoint(ctx, j.ID, j.Step, result.Publication); err != nil {
					return err
				}
				return p.failure(ctx, tx, j, checks.Invalid("base_version_conflict", "Параллельно появилась новая версия. Черновик сохранён. Объедините правки и загрузите файл на базе текущей версии."), duration)
			}
			if err = tx.ActivateVersion(ctx, j); err != nil {
				return err
			}
			status, next, output = "queued", "novelty", result.Publication
		case "novelty":
			n := result.Novelty
			output = n
			details["status"] = n.Status
			details["compared"] = n.Compared
			details["matches"] = n.Matches
			details["source"] = n.Source
			if n.Compared > 0 {
				model = p.ModelName
			}
			var block *string
			if n.Status == "similar" {
				reason := "similar_initiatives"
				block = &reason
			} else {
				status, next = "queued", "finance"
			}
			if err = tx.SaveNovelty(ctx, j.ID, *n, block); err != nil {
				return err
			}
		case "finance":
			f := result.Finance
			output = f
			model = p.ModelName
			details["status"] = f.Status
			details["source"] = f.Source
			var issues []checks.Finding
			for i := range f.Checks {
				f.Checks[i].ID = domain.NewID()
				if v := f.Checks[i]; v.Outcome == "missing" || v.Outcome == "error" {
					issues = append(issues, v)
				}
			}
			details["findings"] = issues
			if err = tx.SaveFinance(ctx, j.ID, *f); err != nil {
				return err
			}
		}
		if model != "" {
			details["model"] = model
			details["method"] = checks.MethodVersion
		}
		if err = tx.Checkpoint(ctx, j.ID, j.Step, map[string]any{"output": output, "model": model, "method": checks.MethodVersion}); err != nil {
			return err
		}
		if err = tx.Advance(ctx, j.ID, next, status); err != nil {
			return err
		}
		return tx.Audit(ctx, jobEvent(j, "step_completed", "Завершён шаг "+j.Step, details))
	})
}

func (p *Pipeline) failure(ctx context.Context, tx repository.Tx, j domain.Job, cause error, d time.Duration) error {
	var problem *checks.Problem
	var app *domain.Error
	if !errors.As(cause, &problem) {
		if errors.As(cause, &app) {
			problem = checks.Invalid(app.Code, app.Message)
		} else {
			problem = &checks.Problem{Code: "processing_unavailable", Message: "Технический сбой обработки. Завершённые шаги сохранены.", Temporary: true}
			slog.Error("Ошибка зависимости", "task_id", j.ID, "step", j.Step, "error", cause)
		}
	}
	status, name := "failed", "technical_failure"
	if problem.Temporary && j.Attempt < p.MaxAttempts {
		status, name = "queued", "step_retry"
	}
	if err := tx.FailStep(ctx, j, status, problem.Code, problem.Message, time.Duration(j.Attempt*j.Attempt*2)*time.Second); err != nil {
		return err
	}
	return tx.Audit(ctx, jobEvent(j, name, problem.Message, map[string]any{"step": j.Step, "code": problem.Code, "attempt": j.Attempt, "duration_ms": d.Milliseconds()}))
}

func jobEvent(j domain.Job, name, message string, details any) domain.Event {
	return domain.Event{Initiative: j.Initiative, Version: j.Version, Run: j.ID, Actor: "worker", Name: name, Message: message, Details: details}
}
