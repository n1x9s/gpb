package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/service"
)

type taskReader struct {
	postgres.Tasks
	view domain.View[*domain.TaskDetail]
}

func (r taskReader) Task(context.Context, string) (domain.View[*domain.TaskDetail], error) {
	return r.view, nil
}
func (r taskReader) Access(_ context.Context, _ string, u domain.User) (domain.InitiativeAccess, error) {
	return domain.InitiativeAccess{Owner: u.ID == r.view.Owner, CanReview: u.CanReview() && u.ID == r.view.Reviewer}, nil
}

func TestDraftAndResultAccess(t *testing.T) {
	view := domain.View[*domain.TaskDetail]{Data: &domain.TaskDetail{TaskID: "run"}, Owner: "ann", Reviewer: "reviewer", Status: "running", Draft: true}
	tasks := service.Tasks{Repo: taskReader{view: view}}
	ctx := context.Background()
	if _, err := tasks.Get(ctx, domain.User{ID: "other", Role: domain.Author}, "run", false); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("other author could read draft: %v", err)
	}
	reviewer := domain.User{ID: "reviewer", Role: domain.Reviewer}
	current, err := tasks.Get(ctx, reviewer, "run", false)
	if err != nil || current.TaskID != "run" {
		t.Fatalf("reviewer could not read progress: %+v %v", current, err)
	}
	var problem *domain.Error
	if _, err = tasks.Get(ctx, reviewer, "run", true); !errors.As(err, &problem) || problem.Code != "result_not_ready" {
		t.Fatalf("incomplete task returned a verdict: %v", err)
	}
}
