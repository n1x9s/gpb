package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/n1x9s/gpb/internal/domain"
)

func (q *transaction) LockKey(ctx context.Context, actor, operation, key string) (string, domain.Reply, bool, error) {
	var response domain.Reply
	var hash string
	if _, err := q.tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", actor+"|"+operation+"|"+key); err != nil {
		return "", response, false, err
	}
	err := q.tx.QueryRow(ctx, "SELECT request_hash,status,response FROM idempotency_keys WHERE actor=$1 AND operation=$2 AND key=$3", actor, operation, key).Scan(&hash, &response.Status, &response.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", response, false, nil
	}
	return hash, response, err == nil, err
}

func (q *transaction) SaveKey(ctx context.Context, actor, operation, key, hash string, reply domain.Reply) error {
	_, err := q.tx.Exec(ctx, "INSERT INTO idempotency_keys(actor,operation,key,request_hash,status,response) VALUES($1,$2,$3,$4,$5,$6)", actor, operation, key, hash, reply.Status, reply.Body)
	return err
}

func (q *transaction) Audit(ctx context.Context, e domain.Event) error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	_, err := q.tx.Exec(ctx, `INSERT INTO audit_events(initiative_id,version_id,run_id,actor,request_id,event,message,details)
 VALUES(NULLIF($1,'')::uuid,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,NULLIF($5,''),$6,$7,$8)`, e.Initiative, e.Version, e.Run, e.Actor, e.Request, e.Name, e.Message, e.Details)
	return err
}

func (q *transaction) Checkpoint(ctx context.Context, run, step string, data any) error {
	_, err := q.tx.Exec(ctx, "INSERT INTO checkpoints(run_id,step,data) VALUES($1,$2,$3)", run, step, data)
	return err
}
