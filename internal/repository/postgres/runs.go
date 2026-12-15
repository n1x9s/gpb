package postgres

import (
	"context"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
)

func (q *transaction) NewRun(ctx context.Context, c domain.Card, version, actor, step string) (string, error) {
	var run string
	err := q.tx.QueryRow(ctx, `INSERT INTO runs(initiative_id,version_id,requested_by,card,candidates,step) SELECT $1,$2,$3,$4,
 coalesce((SELECT jsonb_agg(jsonb_build_object('id',id,'title',title,'description',description,'department',department,'stage',stage,'process',process,'expected_outcome',expected_outcome) ORDER BY id) FROM initiatives WHERE id<>$1),'[]'::jsonb),$5 RETURNING id::text`, c.ID, version, actor, c, step).Scan(&run)
	return run, err
}

func (q *transaction) SetCurrentRun(ctx context.Context, id, run string) error {
	_, err := q.tx.Exec(ctx, "UPDATE initiatives SET current_task_id=$2,revision=revision+1,updated_at=now() WHERE id=$1", id, run)
	return err
}

func (q *transaction) LockRun(ctx context.Context, run string) (domain.RunState, error) {
	var s domain.RunState
	err := q.tx.QueryRow(ctx, `SELECT i.created_by,t.initiative_id::text,t.version_id::text,t.step,t.status,coalesce(t.error_code,'') FROM runs t JOIN initiatives i ON i.id=t.initiative_id WHERE t.id=$1 FOR UPDATE OF t`, run).Scan(&s.Owner, &s.Initiative, &s.Version, &s.Step, &s.Status, &s.ErrorCode)
	return s, translate(err)
}

func (q *transaction) RunInitiative(ctx context.Context, run string) (string, error) {
	var id string
	err := q.tx.QueryRow(ctx, "SELECT initiative_id::text FROM runs WHERE id=$1", run).Scan(&id)
	return id, translate(err)
}

func (q *transaction) ResetRun(ctx context.Context, run string) error {
	_, err := q.tx.Exec(ctx, `UPDATE runs SET status='queued',attempt=0,available_at=now(),finished_at=NULL,error_code=NULL,error_message=NULL,publish_retry=publish_retry OR step='publish',
 precheck=CASE WHEN step='precheck' THEN NULL ELSE precheck END,
 precheck_ai_input=CASE WHEN step='precheck' THEN NULL ELSE precheck_ai_input END
 WHERE id=$1`, run)
	return err
}

func (q *transaction) IsPublishRetry(ctx context.Context, run string) (bool, error) {
	var retry bool
	err := q.tx.QueryRow(ctx, "SELECT publish_retry FROM runs WHERE id=$1", run).Scan(&retry)
	return retry, translate(err)
}

func (q *transaction) Completed(ctx context.Context, run string) (bool, error) {
	var done bool
	err := q.tx.QueryRow(ctx, "SELECT status='completed' FROM runs WHERE id=$1", run).Scan(&done)
	return done, translate(err)
}

func (q *transaction) InsertReview(ctx context.Context, c domain.Initiative, r domain.Review, actor string) (string, error) {
	var id string
	err := q.tx.QueryRow(ctx, `INSERT INTO reviews(initiative_id,version_id,run_id,decision,comment,reviewer_id,revision,review_mode)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text`, c.ID, c.Version, c.Run, r.Decision, r.Comment, actor, c.Revision+1, r.ReviewMode).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = q.tx.Exec(ctx, "UPDATE initiatives SET revision=revision+1,updated_at=now() WHERE id=$1", c.ID)
	return id, err
}

type Pipeline interface {
	Transactions
	Publication(ctx context.Context, version string) (domain.File, []byte, error)
	Candidates(ctx context.Context, run string) (domain.Card, []domain.Card, error)
	FinanceInput(ctx context.Context, run string) (domain.Card, checks.Book, error)
	Batch(ctx context.Context, run, checkpoint string) (checks.Novelty, bool, error)
	PublishedFiles(ctx context.Context, cursor string, limit int) ([]domain.File, error)
	Payload(ctx context.Context, version string) ([]byte, error)
	PrecheckInput(ctx context.Context, run string) (checks.PrecheckInput, error)
}

var _ Pipeline = (*Store)(nil)

func (s *Store) Candidates(ctx context.Context, id string) (domain.Card, []domain.Card, error) {
	var card domain.Card
	var others []domain.Card
	err := s.pool.QueryRow(ctx, "SELECT card,candidates FROM runs WHERE id=$1", id).Scan(&card, &others)
	return card, others, translate(err)
}

func (s *Store) FinanceInput(ctx context.Context, id string) (domain.Card, checks.Book, error) {
	var card domain.Card
	var book checks.Book
	err := s.pool.QueryRow(ctx, "SELECT r.card,v.workbook FROM runs r JOIN file_versions v ON v.id=r.version_id WHERE r.id=$1", id).Scan(&card, &book)
	return card, book, translate(err)
}
