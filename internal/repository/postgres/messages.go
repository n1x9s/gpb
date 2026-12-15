package postgres

import (
	"context"
	"github.com/n1x9s/gpb/internal/domain"
)

func (q *transaction) InsertMessage(ctx context.Context, initiative, version, actor, text string) (domain.Message, error) {
	var m domain.Message
	err := q.tx.QueryRow(ctx, `WITH saved AS (
  INSERT INTO initiative_messages(initiative_id,version_id,author_id,body) VALUES($1,NULLIF($2,'')::uuid,$3,$4)
  RETURNING id,initiative_id,version_id,author_id,body,created_at)
 SELECT s.id::text,s.initiative_id::text,coalesce(s.version_id::text,''),v.version_no,s.author_id,s.body,s.created_at
 FROM saved s LEFT JOIN file_versions v ON v.id=s.version_id`, initiative, version, actor, text).Scan(&m.ID, &m.InitiativeID, &m.VersionID, &m.VersionNo, &m.AuthorID, &m.Text, &m.CreatedAt)
	return m, translate(err)
}
func (s *Store) Messages(ctx context.Context, initiative string, u domain.User, p domain.Page) ([]domain.Message, error) {
	rows, err := s.pool.Query(ctx, `SELECT m.id::text,m.initiative_id::text,coalesce(m.version_id::text,''),v.version_no,m.author_id,m.body,m.created_at
 FROM initiative_messages m JOIN initiatives i ON i.id=m.initiative_id LEFT JOIN file_versions v ON v.id=m.version_id WHERE m.initiative_id=$1
 AND ($4 OR i.created_by=$5 OR ($6 AND gpb_can_review($5,i.reviewer_id,i.department)) OR gpb_is_observer(i.id,$5))
 ORDER BY m.created_at DESC,m.id DESC LIMIT $2 OFFSET $3`, initiative, p.Limit, p.Offset, u.CanViewAll(), u.ID, u.Role == domain.Reviewer)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := make([]domain.Message, 0)
	for rows.Next() {
		var m domain.Message
		if err = rows.Scan(&m.ID, &m.InitiativeID, &m.VersionID, &m.VersionNo, &m.AuthorID, &m.Text, &m.CreatedAt); err != nil {
			return nil, translate(err)
		}
		out = append(out, m)
	}
	return out, translate(rows.Err())
}
