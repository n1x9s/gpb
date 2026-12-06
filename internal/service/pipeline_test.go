package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/service"
)

// The transaction implements just the operations permitted on this transition.
type noveltyTransaction struct {
	postgres.Tx
	owned       bool
	blocked     bool
	next        string
	status      string
	events      []string
	checkpoints []string
}

func (tx *noveltyTransaction) OwnsLease(context.Context, domain.Job) (bool, error) {
	return tx.owned, nil
}
func (tx *noveltyTransaction) SaveNovelty(_ context.Context, _ string, _ checks.Novelty, reason *string) error {
	tx.blocked = reason != nil && *reason == "similar_initiatives"
	return nil
}
func (tx *noveltyTransaction) Advance(_ context.Context, _ string, next, status string) error {
	tx.next = next
	tx.status = status
	return nil
}
func (tx *noveltyTransaction) Checkpoint(_ context.Context, _, step string, _ any) error {
	tx.checkpoints = append(tx.checkpoints, step)
	return nil
}
func (tx *noveltyTransaction) Audit(_ context.Context, event domain.Event) error {
	tx.events = append(tx.events, event.Name)
	return nil
}

type memoryPipeline struct {
	postgres.Pipeline
	tx *noveltyTransaction
}

func (r memoryPipeline) WithinTx(_ context.Context, fn func(postgres.Tx) error) error {
	return fn(r.tx)
}

func TestNoveltyTransition(t *testing.T) {
	for _, test := range []struct {
		name, novelty, next, status string
		owned, blocked              bool
	}{
		{"new proceeds to finance", "new", "finance", "queued", true, false},
		{"similar blocks finance", "similar", "done", "completed", true, true},
		{"expired lease cannot save results", "similar", "", "", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			tx := &noveltyTransaction{owned: test.owned}
			pipeline := service.Pipeline{Repo: memoryPipeline{tx: tx}}
			result := service.StepResult{Novelty: &checks.Novelty{Status: test.novelty}}
			err := pipeline.Finish(context.Background(), domain.Job{Step: "novelty"}, result, nil, time.Second)
			if !test.owned {
				if !errors.Is(err, domain.ErrLease) || tx.next != "" || len(tx.events)+len(tx.checkpoints) != 0 {
					t.Fatalf("expired lease wrote progress: %+v, %v", tx, err)
				}
				return
			}
			if err != nil || tx.next != test.next || tx.status != test.status || tx.blocked != test.blocked {
				t.Fatalf("unexpected transition: %+v, %v", tx, err)
			}
			if len(tx.events) != 1 || tx.events[0] != "step_completed" || len(tx.checkpoints) != 1 || tx.checkpoints[0] != "novelty" {
				t.Fatalf("incomplete audit: %+v", tx)
			}
		})
	}
}
