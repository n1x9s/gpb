package service

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

// Role transfer is a local demo policy, not an approved bank permission matrix.
func (s Initiatives) TransferRole(ctx context.Context, req domain.Request, id string, in domain.RoleTransferInput) (domain.EditResult, error) {
	var empty domain.EditResult
	in.TargetID = strings.TrimSpace(in.TargetID)
	in.Reason = strings.TrimSpace(in.Reason)
	if (in.Role != "validator" && in.Role != "executor") || in.TargetID == "" || in.Reason == "" || utf8.RuneCountInString(in.Reason) > 1000 || in.Revision == nil {
		return empty, domain.NewError(domain.Unprocessable, "invalid_role_transfer", "Укажите назначенную роль, получателя, причину до 1000 символов и ревизию карточки.")
	}
	return command(ctx, s.Repo, req, in, func(tx postgres.Tx) (domain.EditResult, error) {
		card, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		if !req.User.CanWrite(card.Owner) {
			return empty, domain.ErrForbidden
		}
		if card.Revision != *in.Revision {
			return empty, domain.ErrRevision
		}
		current := &card.ExecutorID
		if in.Role == "validator" {
			current = &card.ReviewerID
			if in.TargetID == card.Owner {
				return empty, domain.NewError(domain.Unprocessable, "self_review_forbidden", "Автор не может быть валидатором своей инициативы.")
			}
			clarified, err := tx.HasHumanClarification(ctx, id)
			if err != nil {
				return empty, err
			}
			if clarified {
				return empty, domain.NewError(domain.Conflict, "validator_transfer_after_clarification", "После запроса уточнения валидатор сохраняется.")
			}
		}
		if *current == "" {
			return empty, domain.NewError(domain.Conflict, "role_not_assigned", "Сначала назначьте участника этой роли.")
		}
		if *current == in.TargetID {
			return empty, domain.NewError(domain.Unprocessable, "same_role_holder", "Новый участник совпадает с текущим.")
		}
		previous := *current
		*current = in.TargetID
		if err = tx.UpdateCard(ctx, card.Card); err != nil {
			return empty, err
		}
		revision := card.Revision + 1
		details := map[string]string{"role": in.Role, "from_id": previous, "to_id": in.TargetID, "reason": in.Reason, "revision": strconv.FormatInt(revision, 10)}
		if err = audit(ctx, tx, req, id, card.Version, "", "role_transferred", "Передана ответственность по инициативе.", details); err != nil {
			return empty, err
		}
		return domain.EditResult{ID: id, Revision: revision}, nil
	})
}

func (s Initiatives) RoleTransfers(ctx context.Context, user domain.User, id string, page domain.Page) ([]domain.RoleTransfer, error) {
	if _, err := s.Detail(ctx, user, id); err != nil {
		return nil, err
	}
	a, err := s.Repo.Access(ctx, id, user)
	if err != nil {
		return nil, err
	}
	if !a.Sensitive(user) && user.Role != domain.Manager {
		return nil, domain.ErrForbidden
	}
	return s.Repo.RoleTransfers(ctx, id, user, page)
}
