package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/service"
)

type messageRepo struct {
	postgres.Catalog
	tx        *messageTx
	detailErr error
}

func (r *messageRepo) Detail(context.Context, string, string, bool, bool) (*domain.CardDetail, error) {
	if r.detailErr != nil {
		return nil, r.detailErr
	}
	return &domain.CardDetail{}, nil
}
func (r *messageRepo) WithinTx(_ context.Context, f func(postgres.Tx) error) error { return f(r.tx) }
func (r *messageRepo) Messages(context.Context, string, domain.User, domain.Page) ([]domain.Message, error) {
	return []domain.Message{{Text: "видно"}}, nil
}

type messageTx struct {
	postgres.Tx
	observer bool
	version  string
	saved    domain.Message
}

func (t *messageTx) LockCard(context.Context, string) (domain.Initiative, error) {
	return domain.Initiative{Version: t.version}, nil
}
func (t *messageTx) Access(context.Context, string, domain.User) (domain.InitiativeAccess, error) {
	return domain.InitiativeAccess{Observer: t.observer}, nil
}
func (t *messageTx) InsertMessage(_ context.Context, id, version, actor, text string) (domain.Message, error) {
	t.saved = domain.Message{InitiativeID: id, VersionID: version, AuthorID: actor, Text: text}
	return t.saved, nil
}
func (t *messageTx) Audit(context.Context, domain.Event) error { return nil }
func TestMessagesValidateVisibilityIdentityAndVersion(t *testing.T) {
	ctx := context.Background()
	v := "11111111-1111-1111-1111-111111111111"
	tx := &messageTx{version: v}
	repo := &messageRepo{tx: tx}
	svc := service.Initiatives{Repo: repo}
	user := domain.User{ID: "reader", Role: domain.Manager}
	req := domain.Request{User: user}
	result, err := svc.AddMessage(ctx, req, "card", domain.NewMessage{VersionID: v, Text: "  Текст  "})
	if err != nil || result.AuthorID != "reader" || result.VersionID != v || result.Text != "Текст" {
		t.Fatalf("unexpected result %+v: %v", result, err)
	}
	for _, input := range []domain.NewMessage{{VersionID: v, Text: " "}, {VersionID: v, Text: strings.Repeat("а", 4001)}, {VersionID: "broken", Text: "x"}} {
		if _, err = svc.AddMessage(ctx, req, "card", input); err == nil {
			t.Fatalf("accepted invalid message %+v", input)
		}
	}
	if _, err = svc.AddMessage(ctx, req, "card", domain.NewMessage{VersionID: "", Text: "x"}); err == nil {
		t.Fatal("accepted old version")
	}
	repo.detailErr = domain.ErrForbidden
	if _, err = svc.Messages(ctx, user, "card", domain.Page{Limit: 10}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("visibility ignored: %v", err)
	}
	if _, err = svc.AddMessage(ctx, req, "card", domain.NewMessage{VersionID: v, Text: "x"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("visibility ignored for write: %v", err)
	}
}

func TestObserverPostAndRevocation(t *testing.T) {
	tx := &messageTx{observer: true}
	svc := service.Initiatives{Repo: &messageRepo{tx: tx}}
	req := domain.Request{User: domain.User{ID: "viewer", Role: domain.Author}}
	msg := domain.NewMessage{Text: "Какой период?"}
	if _, err := svc.AddMessage(context.Background(), req, "card", msg); err != nil {
		t.Fatal(err)
	}
	tx.observer = false
	if _, err := svc.AddMessage(context.Background(), req, "card", msg); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal(err)
	}
}
