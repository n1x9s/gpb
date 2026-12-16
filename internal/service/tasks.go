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
		a, err := tx.Access(ctx, id, r.User)
		if err != nil {
			return empty, err
		}
		if !r.User.CanWrite(c.Owner) && !a.CanReview {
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
	a, err := s.Repo.Access(ctx, v.Data.InitiativeID, u)
	if err != nil {
		return nil, err
	}
	if !a.Visible(u) || (v.Draft && !a.Sensitive(u)) {
		return nil, domain.ErrForbidden
	}
	if a.ObserverOnly(u) {
		if completed {
			return nil, domain.ErrForbidden
		}
		v.Data.Finance = nil
		v.Data.Novelty = nil
		v.Data.ResultID = nil
		v.Data.ErrorMessage = nil
	}
	if completed && v.Status != "completed" {
		return nil, domain.NewError(domain.Conflict, "result_not_ready", "Итог пока отсутствует. Состояние и причина технического сбоя доступны в карточке задачи.")
	}
	if !u.CanViewAll() {
		v.Data.Novelty = redactNovelty(v.Data.Novelty)
	}
	return v.Data, nil
}

func (s Tasks) Logs(ctx context.Context, u domain.User, id string) ([]domain.AuditEntry, error) {
	v, err := s.Repo.Logs(ctx, id)
	if err != nil {
		return nil, err
	}
	a, err := s.Repo.Access(ctx, v.Initiative, u)
	if err != nil {
		return nil, err
	}
	if !a.Sensitive(u) {
		return nil, domain.ErrForbidden
	}
	if !u.CanViewAll() {
		for i := range v.Data {
			v.Data[i].Details = redactLogDetails(v.Data[i].Details)
		}
	}
	return v.Data, nil
}

func (s Tasks) Retry(ctx context.Context, r domain.Request, run string) (domain.Accepted, error) {
	var empty domain.Accepted
	return command(ctx, s.Repo, r, run, func(tx postgres.Tx) (domain.Accepted, error) {
		initiativeID, err := tx.RunInitiative(ctx, run)
		if err != nil {
			return empty, err
		}
		card, err := tx.LockCard(ctx, initiativeID)
		if err != nil {
			return empty, err
		}
		a, err := tx.Access(ctx, initiativeID, r.User)
		if err != nil {
			return empty, err
		}
		if !r.User.CanWrite(card.Owner) && !a.CanReview {
			return empty, domain.ErrForbidden
		}
		state, err := tx.LockRun(ctx, run)
		if err != nil {
			return empty, err
		}
		if state.Status != "failed" || state.ErrorCode == "base_version_conflict" {
			return empty, domain.NewError(domain.Conflict, "retry_unavailable", "Повтор доступен после технического сбоя. При конфликте версий загрузите объединённый файл.")
		}
		if state.Step == "publish" {
			if !r.User.CanWrite(card.Owner) {
				return empty, domain.ErrForbidden
			}
			safe, err := tx.PendingPublishRetrySafe(ctx, state.Version, card.Version)
			if err != nil {
				return empty, err
			}
			if !safe {
				return empty, domain.NewError(domain.Conflict, "retry_stale", "Черновик устарел после новой загрузки или смены версии.")
			}
		} else if card.Run != run || card.Version != state.Version {
			return empty, domain.NewError(domain.Conflict, "retry_stale", "Повтор доступен только для текущей версии и задачи.")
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
	if in.ReviewMode == "" {
		in.ReviewMode = "ai"
	}
	if in.ReviewMode != "ai" && in.ReviewMode != "manual_without_ai" {
		return empty, domain.NewError(domain.Unprocessable, "invalid_review_mode", "Неизвестный режим решения.")
	}
	if in.Revision == nil || !domain.ValidID(in.Version) || !domain.ValidID(in.Run) || (in.Result != "" && in.Result != in.Run) || (in.Decision != "approved" && in.Decision != "changes_requested") || (in.Decision == "changes_requested" && strings.TrimSpace(in.Comment) == "") {
		return empty, domain.NewError(domain.Unprocessable, "invalid_review", "Укажите версию, задачу, ревизию, решение и причину возврата на доработку.")
	}
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.ReviewResult, error) {
		c, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		if c.Owner == r.User.ID {
			return empty, domain.NewError(domain.Forbidden, "self_review_forbidden", "Автор не может проверять свою инициативу.")
		}
		a, err := tx.Access(ctx, id, r.User)
		if err != nil {
			return empty, err
		}
		if !a.CanReview {
			return empty, domain.NewError(domain.Forbidden, "reviewer_not_assigned", "Решение доступно назначенному валидатору.")
		}
		if c.Version != in.Version || c.Run != in.Run || c.Revision != *in.Revision {
			return empty, domain.ErrRevision
		}
		state, err := tx.LockRun(ctx, in.Run)
		if err != nil {
			return empty, err
		}
		if (in.ReviewMode == "manual_without_ai" && (state.Status != "waiting_manual_review" || state.Step != "manual_review")) || (in.ReviewMode == "ai" && state.Status != "completed") {
			return empty, domain.NewError(domain.Conflict, "result_not_ready", "Дождитесь заключения по этой версии.")
		}
		runCard, precheckStatus, err := tx.RunReviewState(ctx, in.Run)
		if err != nil {
			return empty, err
		}
		if !sameCardSnapshot(runCard, c.Card) {
			return empty, domain.NewError(domain.Conflict, "snapshot_stale", "Карточка изменилась после запуска проверки. Выполните новую проверку актуальной карточки.")
		}
		if (in.ReviewMode == "manual_without_ai" && precheckStatus != "ready_for_ai") || (in.ReviewMode == "ai" && precheckStatus != "" && precheckStatus != "ready_for_ai") {
			return empty, domain.NewError(domain.Conflict, "precheck_not_ready", "Предварительная проверка ещё не разрешает следующий этап.")
		}
		if state.AutoReturned {
			return empty, domain.NewError(domain.Conflict, "auto_returned", "Расчёт автоматически возвращён на доработку. Загрузите исправленную версию и дождитесь новой проверки.")
		}
		if in.ReviewMode == "ai" && in.Decision == "approved" &&
			(state.FinanceStatus == "insufficient_data" || state.FinanceStatus == "verification_error") && strings.TrimSpace(in.Comment) == "" {
			return empty, domain.NewError(domain.Unprocessable, "approval_reason_required", "Объясните, почему вы одобряете расчёт при наличии замечаний.")
		}
		// Recheck at the write boundary in case an active delegation just expired.
		a, err = tx.Access(ctx, id, r.User)
		if err != nil {
			return empty, err
		}
		if !a.CanReview {
			return empty, domain.NewError(domain.Forbidden, "reviewer_not_assigned", "Срок замещения истёк или доступ отозван.")
		}
		review, err := tx.InsertReview(ctx, c, in, r.User.ID)
		if err != nil {
			return empty, err
		}
		if in.ReviewMode == "manual_without_ai" {
			if err := tx.Advance(ctx, in.Run, "done", "manual_reviewed"); err != nil {
				return empty, err
			}
		}
		return domain.ReviewResult{ID: review, Revision: c.Revision + 1}, audit(ctx, tx, r, id, c.Version, c.Run, "review_recorded", "Сохранено решение проверяющего.", map[string]string{"decision": in.Decision, "review_id": review, "review_mode": in.ReviewMode})
	})
}
