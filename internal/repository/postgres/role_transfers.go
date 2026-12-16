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

func (s *Store) RoleTransfers(ctx context.Context, initiative string, u domain.User, page domain.Page) ([]domain.RoleTransfer, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.id,a.details->>'role',a.details->>'from_id',a.details->>'to_id',a.details->>'reason',a.actor,a.version_id::text,(a.details->>'revision')::bigint,a.created_at
	 FROM audit_events a JOIN initiatives i ON i.id=a.initiative_id WHERE a.initiative_id=$1 AND a.event='role_transferred'
	 AND ($4 OR i.created_by=$5 OR ($6 AND gpb_can_review($5,i.reviewer_id,i.department))) ORDER BY a.id DESC LIMIT $2 OFFSET $3`, initiative, page.Limit, page.Offset, u.CanViewAll(), u.ID, u.Role == domain.Reviewer)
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
