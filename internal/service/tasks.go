package service

import (
	"context"
	"strings"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

type Tasks struct{ Repo postgres.Tasks }
type Rerun struct {
	Revision *int64 `json:"expected_revision"`
}

func (s Tasks) Rerun(ctx context.Context, r domain.Request, version string, in Rerun) (domain.Accepted, error) {
	var empty domain.Accepted
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.Accepted, error) {
		id, err := tx.VersionInitiative(ctx, version)
		if err != nil {
			return empty, err
		}
		c, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		if !r.User.CanReadFile(c.Owner) {
			return empty, domain.ErrForbidden
		}
		if c.Version != version || (in.Revision != nil && *in.Revision != c.Revision) {
			return empty, domain.ErrRevision
		}
		run, err := tx.NewRun(ctx, c.Card, version, r.User.ID, "precheck")
		if err != nil {
			return empty, err
		}
		if err = tx.SetCurrentRun(ctx, id, run); err != nil {
			return empty, err
		}
		if err = tx.Checkpoint(ctx, run, "intake", map[string]string{"reused_version_id": version}); err != nil {
			return empty, err
		}
		return domain.Accepted{Task: run, Version: version, Status: "queued", URL: "/api/v1/tasks/" + run}, audit(ctx, tx, r, id, version, run, "check_requested", "Запрошена новая проверка сохранённой версии.", nil)
	})
}

func (s Tasks) Get(ctx context.Context, u domain.User, id string, completed bool) (*domain.TaskDetail, error) {
	v, err := s.Repo.Task(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.Draft && !u.CanReadFile(v.Owner) {
		return nil, domain.ErrForbidden
	}
	if completed && v.Status != "completed" {
		return nil, domain.NewError(domain.Conflict, "result_not_ready", "Итог пока отсутствует. Состояние и причина технического сбоя доступны в карточке задачи.")
	}
	return v.Data, nil
}

func (s Tasks) Logs(ctx context.Context, u domain.User, id string) ([]domain.AuditEntry, error) {
	v, err := s.Repo.Logs(ctx, id)
	if err != nil {
		return nil, err
	}
	if !u.CanReadFile(v.Owner) {
		return nil, domain.ErrForbidden
	}
	return v.Data, nil
}

func (s Tasks) Retry(ctx context.Context, r domain.Request, run string) (domain.Accepted, error) {
	var empty domain.Accepted
	return command(ctx, s.Repo, r, run, func(tx postgres.Tx) (domain.Accepted, error) {
		state, err := tx.LockRun(ctx, run)
		if err != nil {
			return empty, err
		}
		if !r.User.CanReadFile(state.Owner) {
			return empty, domain.ErrForbidden
		}
		if state.Status != "failed" || state.ErrorCode == "base_version_conflict" {
			return empty, domain.NewError(domain.Conflict, "retry_unavailable", "Повтор доступен после технического сбоя. При конфликте версий загрузите объединённый файл.")
		}
		if err = tx.ResetRun(ctx, run); err != nil {
			return empty, err
		}
		return domain.Accepted{Task: run, Status: "queued", Step: state.Step}, audit(ctx, tx, r, state.Initiative, state.Version, run, "resumed", "Проверка продолжится с шага "+state.Step, nil)
	})
}

func (s Tasks) Review(ctx context.Context, r domain.Request, id string, in domain.Review) (domain.ReviewResult, error) {
	var empty domain.ReviewResult
	if !r.User.CanReview() {
		return empty, domain.ErrForbidden
	}
	if in.Run == "" {
		in.Run = in.Result
	}
	if in.Revision == nil || !domain.ValidID(in.Version) || !domain.ValidID(in.Run) || (in.Result != "" && in.Result != in.Run) || (in.Decision != "approved" && in.Decision != "changes_requested") || (in.Decision == "changes_requested" && strings.TrimSpace(in.Comment) == "") {
		return empty, domain.NewError(domain.Unprocessable, "invalid_review", "Укажите версию, задачу, ревизию, решение и причину возврата на доработку.")
	}
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.ReviewResult, error) {
		c, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		if c.Version != in.Version || c.Run != in.Run || c.Revision != *in.Revision {
			return empty, domain.ErrRevision
		}
		finished, err := tx.Completed(ctx, in.Run)
		if err != nil {
			return empty, err
		}
		if !finished {
			return empty, domain.NewError(domain.Conflict, "result_not_ready", "Дождитесь заключения по этой версии.")
		}
		runCard, precheckStatus, err := tx.RunReviewState(ctx, in.Run)
		if err != nil {
			return empty, err
		}
		if !sameCardSnapshot(runCard, c.Card) {
			return empty, domain.NewError(domain.Conflict, "snapshot_stale", "Карточка изменилась после запуска проверки. Выполните новую проверку актуальной карточки.")
		}
		if precheckStatus != "" && precheckStatus != "ready_for_ai" {
			return empty, domain.NewError(domain.Conflict, "precheck_not_ready", "Предварительная проверка ещё не разрешает следующий этап.")
		}
		review, err := tx.InsertReview(ctx, c, in, r.User.ID)
		if err != nil {
			return empty, err
		}
		return domain.ReviewResult{ID: review, Revision: c.Revision + 1}, audit(ctx, tx, r, id, c.Version, c.Run, "review_recorded", "Сохранено решение проверяющего.", map[string]string{"decision": in.Decision, "review_id": review})
	})
}
