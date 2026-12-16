package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
)

type Queue interface {
	Claim(context.Context, time.Duration) (domain.Job, error)
	Renew(context.Context, domain.Job, time.Duration) (bool, error)
}

var _ Queue = (*Store)(nil)

func (s *Store) Claim(ctx context.Context, lease time.Duration) (domain.Job, error) {
	var j domain.Job
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `WITH next AS (
 SELECT id FROM runs WHERE (status='queued' AND available_at<=now()) OR (status='running' AND lease_until<=now())
 ORDER BY available_at,created_at FOR UPDATE SKIP LOCKED LIMIT 1)
 UPDATE runs r SET status='running',attempt=attempt+1,lease_token=gen_random_uuid(),lease_until=clock_timestamp()+make_interval(secs=>$1)
 FROM next WHERE r.id=next.id RETURNING r.id::text,initiative_id::text,version_id::text,step,lease_token::text,attempt`, lease.Seconds()).Scan(&j.ID, &j.Initiative, &j.Version, &j.Step, &j.Token, &j.Attempt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrQueueEmpty
		}
		if err != nil {
			return err
		}
		return (&transaction{tx}).Audit(ctx, domain.Event{Initiative: j.Initiative, Version: j.Version, Run: j.ID, Actor: "worker", Name: "step_started", Message: "Начат шаг " + j.Step, Details: map[string]int{"attempt": j.Attempt}})
	})
	return j, err
}

func (s *Store) Renew(ctx context.Context, j domain.Job, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE runs SET lease_until=clock_timestamp()+make_interval(secs=>$3)
 WHERE id=$1 AND lease_token=$2 AND status='running' AND lease_until>clock_timestamp()`, j.ID, j.Token, lease.Seconds())
	return tag.RowsAffected() == 1, err
}

func (q *transaction) OwnsLease(ctx context.Context, j domain.Job) (bool, error) {
	var owned bool
	err := q.tx.QueryRow(ctx, `SELECT coalesce(lease_token=$2 AND lease_until>clock_timestamp() AND status='running',false) FROM runs WHERE id=$1 FOR UPDATE`, j.ID, j.Token).Scan(&owned)
	return owned, err
}

func (q *transaction) PublishVersion(ctx context.Context, version string) (string, error) {
	var base string
	err := q.tx.QueryRow(ctx, `UPDATE file_versions SET publication_status='ready',published_at=now() WHERE id=$1 RETURNING coalesce(base_version_id::text,'')`, version).Scan(&base)
	return base, err
}

func (q *transaction) ActivateVersion(ctx context.Context, j domain.Job) error {
	_, err := q.tx.Exec(ctx, `UPDATE file_versions SET version_no=(SELECT coalesce(max(version_no),0)+1 FROM file_versions WHERE initiative_id=$2) WHERE id=$1`, j.Version, j.Initiative)
	if err != nil {
		return err
	}
	_, err = q.tx.Exec(ctx, "UPDATE initiatives SET current_version_id=$2,current_task_id=$3,revision=revision+1,updated_at=now() WHERE id=$1", j.Initiative, j.Version, j.ID)
	return err
}

func (q *transaction) SaveNovelty(ctx context.Context, id string, n checks.Novelty, block *string) error {
	_, err := q.tx.Exec(ctx, "UPDATE runs SET novelty=$2,block_reason=$3 WHERE id=$1", id, n, block)
	return err
}

func (q *transaction) SaveFinance(ctx context.Context, id string, f checks.Finance) error {
	_, err := q.tx.Exec(ctx, "UPDATE runs SET finance=$2 WHERE id=$1", id, f)
	return err
}

func (q *transaction) Advance(ctx context.Context, id, next, status string) error {
	_, err := q.tx.Exec(ctx, `UPDATE runs SET step=$2,status=$3,attempt=0,available_at=now(),lease_until=NULL,lease_token=NULL,error_code=NULL,error_message=NULL,finished_at=CASE WHEN $3 IN ('completed','manual_reviewed') THEN now() END WHERE id=$1`, id, next, status)
	return err
}

func (q *transaction) FailStep(ctx context.Context, j domain.Job, status, code, message string, delay time.Duration) error {
	_, err := q.tx.Exec(ctx, `UPDATE runs SET status=$2,error_code=$3,error_message=$4,lease_token=NULL,lease_until=NULL,available_at=now()+make_interval(secs=>$5),finished_at=CASE WHEN $2='failed' THEN now() END WHERE id=$1`, j.ID, status, code, message, delay.Seconds())
	return err
}

func (s *Store) Batch(ctx context.Context, id, name string) (checks.Novelty, bool, error) {
	var n checks.Novelty
	err := s.pool.QueryRow(ctx, "SELECT data FROM checkpoints WHERE run_id=$1 AND step=$2", id, name).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return n, false, nil
	}
	return n, err == nil, err
}
