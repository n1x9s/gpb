package postgres

import (
	"context"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
)

func (q *transaction) VersionBelongs(ctx context.Context, version, initiative string) (bool, error) {
	var exists bool
	err := q.tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM file_versions WHERE id=$1 AND initiative_id=$2)", version, initiative).Scan(&exists)
	return exists, err
}

func (q *transaction) VersionInitiative(ctx context.Context, version string) (string, error) {
	var id string
	err := q.tx.QueryRow(ctx, "SELECT initiative_id::text FROM file_versions WHERE id=$1", version).Scan(&id)
	return id, translate(err)
}

func (q *transaction) VersionSHA(ctx context.Context, version string) (string, error) {
	var sha string
	err := q.tx.QueryRow(ctx, "SELECT sha256 FROM file_versions WHERE id=$1", version).Scan(&sha)
	return sha, translate(err)
}

// The caller holds the initiative lock, serializing the check against uploads
// and activation. Equal timestamps conservatively count as a replacement.
func (q *transaction) PendingPublishRetrySafe(ctx context.Context, version, currentVersion string) (bool, error) {
	var safe bool
	err := q.tx.QueryRow(ctx, `SELECT v.version_no IS NULL AND v.publication_status='pending'
 AND coalesce(v.base_version_id::text,'')=$2 AND NOT EXISTS (
 SELECT 1 FROM file_versions newer WHERE newer.initiative_id=v.initiative_id
 AND newer.id<>v.id AND newer.created_at>=v.created_at)
 FROM file_versions v WHERE v.id=$1`, version, currentVersion).Scan(&safe)
	return safe, translate(err)
}

func (q *transaction) InsertVersion(ctx context.Context, f domain.File, base string, book checks.Book, data []byte) error {
	_, err := q.tx.Exec(ctx, `INSERT INTO file_versions(id,initiative_id,base_version_id,filename,size_bytes,sha256,uploaded_by,storage_key,workbook)
 VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9)`, f.ID, f.Initiative, base, f.Filename, len(data), f.Hash, f.Owner, f.Key, book)
	if err != nil {
		return err
	}
	_, err = q.tx.Exec(ctx, "INSERT INTO file_payloads(version_id,content) VALUES($1,$2)", f.ID, data)
	return err
}

type Files interface {
	Transactions
	Access(ctx context.Context, initiative string, user domain.User) (domain.InitiativeAccess, error)
	Owner(ctx context.Context, id string) (string, error)
	Version(ctx context.Context, id string) (domain.View[*domain.FileVersion], error)
	File(ctx context.Context, id string) (domain.File, error)
	Payload(ctx context.Context, id string) ([]byte, error)
	PrecheckInput(ctx context.Context, run string) (checks.PrecheckInput, error)
}

var _ Files = (*Store)(nil)

func (s *Store) Version(ctx context.Context, id string) (domain.View[*domain.FileVersion], error) {
	var v domain.View[*domain.FileVersion]
	err := s.pool.QueryRow(ctx, `SELECT to_jsonb(v)-'workbook'-'storage_key',i.created_by,v.version_no IS NULL,i.reviewer_id
 FROM file_versions v JOIN initiatives i ON i.id=v.initiative_id WHERE v.id=$1`, id).Scan(&v.Data, &v.Owner, &v.Draft, &v.Reviewer)
	return v, translate(err)
}

func (s *Store) File(ctx context.Context, id string) (domain.File, error) {
	f := domain.File{ID: id}
	err := s.pool.QueryRow(ctx, `SELECT filename,storage_key,sha256,size_bytes,i.created_by,i.reviewer_id,i.id::text FROM file_versions v JOIN initiatives i ON i.id=v.initiative_id WHERE v.id=$1`, id).Scan(&f.Filename, &f.Key, &f.Hash, &f.Size, &f.Owner, &f.Reviewer, &f.Initiative)
	return f, translate(err)
}

func (s *Store) Payload(ctx context.Context, id string) ([]byte, error) {
	var data []byte
	err := s.pool.QueryRow(ctx, "SELECT content FROM file_payloads WHERE version_id=$1", id).Scan(&data)
	return data, translate(err)
}

func (s *Store) Publication(ctx context.Context, id string) (domain.File, []byte, error) {
	f := domain.File{ID: id}
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT v.storage_key,v.sha256,p.content FROM file_versions v JOIN file_payloads p ON p.version_id=v.id WHERE v.id=$1`, id).Scan(&f.Key, &f.Hash, &data)
	return f, data, translate(err)
}

func (s *Store) PublishedFiles(ctx context.Context, cursor string, limit int) ([]domain.File, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text,storage_key,sha256 FROM file_versions WHERE publication_status='ready' AND ($1='' OR id>NULLIF($1,'')::uuid) ORDER BY id LIMIT $2`, cursor, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []domain.File
	for rows.Next() {
		var f domain.File
		if err = rows.Scan(&f.ID, &f.Key, &f.Hash); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}
