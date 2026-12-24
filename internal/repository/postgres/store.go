package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Transactions interface {
	WithinTx(ctx context.Context, apply func(Tx) error) error
}

type Store struct{ pool *pgxpool.Pool }

// Tx contains writes and locking reads that must succeed or roll back together.
type Tx interface {
	SaveDirection(context.Context, domain.User, domain.DirectionInput, bool) (domain.Direction, error)
	SavePeriod(context.Context, domain.User, domain.Initiative, domain.PeriodInput) error
	SavePlan(context.Context, domain.User, domain.Initiative, domain.Plan) error
	LockKey(ctx context.Context, actor, operation, key string) (string, domain.Reply, bool, error)
	SaveKey(ctx context.Context, actor, operation, key, hash string, reply domain.Reply) error
	Audit(ctx context.Context, event domain.Event) error
	Checkpoint(ctx context.Context, run, step string, data any) error

	CreateCard(ctx context.Context, card domain.Card, owner string) (string, error)
	SeedCard(ctx context.Context, externalID string, card domain.Card) error
	LockCard(ctx context.Context, id string) (domain.Initiative, error)
	UpdateCard(ctx context.Context, card domain.Card) error
	HasHumanClarification(ctx context.Context, initiative string) (bool, error)
	InsertMessage(ctx context.Context, initiative, version, actor, text string) (domain.Message, error)
	CanGrant(ctx context.Context, user domain.User, role, scope string) (bool, error)
	InsertDelegation(ctx context.Context, user domain.User, in domain.NewDelegation) (domain.Delegation, error)
	RevokeDelegation(ctx context.Context, id string, user domain.User) error
	SetObservers(ctx context.Context, id string, items []string) error
	Access(ctx context.Context, initiative string, user domain.User) (domain.InitiativeAccess, error)
	SetCurrentRun(ctx context.Context, initiative, run string) error

	VersionBelongs(ctx context.Context, version, initiative string) (bool, error)
	InsertVersion(ctx context.Context, file domain.File, base string, book checks.Book, data []byte) error
	VersionInitiative(ctx context.Context, version string) (string, error)
	VersionSHA(ctx context.Context, version string) (string, error)
	PendingPublishRetrySafe(ctx context.Context, version, currentVersion string) (bool, error)
	IsPublishRetry(ctx context.Context, run string) (bool, error)
	PublishVersion(ctx context.Context, version string) (string, error)
	ActivateVersion(ctx context.Context, job domain.Job) error

	NewRun(ctx context.Context, card domain.Card, version, actor, step string) (string, error)
	SavePrecheckContext(ctx context.Context, run string, context []byte, previousTask string) (string, error)
	SavePrecheckResult(ctx context.Context, run string, public, aiInput []byte) error
	WaitClarification(ctx context.Context, run string) error
	RunInitiative(ctx context.Context, run string) (string, error)
	LockRun(ctx context.Context, run string) (domain.RunState, error)
	ResetRun(ctx context.Context, run string) error
	Completed(ctx context.Context, run string) (bool, error)
	RunReviewState(ctx context.Context, run string) (domain.Card, string, error)
	InsertReview(ctx context.Context, initiative domain.Initiative, review domain.Review, actor string) (string, error)

	OwnsLease(ctx context.Context, job domain.Job) (bool, error)
	SaveNovelty(ctx context.Context, run string, result checks.Novelty, blockReason *string) error
	SaveFinance(ctx context.Context, run string, result checks.Finance) error
	Advance(ctx context.Context, run, nextStep, status string) error
	FailStep(ctx context.Context, job domain.Job, status, code, message string, delay time.Duration) error
}

type transaction struct{ tx pgx.Tx }

var _ Transactions = (*Store)(nil)
var _ Tx = (*transaction)(nil)

func New(pool *pgxpool.Pool) *Store { return &Store{pool} }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }
func (s *Store) WithinTx(ctx context.Context, fn func(Tx) error) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(&transaction{tx}) })
	return translate(err)
}

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01") {
		return domain.NewError(domain.Conflict, "concurrent_update", "Параллельное изменение. Повторите запрос.")
	}
	return err
}

func (s *Store) Migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(580189126)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations(version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
			return err
		}
		entries, err := fs.Glob(migrations, "migrations/*.sql")
		if err != nil {
			return err
		}
		for _, path := range entries {
			var version int
			if _, err = fmt.Sscanf(path, "migrations/%d_", &version); err != nil {
				return err
			}
			var done bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)", version).Scan(&done); err != nil {
				return err
			}
			if done {
				continue
			}
			sql, err := migrations.ReadFile(path)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if _, err = tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES($1)", version); err != nil {
				return err
			}
		}
		return nil
	})
}
