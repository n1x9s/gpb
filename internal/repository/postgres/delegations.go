package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/n1x9s/gpb/internal/domain"
)

type accessQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func access(ctx context.Context, q accessQuery, id string, u domain.User) (domain.InitiativeAccess, error) {
	var a domain.InitiativeAccess
	err := q.QueryRow(ctx, `SELECT created_by=$2, ($3 AND created_by<>$2 AND gpb_can_review($2,reviewer_id,department)), gpb_is_observer(id,$2) FROM initiatives WHERE id=$1`, id, u.ID, u.CanReview()).Scan(&a.Owner, &a.CanReview, &a.Observer)
	return a, translate(err)
}
func (s *Store) Access(ctx context.Context, id string, u domain.User) (domain.InitiativeAccess, error) {
	return access(ctx, s.pool, id, u)
}
func (q *transaction) Access(ctx context.Context, id string, u domain.User) (domain.InitiativeAccess, error) {
	// Serialize any decision with revocation of the active validator grant.
	rows, err := q.tx.Query(ctx, `SELECT d.id FROM delegations d JOIN initiatives i ON i.id=$1
	 WHERE d.to_id=$2 AND d.from_id=i.reviewer_id AND d.role='validator' AND d.scope=i.department
	 AND d.revoked_at IS NULL AND d.start_at<=statement_timestamp() AND statement_timestamp()<d.end_at FOR SHARE OF d`, id, u.ID)
	if err != nil {
		return domain.InitiativeAccess{}, err
	}
	for rows.Next() {
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return domain.InitiativeAccess{}, err
	}
	// The new statement uses a fresh timestamp after any lock wait.
	return access(ctx, q.tx, id, u)
}

func (q *transaction) CanGrant(ctx context.Context, u domain.User, role, scope string) (bool, error) {
	if role == "admin" {
		return scope == "workspace" && (u.WorkspaceAdmin || u.Role == domain.Admin), nil
	}
	if scope == "" || scope == "workspace" {
		return false, nil
	}
	var active bool
	if err := q.tx.QueryRow(ctx, `SELECT active FROM directions WHERE name=$1 FOR SHARE`, scope).Scan(&active); err != nil {
		if err == pgx.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	if !active {
		return false, nil
	}
	if role == "lead" {
		var found bool
		err := q.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM directions WHERE name=$1 AND active AND lead=$2)`, scope, u.ID).Scan(&found)
		return found, err
	}
	var found bool
	if role == "validator" {
		if !u.CanReview() {
			return false, nil
		}
		err := q.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM initiatives WHERE department=$1 AND reviewer_id=$2)`, scope, u.ID).Scan(&found)
		return found, err
	}
	if role == "reader" {
		err := q.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM initiatives i WHERE i.department=$1 AND (i.created_by=$2 OR ($3 AND i.reviewer_id=$2) OR EXISTS(SELECT 1 FROM initiative_observers o WHERE o.initiative_id=i.id AND o.user_id=$2)))`, scope, u.ID, u.CanReview()).Scan(&found)
		return found, err
	}
	return false, nil
}

func (q *transaction) InsertDelegation(ctx context.Context, u domain.User, in domain.NewDelegation) (domain.Delegation, error) {
	var out domain.Delegation
	if _, err := q.tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, in.To+"|"+in.Role+"|"+in.Scope); err != nil {
		return out, err
	}
	var overlap bool
	if err := q.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM delegations WHERE to_id=$1 AND role=$2 AND scope=$3 AND revoked_at IS NULL AND start_at<$5 AND $4<end_at)`, in.To, in.Role, in.Scope, in.Start, in.End).Scan(&overlap); err != nil {
		return out, err
	}
	if overlap {
		return out, domain.NewError(domain.Conflict, "delegation_overlap", "Период пересекается с действующим замещением.")
	}
	err := q.tx.QueryRow(ctx, `INSERT INTO delegations(from_id,to_id,role,scope,start_at,end_at,timezone,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text,from_id,to_id,role,scope,start_at,end_at,timezone,reason,revoked_at`, u.ID, in.To, in.Role, in.Scope, in.Start, in.End, in.Timezone, in.Reason).Scan(&out.ID, &out.From, &out.To, &out.Role, &out.Scope, &out.Start, &out.End, &out.Timezone, &out.Reason, &out.RevokedAt)
	return out, translate(err)
}

func (q *transaction) RevokeDelegation(ctx context.Context, id string, u domain.User) error {
	var from string
	var revoked bool
	if err := q.tx.QueryRow(ctx, `SELECT from_id,revoked_at IS NOT NULL FROM delegations WHERE id=$1 FOR UPDATE`, id).Scan(&from, &revoked); err != nil {
		return translate(err)
	}
	if from != u.ID && !u.WorkspaceAdmin && u.Role != domain.Admin {
		return domain.ErrForbidden
	}
	if revoked {
		return domain.NewError(domain.Conflict, "delegation_revoked", "Замещение уже отозвано.")
	}
	_, err := q.tx.Exec(ctx, `UPDATE delegations SET revoked_at=now() WHERE id=$1`, id)
	return err
}
func (s *Store) Delegations(ctx context.Context, u domain.User) ([]domain.Delegation, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text,from_id,to_id,role,scope,start_at,end_at,timezone,reason,revoked_at FROM delegations WHERE $2 OR from_id=$1 OR to_id=$1 ORDER BY created_at DESC,id`, u.ID, u.WorkspaceAdmin || u.Role == domain.Admin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.Delegation, 0)
	for rows.Next() {
		var v domain.Delegation
		if err := rows.Scan(&v.ID, &v.From, &v.To, &v.Role, &v.Scope, &v.Start, &v.End, &v.Timezone, &v.Reason, &v.RevokedAt); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}
func (q *transaction) SetObservers(ctx context.Context, id string, items []string) error {
	if _, err := q.tx.Exec(ctx, `DELETE FROM initiative_observers WHERE initiative_id=$1`, id); err != nil {
		return err
	}
	if _, err := q.tx.Exec(ctx, `INSERT INTO initiative_observers(initiative_id,user_id) SELECT $1,unnest($2::text[])`, id, items); err != nil {
		return err
	}
	_, err := q.tx.Exec(ctx, `UPDATE initiatives SET revision=revision+1,updated_at=now() WHERE id=$1`, id)
	return err
}
func (s *Store) Observers(ctx context.Context, id string, u domain.User) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT o.user_id FROM initiative_observers o JOIN initiatives i ON i.id=o.initiative_id WHERE o.initiative_id=$1 AND ($2 OR i.created_by=$3 OR ($4 AND gpb_can_review($3,i.reviewer_id,i.department)) OR gpb_is_observer(i.id,$3)) ORDER BY o.user_id`, id, u.CanViewAll(), u.ID, u.CanReview())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]string, 0)
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}
