package service

import (
	"context"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"strings"
	"unicode/utf8"
)

func (s Initiatives) Messages(ctx context.Context, user domain.User, id string, page domain.Page) ([]domain.Message, error) {
	// Detail is the existing initiative visibility boundary.
	if _, err := s.Detail(ctx, user, id); err != nil {
		return nil, err
	}
	return s.Repo.Messages(ctx, id, user, page)
}
func (s Initiatives) AddMessage(ctx context.Context, req domain.Request, id string, in domain.NewMessage) (domain.Message, error) {
	var empty domain.Message
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || utf8.RuneCountInString(in.Text) > 4000 {
		return empty, domain.NewError(domain.Unprocessable, "invalid_message", "Сообщение должно содержать от 1 до 4000 символов.")
	}
	if in.VersionID != "" && !domain.ValidID(in.VersionID) {
		return empty, domain.NewError(domain.Unprocessable, "invalid_version", "Укажите текущую версию инициативы.")
	}
	if _, err := s.Detail(ctx, req.User, id); err != nil {
		return empty, err
	}
	return command(ctx, s.Repo, req, in, func(tx postgres.Tx) (domain.Message, error) {
		card, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		a, err := tx.Access(ctx, id, req.User)
		if err != nil {
			return empty, err
		}
		if !a.Sensitive(req.User) && req.User.Role != domain.Manager {
			return empty, domain.ErrForbidden
		}
		if card.Version != in.VersionID {
			return empty, domain.NewError(domain.Conflict, "message_version_changed", "Версия инициативы изменилась. Обновите карточку перед отправкой сообщения.")
		}
		out, err := tx.InsertMessage(ctx, id, card.Version, req.User.ID, in.Text)
		if err != nil {
			return empty, err
		}
		if err = audit(ctx, tx, req, id, card.Version, "", "message_created", "Добавлено сообщение в обсуждение.", nil); err != nil {
			return empty, err
		}
		return out, nil
	})
}
