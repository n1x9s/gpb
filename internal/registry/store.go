package registry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/n1x9s/gpb/internal/checks"
)

//go:embed schema.sql
var schema string

type Store struct {
	DB    *pgxpool.Pool
	Files string
}

func (s Store) Migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(580189126)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations(version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
			return err
		}
		var applied bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=1)").Scan(&applied); err != nil || applied {
			return err
		}
		if _, err := tx.Exec(ctx, schema); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES(1)")
		return err
	})
}
func (s Store) Seed(ctx context.Context, path string) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var items []struct {
		checks.Card
		ExternalID string `json:"external_id"`
	}
	if err = json.Unmarshal(data, &items); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		for _, item := range items {
			if strings.TrimSpace(item.ExternalID) == "" {
				return fmt.Errorf("в стартовом наборе отсутствует external_id")
			}
			if err := item.Validate(); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO initiatives(external_id,title,description,department,stage,process,expected_outcome,created_by,source) VALUES($1,$2,$3,$4,$5,$6,$7,'mentor','mentor') ON CONFLICT(external_id) DO NOTHING`, item.ExternalID, item.Title, item.Description, item.Department, item.Stage, item.Process, item.ExpectedOutcome)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

type apiError struct {
	Status        int
	Code, Message string
}

func (e *apiError) Error() string                 { return e.Message }
func fail(status int, code, message string) error { return &apiError{status, code, message} }
func notFound() error                             { return fail(404, "not_found", "Запись не найдена.") }
func denied() error {
	return fail(403, "forbidden", "Для этого действия недостаточно прав.")
}
func conflict() error {
	return fail(409, "revision_conflict", "Версия или ревизия изменилась. Обновите карточку.")
}

type User struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

func (u User) canReadFile(owner string) bool {
	return u.ID == owner || u.Role == "reviewer" || u.Role == "admin"
}
func (u User) canWrite(owner string) bool { return u.ID == owner || u.Role == "admin" }

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func digest(b []byte) string { v := sha256.Sum256(b); return hex.EncodeToString(v[:]) }
func event(ctx context.Context, tx pgx.Tx, initiative, version, run, actor, request, name, message string, details any) error {
	if details == nil {
		details = map[string]any{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_events(initiative_id,version_id,run_id,actor,request_id,event,message,details) VALUES(NULLIF($1,'')::uuid,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,NULLIF($5,''),$6,$7,$8)`, initiative, version, run, actor, request, name, message, details)
	return err
}
func checkpoint(ctx context.Context, tx pgx.Tx, run, step string, data any) error {
	_, err := tx.Exec(ctx, "INSERT INTO checkpoints(run_id,step,data) VALUES($1,$2,$3)", run, step, data)
	return err
}

type lockedCard struct {
	checks.Card
	Owner, Version, Run string
	Revision            int64
}

func lockCard(ctx context.Context, tx pgx.Tx, id string) (lockedCard, error) {
	var c lockedCard
	err := tx.QueryRow(ctx, `SELECT id::text,title,description,department,stage,process,expected_outcome,created_by,coalesce(current_version_id::text,''),coalesce(current_task_id::text,''),revision FROM initiatives WHERE id=$1 FOR UPDATE`, id).Scan(&c.ID, &c.Title, &c.Description, &c.Department, &c.Stage, &c.Process, &c.ExpectedOutcome, &c.Owner, &c.Version, &c.Run, &c.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, notFound()
	}
	return c, err
}

func newRun(ctx context.Context, tx pgx.Tx, c checks.Card, version, actor, step string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO runs(initiative_id,version_id,requested_by,card,candidates,step) SELECT $1,$2,$3,$4,
 coalesce((SELECT jsonb_agg(jsonb_build_object('id',id,'title',title,'description',description,'department',department,'stage',stage,'process',process,'expected_outcome',expected_outcome) ORDER BY id) FROM initiatives WHERE id<>$1),'[]'::jsonb),$5 RETURNING id::text`, c.ID, version, actor, c, step).Scan(&id)
	return id, err
}
