package postgres

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/n1x9s/gpb/internal/domain"
)

// The list and analytics queries share the same filtered registry snapshot.
var (
	//go:embed queries/filter.sql
	filteredRegistry string
	//go:embed queries/list.sql
	listSQL string
	//go:embed queries/detail.sql
	detailSQL string
	//go:embed queries/history.sql
	historySQL string
	//go:embed queries/analytics.sql
	analyticsSQL string
	//go:embed queries/task.sql
	taskSQL string
)

func params(f domain.Filter) []any {
	return []any{f.Search, f.Department, f.Stage, f.Validation, f.Novelty, f.From, f.Until, f.ViewAll, f.VisibilityActor, f.ViewerReviewer}
}

type Catalog interface {
	Access(ctx context.Context, initiative string, user domain.User) (domain.InitiativeAccess, error)
	Delegations(ctx context.Context, user domain.User) ([]domain.Delegation, error)
	Observers(ctx context.Context, initiative string, user domain.User) ([]string, error)
	Directions(context.Context, domain.User) (domain.Directory, error)
	FinancialPlan(context.Context, string, domain.User) (domain.PlanView, error)
	Transactions
	List(ctx context.Context, filter domain.Filter, page domain.Page) (*domain.RegistryPage, error)
	Detail(ctx context.Context, id, user string, allDrafts, allVisibility bool) (*domain.CardDetail, error)
	History(ctx context.Context, id, user string, allDrafts, allVisibility bool, page domain.Page) ([]domain.VersionHistory, error)
	Messages(ctx context.Context, initiative string, user domain.User, page domain.Page) ([]domain.Message, error)
	RoleTransfers(ctx context.Context, initiative string, user domain.User, page domain.Page) ([]domain.RoleTransfer, error)
	Analytics(ctx context.Context, filter domain.Filter) (*domain.Analytics, error)
}

var _ Catalog = (*Store)(nil)

func (s *Store) List(ctx context.Context, f domain.Filter, p domain.Page) (*domain.RegistryPage, error) {
	var data *domain.RegistryPage
	err := s.pool.QueryRow(ctx, filteredRegistry+listSQL, append(params(f), p.Limit, p.Offset, f.Participation, f.BoardStatus, f.Quarter)...).Scan(&data)
	return data, translate(err)
}

func (s *Store) Detail(ctx context.Context, id, user string, allDrafts, allVisibility bool) (*domain.CardDetail, error) {
	var data *domain.CardDetail
	err := s.pool.QueryRow(ctx, detailSQL, id, user, allDrafts, allVisibility).Scan(&data)
	return data, translate(err)
}

func (s *Store) History(ctx context.Context, id, user string, allDrafts, allVisibility bool, p domain.Page) ([]domain.VersionHistory, error) {
	var data []domain.VersionHistory
	err := s.pool.QueryRow(ctx, historySQL, id, user, allDrafts, p.Limit, p.Offset, allVisibility).Scan(&data)
	return data, translate(err)
}

func (s *Store) Analytics(ctx context.Context, f domain.Filter) (*domain.Analytics, error) {
	var data *domain.Analytics
	err := s.pool.QueryRow(ctx, filteredRegistry+analyticsSQL, append(params(f), f.EffectYear, f.LaunchYear, f.Quarter, f.Team)...).Scan(&data)
	return data, translate(err)
}

type Tasks interface {
	Access(ctx context.Context, initiative string, user domain.User) (domain.InitiativeAccess, error)
	Transactions
	Task(ctx context.Context, id string) (domain.View[*domain.TaskDetail], error)
	Logs(ctx context.Context, id string) (domain.View[[]domain.AuditEntry], error)
	Precheck(ctx context.Context, id string) (domain.View[json.RawMessage], error)
}

var _ Tasks = (*Store)(nil)

func (s *Store) Task(ctx context.Context, id string) (domain.View[*domain.TaskDetail], error) {
	var v domain.View[*domain.TaskDetail]
	err := s.pool.QueryRow(ctx, taskSQL, id).Scan(&v.Data, &v.Owner, &v.Draft, &v.Status, &v.Reviewer)
	return v, translate(err)
}

func (s *Store) Logs(ctx context.Context, id string) (domain.View[[]domain.AuditEntry], error) {
	var v domain.View[[]domain.AuditEntry]
	err := s.pool.QueryRow(ctx, `SELECT coalesce((
        SELECT jsonb_agg(to_jsonb(a) ORDER BY a.id)
        FROM audit_events a WHERE a.run_id = t.id
	    ), '[]'::jsonb), i.created_by, i.reviewer_id, i.id::text
    FROM runs t JOIN initiatives i ON i.id = t.initiative_id
    WHERE t.id = $1`, id).Scan(&v.Data, &v.Owner, &v.Reviewer, &v.Initiative)
	return v, translate(err)
}
