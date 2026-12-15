package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/storage"
)

type Pipeline struct {
	Repo                  postgres.Pipeline
	Archive               storage.Archive
	Analyzer              checks.Analyzer
	Precheck              checks.PrecheckRunner
	ModelName             string
	MaxAttempts           int
	ManualReviewWithoutAI bool
}

type StepResult struct {
	Publication map[string]string
	Precheck    *checks.PrecheckResult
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
	case "precheck":
		if p.Precheck == nil {
			return result, nil
		}
		in, err := p.Repo.PrecheckInput(ctx, j.ID)
		if err != nil {
			return result, err
		}
		outcome, err := p.Precheck.Run(ctx, in)
		if err != nil {
			return result, err
		}
		result.Precheck = &outcome
	case "novelty":
		n, err := p.compareRegistry(ctx, j)
		if err != nil {
			return result, err
		}
		result.Novelty = &n
	case "finance":
		load := p.Repo.FinanceInput
		if p.Precheck == nil {
			load = p.Repo.FinanceInputWithoutPrecheck
		}
		c, b, err := load(ctx, j.ID)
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
	return p.Repo.WithinTx(ctx, func(tx postgres.Tx) error {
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
		advance := true
		model := ""
		var output any
		details := map[string]any{"step": j.Step, "attempt": j.Attempt, "duration_ms": duration.Milliseconds()}
		switch j.Step {
		case "publish":
			c, err := tx.LockCard(ctx, j.Initiative)
			if err != nil {
				return err
			}
			retry, err := tx.IsPublishRetry(ctx, j.ID)
			if err != nil {
				return err
			}
			if retry {
				safe, err := tx.PendingPublishRetrySafe(ctx, j.Version, c.Version)
				if err != nil {
					return err
				}
				if !safe {
					return p.failure(ctx, tx, j, checks.Invalid("retry_stale", "Черновик устарел после новой загрузки или смены версии."), duration)
				}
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
			nextStep := "novelty"
			if p.Precheck != nil {
				nextStep = "precheck"
			}
			status, next, output = "queued", nextStep, result.Publication
		case "precheck":
			if result.Precheck == nil {
				status, next = "queued", "novelty"
				break
			}
			pr := result.Precheck
			if err := tx.SavePrecheckResult(ctx, j.ID, pr.Public, pr.AIInput); err != nil {
				return err
			}
			details["status"] = pr.Status
			if pr.RulesVersion != "" {
				details["rules_version"] = pr.RulesVersion
			}
			switch pr.Status {
			case "ready_for_ai":
				output = pr.Public
				if p.ManualReviewWithoutAI {
					status, next = "waiting_manual_review", "manual_review"
				} else {
					status, next = "queued", "novelty"
				}
			case "needs_clarification":
				output = pr.Public
				if err := tx.WaitClarification(ctx, j.ID); err != nil {
					return err
				}
				advance = false
				status = "waiting_clarification"
			case "processing_failed":
				code, message := "precheck_failed", "Технически не удалось выполнить предварительную проверку."
				if pr.Error != nil {
					if pr.Error.Code != "" {
						code = pr.Error.Code
					}
					if pr.Error.Message != "" {
						message = pr.Error.Message
					}
				}
				details["code"] = code
				if err := tx.FailStep(ctx, j, "failed", code, message, 0); err != nil {
					return err
				}
				return tx.Audit(ctx, jobEvent(j, "precheck_failed", "Предварительная проверка завершилась техническим сбоем.", details))
			default:
				return checks.Invalid("invalid_precheck_result", "Некорректный статус предварительной проверки.")
			}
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
		if advance {
			if err = tx.Advance(ctx, j.ID, next, status); err != nil {
				return err
			}
		}
		return tx.Audit(ctx, jobEvent(j, "step_completed", "Завершён шаг "+j.Step, details))
	})
}

func (p *Pipeline) failure(ctx context.Context, tx postgres.Tx, j domain.Job, cause error, d time.Duration) error {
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
