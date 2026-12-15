package postgres

import (
	"context"

	"github.com/n1x9s/gpb/internal/domain"
)

func (q *transaction) CreateCard(ctx context.Context, c domain.Card, owner string) (string, error) {
	var id string
	err := q.tx.QueryRow(ctx, `INSERT INTO initiatives(title,description,department,stage,process,expected_outcome,created_by,reviewer_id,executor_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id::text`, c.Title, c.Description, c.Department, c.Stage, c.Process, c.ExpectedOutcome, owner, c.ReviewerID, c.ExecutorID).Scan(&id)
	return id, err
}

func (q *transaction) SeedCard(ctx context.Context, external string, c domain.Card) error {
	_, err := q.tx.Exec(ctx, `INSERT INTO initiatives(external_id,title,description,department,stage,process,expected_outcome,created_by,source)
 VALUES($1,$2,$3,$4,$5,$6,$7,'mentor','mentor') ON CONFLICT(external_id) DO NOTHING`, external, c.Title, c.Description, c.Department, c.Stage, c.Process, c.ExpectedOutcome)
	return err
}

func (q *transaction) LockCard(ctx context.Context, id string) (domain.Initiative, error) {
	var c domain.Initiative
	err := q.tx.QueryRow(ctx, `SELECT id::text,title,description,department,stage,process,expected_outcome,created_by,
 coalesce(current_version_id::text,''),coalesce(current_task_id::text,''),revision,reviewer_id,executor_id FROM initiatives WHERE id=$1 FOR UPDATE`, id).Scan(&c.ID, &c.Title, &c.Description, &c.Department, &c.Stage, &c.Process, &c.ExpectedOutcome, &c.Owner, &c.Version, &c.Run, &c.Revision, &c.ReviewerID, &c.ExecutorID)
	return c, translate(err)
}

func (q *transaction) UpdateCard(ctx context.Context, c domain.Card) error {
	_, err := q.tx.Exec(ctx, `UPDATE initiatives SET title=$2,description=$3,department=$4,stage=$5,process=$6,expected_outcome=$7,reviewer_id=$8,executor_id=$9,revision=revision+1,updated_at=now() WHERE id=$1`, c.ID, c.Title, c.Description, c.Department, c.Stage, c.Process, c.ExpectedOutcome, c.ReviewerID, c.ExecutorID)
	return err
}

func (s *Store) Owner(ctx context.Context, id string) (string, error) {
	var owner string
	err := s.pool.QueryRow(ctx, "SELECT created_by FROM initiatives WHERE id=$1", id).Scan(&owner)
	return owner, translate(err)
}
