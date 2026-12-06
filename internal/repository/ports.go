// Package repository defines the storage operations used by the application services.
package repository

import (
	"context"
	"time"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
)

type Transactions interface {
	WithinTx(ctx context.Context, apply func(Tx) error) error
}

type Catalog interface {
	Transactions
	List(ctx context.Context, filter domain.Filter, page domain.Page) (*domain.RegistryPage, error)
	Detail(ctx context.Context, id, user string, allDrafts bool) (*domain.CardDetail, error)
	History(ctx context.Context, id, user string, allDrafts bool, page domain.Page) ([]domain.VersionHistory, error)
	Analytics(ctx context.Context, filter domain.Filter) (*domain.Analytics, error)
}

type Files interface {
	Transactions
	Owner(ctx context.Context, id string) (string, error)
	Version(ctx context.Context, id string) (domain.View[*domain.FileVersion], error)
	File(ctx context.Context, id string) (domain.File, error)
	Payload(ctx context.Context, id string) ([]byte, error)
}

type Tasks interface {
	Transactions
	Task(ctx context.Context, id string) (domain.View[*domain.TaskDetail], error)
	Logs(ctx context.Context, id string) (domain.View[[]domain.AuditEntry], error)
}

type Pipeline interface {
	Transactions
	Publication(ctx context.Context, version string) (domain.File, []byte, error)
	Candidates(ctx context.Context, run string) (domain.Card, []domain.Card, error)
	FinanceInput(ctx context.Context, run string) (domain.Card, checks.Book, error)
	Batch(ctx context.Context, run, checkpoint string) (checks.Novelty, bool, error)
	PublishedFiles(ctx context.Context, cursor string, limit int) ([]domain.File, error)
	Payload(ctx context.Context, version string) ([]byte, error)
}

type Store interface {
	Catalog
	Files
	Tasks
	Pipeline
	Ping(context.Context) error
}

// Tx contains writes and locking reads that must succeed or roll back together.
type Tx interface {
	LockKey(ctx context.Context, actor, operation, key string) (string, domain.Reply, bool, error)
	SaveKey(ctx context.Context, actor, operation, key, hash string, reply domain.Reply) error
	Audit(ctx context.Context, event domain.Event) error
	Checkpoint(ctx context.Context, run, step string, data any) error

	CreateCard(ctx context.Context, card domain.Card, owner string) (string, error)
	SeedCard(ctx context.Context, externalID string, card domain.Card) error
	LockCard(ctx context.Context, id string) (domain.Initiative, error)
	UpdateCard(ctx context.Context, card domain.Card) error
	SetCurrentRun(ctx context.Context, initiative, run string) error

	VersionBelongs(ctx context.Context, version, initiative string) (bool, error)
	InsertVersion(ctx context.Context, file domain.File, base string, book checks.Book, data []byte) error
	VersionInitiative(ctx context.Context, version string) (string, error)
	PublishVersion(ctx context.Context, version string) (string, error)
	ActivateVersion(ctx context.Context, job domain.Job) error

	NewRun(ctx context.Context, card domain.Card, version, actor, step string) (string, error)
	LockRun(ctx context.Context, run string) (domain.RunState, error)
	ResetRun(ctx context.Context, run string) error
	Completed(ctx context.Context, run string) (bool, error)
	InsertReview(ctx context.Context, initiative domain.Initiative, review domain.Review, actor string) (string, error)

	OwnsLease(ctx context.Context, job domain.Job) (bool, error)
	SaveNovelty(ctx context.Context, run string, result checks.Novelty, blockReason *string) error
	SaveFinance(ctx context.Context, run string, result checks.Finance) error
	Advance(ctx context.Context, run, nextStep, status string) error
	FailStep(ctx context.Context, job domain.Job, status, code, message string, delay time.Duration) error
}
