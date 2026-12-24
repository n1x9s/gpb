package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/service"
)

type periodRepo struct {
	postgres.Catalog
	tx *periodTx
}

func (r periodRepo) WithinTx(_ context.Context, apply func(postgres.Tx) error) error {
	return apply(r.tx)
}

type periodTx struct {
	postgres.Tx
	card  domain.Initiative
	saved int
}

func (tx *periodTx) LockCard(context.Context, string) (domain.Initiative, error) { return tx.card, nil }
func (tx *periodTx) Audit(context.Context, domain.Event) error                   { return nil }
func (tx *periodTx) SavePeriod(_ context.Context, _ domain.User, _ domain.Initiative, in domain.PeriodInput) error {
	tx.saved = in.Year
	return nil
}

func TestOnlyOwnerConfirmsCurrentEffectPeriod(t *testing.T) {
	run := domain.NewID()
	for _, tc := range []struct {
		id, task string
		revision int64
		want     error
	}{
		{"author", run, 3, nil},
		{"reviewer", run, 3, domain.ErrForbidden},
		{"other", run, 3, domain.ErrForbidden},
		{"author", run, 2, domain.ErrRevision},
		{"author", domain.NewID(), 3, domain.ErrRevision},
	} {
		tx := &periodTx{card: domain.Initiative{Owner: "author", Run: run, Revision: 3}}
		svc := service.Initiatives{Repo: periodRepo{tx: tx}}
		req := domain.Request{User: domain.User{ID: tc.id}}
		if tc.id == "reviewer" {
			req.User.Role = "reviewer"
		}
		res, err := svc.SavePeriod(context.Background(), req, "card", domain.PeriodInput{Task: tc.task, Revision: &tc.revision, Year: 2027, Kind: "forecast"})
		if !errors.Is(err, tc.want) || (err != nil && tx.saved != 0) || (err == nil && (tx.saved != 2027 || res.Revision != 4)) {
			t.Fatalf("%+v: got %+v, %v, year %d", tc, res, err, tx.saved)
		}
	}
}

func TestActualNeedsEvidence(t *testing.T) {
	run := domain.NewID()
	rev := int64(2)
	amount := int64(0)
	tx := &periodTx{card: domain.Initiative{Owner: "a", Run: run, Revision: rev}}
	serviceUnderTest := service.Initiatives{Repo: periodRepo{tx: tx}}
	for _, tc := range []struct {
		kind string
		m    *domain.Measurement
		ok   bool
	}{
		{"actual", nil, false},
		{"actual", &domain.Measurement{Source: "  ", Details: "Описание", Kopecks: &amount}, false},
		{"actual", &domain.Measurement{Source: "Отчёт", Details: " ", Kopecks: &amount}, false},
		{"actual", &domain.Measurement{Source: "Отчёт", Details: "Описание"}, false},
		{"forecast", &domain.Measurement{Source: "Отчёт", Details: "Описание", Kopecks: &amount}, false},
		{"actual", &domain.Measurement{Source: "Отчёт", Details: "Без изменений", Kopecks: &amount}, true},
	} {
		_, err := serviceUnderTest.SavePeriod(context.Background(), domain.Request{User: domain.User{ID: "a"}}, "card", domain.PeriodInput{Task: run, Revision: &rev, Year: 2026, Kind: tc.kind, Measurement: tc.m})
		if (err == nil) != tc.ok {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
