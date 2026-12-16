package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

type Initiatives struct{ Repo postgres.Catalog }

func (s Initiatives) Create(ctx context.Context, r domain.Request, c domain.Card) (domain.EditResult, error) {
	var empty domain.EditResult
	if c.ID != "" {
		return empty, domain.NewError(domain.Invalid, "invalid_card", "ID присваивает сервис.")
	}
	if c.Stage == "" {
		c.Stage = "idea"
	}
	if err := c.Validate(); err != nil {
		return empty, domain.NewError(domain.Unprocessable, "invalid_card", err.Error())
	}
	if r.User.Role == domain.Manager {
		return empty, domain.ErrForbidden
	}
	if c.ReviewerID == r.User.ID {
		return empty, domain.NewError(domain.Unprocessable, "self_review_forbidden", "Автор не может быть валидатором своей инициативы.")
	}
	return command(ctx, s.Repo, r, c, func(tx postgres.Tx) (domain.EditResult, error) {
		id, err := tx.CreateCard(ctx, c, r.User.ID)
		if err != nil {
			return empty, err
		}
		if err = audit(ctx, tx, r, id, "", "", "initiative_created", "Карточка инициативы создана.", nil); err != nil {
			return empty, err
		}
		if c.ExecutorID != "" {
			if err = audit(ctx, tx, r, id, "", "", "executor_assigned", "Назначен исполнитель инициативы.", map[string]string{"previous_executor_id": "", "executor_id": c.ExecutorID}); err != nil {
				return empty, err
			}
		}
		return domain.EditResult{ID: id}, nil
	})
}

func (s Initiatives) Edit(ctx context.Context, r domain.Request, id string, in domain.EditCard) (domain.EditResult, error) {
	var empty domain.EditResult
	if in.Revision == nil {
		return empty, domain.NewError(domain.Invalid, "missing_revision", "Укажите expected_revision из карточки.")
	}
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.EditResult, error) {
		c, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		if !r.User.CanWrite(c.Owner) {
			return empty, domain.ErrForbidden
		}
		if c.Revision != *in.Revision {
			return empty, domain.ErrRevision
		}
		previousExecutor := c.ExecutorID
		for _, p := range []struct{ dst, src *string }{{&c.Title, in.Title}, {&c.Description, in.Description}, {&c.Department, in.Department}, {&c.Stage, in.Stage}, {&c.Process, in.Process}, {&c.ExpectedOutcome, in.ExpectedOutcome}} {
			if p.src != nil {
				*p.dst = *p.src
			}
		}
		if in.ReviewerID != nil {
			if c.ReviewerID != "" && *in.ReviewerID != c.ReviewerID {
				return empty, domain.NewError(domain.Conflict, "role_transfer_required", "Для передачи назначенной роли укажите получателя и причину.")
			}
			if *in.ReviewerID == c.Owner {
				return empty, domain.NewError(domain.Unprocessable, "self_review_forbidden", "Автор не может быть валидатором своей инициативы.")
			}
			c.ReviewerID = *in.ReviewerID
		}
		if in.ExecutorID != nil {
			if c.ExecutorID != "" && *in.ExecutorID != c.ExecutorID {
				return empty, domain.NewError(domain.Conflict, "role_transfer_required", "Для передачи назначенной роли укажите получателя и причину.")
			}
			c.ExecutorID = *in.ExecutorID
		}
		if err = c.Validate(); err != nil {
			return empty, domain.NewError(domain.Unprocessable, "invalid_card", err.Error())
		}
		if err = tx.UpdateCard(ctx, c.Card); err != nil {
			return empty, err
		}
		if err = audit(ctx, tx, r, c.ID, "", "", "initiative_updated", "Обновлены поля карточки.", nil); err != nil {
			return empty, err
		}
		if previousExecutor != c.ExecutorID {
			if err = audit(ctx, tx, r, c.ID, "", "", "executor_assigned", "Изменён исполнитель инициативы.", map[string]string{"previous_executor_id": previousExecutor, "executor_id": c.ExecutorID}); err != nil {
				return empty, err
			}
		}
		return domain.EditResult{ID: c.ID, Revision: c.Revision + 1}, nil
	})
}

func visibility(f domain.Filter, u domain.User) domain.Filter {
	f.VisibilityActor = u.ID
	f.ViewAll = u.CanViewAll()
	f.ViewerReviewer = u.Role == domain.Reviewer
	return f
}

func (s Initiatives) List(ctx context.Context, u domain.User, f domain.Filter, p domain.Page) (*domain.RegistryPage, error) {
	f = visibility(f, u)
	return s.Repo.List(ctx, f, p)
}

func (s Initiatives) Detail(ctx context.Context, u domain.User, id string) (*domain.CardDetail, error) {
	card, err := s.Repo.Detail(ctx, id, u.ID, u.CanReview(), u.CanViewAll())
	if err == nil && !u.CanViewAll() {
		card.Novelty = redactNovelty(card.Novelty)
	}
	return card, err
}

func (s Initiatives) History(ctx context.Context, u domain.User, id string, p domain.Page) ([]domain.VersionHistory, error) {
	items, err := s.Repo.History(ctx, id, u.ID, u.CanReview(), u.CanViewAll(), p)
	if err == nil && !u.CanViewAll() {
		for i := range items {
			for j := range items[i].Tasks {
				items[i].Tasks[j].Novelty = redactNovelty(items[i].Tasks[j].Novelty)
			}
		}
	}
	return items, err
}

func (s Initiatives) Analytics(ctx context.Context, u domain.User, f domain.Filter) (*domain.Analytics, error) {
	f = visibility(f, u)
	return s.Repo.Analytics(ctx, f)
}

func (s Initiatives) Import(ctx context.Context, input io.Reader) error {
	var items []struct {
		domain.Card
		ExternalID string `json:"external_id"`
	}
	if err := json.NewDecoder(input).Decode(&items); err != nil {
		return err
	}
	return s.Repo.WithinTx(ctx, func(tx postgres.Tx) error {
		for _, item := range items {
			if strings.TrimSpace(item.ExternalID) == "" {
				return fmt.Errorf("в стартовом наборе отсутствует external_id")
			}
			if err := item.Validate(); err != nil {
				return err
			}
			if err := tx.SeedCard(ctx, item.ExternalID, item.Card); err != nil {
				return err
			}
		}
		return nil
	})
}
