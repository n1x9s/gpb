package service

import (
	"context"
	"sort"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

func (s Initiatives) Delegations(ctx context.Context, u domain.User) ([]domain.Delegation, error) {
	return s.Repo.Delegations(ctx, u)
}
func (s Initiatives) CreateDelegation(ctx context.Context, req domain.Request, in domain.NewDelegation) (domain.Delegation, error) {
	var empty domain.Delegation
	in.To = strings.TrimSpace(in.To)
	in.Scope = strings.TrimSpace(in.Scope)
	in.Reason = strings.TrimSpace(in.Reason)
	in.Timezone = strings.TrimSpace(in.Timezone)
	if in.To == "" || in.To == req.User.ID || (in.Role != "validator" && in.Role != "reader" && in.Role != "lead" && in.Role != "admin") || in.Scope == "" || in.Reason == "" || utf8.RuneCountInString(in.Reason) > 1000 || in.Start.IsZero() || !in.Start.Before(in.End) {
		return empty, domain.NewError(domain.Unprocessable, "invalid_delegation", "Укажите получателя, роль, область, срок и причину.")
	}
	if in.Timezone == "" || in.Timezone == "Local" {
		return empty, domain.NewError(domain.Unprocessable, "invalid_timezone", "Укажите часовой пояс IANA.")
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return empty, domain.NewError(domain.Unprocessable, "invalid_timezone", "Укажите часовой пояс IANA.")
	}
	return command(ctx, s.Repo, req, in, func(tx postgres.Tx) (domain.Delegation, error) {
		allowed, err := tx.CanGrant(ctx, req.User, in.Role, in.Scope)
		if err != nil {
			return empty, err
		}
		if !allowed {
			return empty, domain.ErrForbidden
		}
		out, err := tx.InsertDelegation(ctx, req.User, in)
		if err != nil {
			return empty, err
		}
		if err = audit(ctx, tx, req, "", "", "", "delegation_created", "Создано замещение.", map[string]string{"delegation_id": out.ID, "to": out.To, "role": out.Role, "scope": out.Scope}); err != nil {
			return empty, err
		}
		return out, nil
	})
}
func (s Initiatives) RevokeDelegation(ctx context.Context, req domain.Request, id string) (map[string]bool, error) {
	return command(ctx, s.Repo, req, id, func(tx postgres.Tx) (map[string]bool, error) {
		if err := tx.RevokeDelegation(ctx, id, req.User); err != nil {
			return nil, err
		}
		if err := audit(ctx, tx, req, "", "", "", "delegation_revoked", "Замещение отозвано.", map[string]string{"delegation_id": id}); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	})
}
func (s Initiatives) Observers(ctx context.Context, u domain.User, id string) ([]string, error) {
	a, err := s.Repo.Access(ctx, id, u)
	if err != nil {
		return nil, err
	}
	if !a.Visible(u) {
		return nil, domain.ErrForbidden
	}
	return s.Repo.Observers(ctx, id, u)
}
func (s Initiatives) SetObservers(ctx context.Context, req domain.Request, id string, in domain.ObserverUpdate) (domain.EditResult, error) {
	var empty domain.EditResult
	if in.Revision == nil || in.Items == nil || len(in.Items) > 100 {
		return empty, domain.NewError(domain.Unprocessable, "invalid_observers", "Укажите список наблюдателей и ревизию.")
	}
	seen := map[string]bool{}
	for _, v := range in.Items {
		if strings.TrimSpace(v) != v || v == "" || seen[v] {
			return empty, domain.NewError(domain.Unprocessable, "invalid_observers", "Укажите уникальные логины наблюдателей.")
		}
		seen[v] = true
	}
	sort.Strings(in.Items)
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
		if err = tx.SetObservers(ctx, id, in.Items); err != nil {
			return empty, err
		}
		if err = audit(ctx, tx, req, id, card.Version, "", "observers_changed", "Изменены наблюдатели.", map[string]any{"items": in.Items}); err != nil {
			return empty, err
		}
		return domain.EditResult{ID: id, Revision: card.Revision + 1}, nil
	})
}
