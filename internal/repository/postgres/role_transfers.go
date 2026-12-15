package postgres

import (
	"context"
	"github.com/n1x9s/gpb/internal/domain"
)

func (q *transaction) HasHumanClarification(ctx context.Context, initiative string) (bool, error) {
	var found bool
	err := q.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM reviews WHERE initiative_id=$1 AND decision='changes_requested')`, initiative).Scan(&found)
	return found, err
}

func (s *Store) RoleTransfers(ctx context.Context, initiative string, page domain.Page) ([]domain.RoleTransfer, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,details->>'role',details->>'from_id',details->>'to_id',details->>'reason',actor,version_id::text,(details->>'revision')::bigint,created_at
	 FROM audit_events WHERE initiative_id=$1 AND event='role_transferred' ORDER BY id DESC LIMIT $2 OFFSET $3`, initiative, page.Limit, page.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.RoleTransfer, 0)
	for rows.Next() {
		var item domain.RoleTransfer
		if err := rows.Scan(&item.ID, &item.Role, &item.FromID, &item.ToID, &item.Reason, &item.Actor, &item.VersionID, &item.Revision, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
