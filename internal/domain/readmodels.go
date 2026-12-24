package domain

import (
	"encoding/json"
	"time"
)

// RegistryCard represents one initiative in the registry, with the most recent
// completed financial assessment and the state of the current run.
type RegistryCard struct {
	AutoReturned         bool            `json:"auto_returned"`
	BoardStatus          string          `json:"board_status,omitempty"`
	VersionNo            *int            `json:"version_no,omitempty"`
	ID                   string          `json:"id"`
	ExternalID           *string         `json:"external_id"`
	Title                string          `json:"title"`
	Description          string          `json:"description"`
	Department           string          `json:"department"`
	Stage                string          `json:"stage"`
	Process              string          `json:"process"`
	ExpectedOutcome      string          `json:"expected_outcome"`
	CreatedBy            string          `json:"created_by"`
	ReviewerID           string          `json:"reviewer_id"`
	ExecutorID           string          `json:"executor_id"`
	Source               string          `json:"source"`
	Revision             int64           `json:"revision"`
	CurrentVersionID     *string         `json:"current_version_id"`
	CurrentTaskID        *string         `json:"current_task_id"`
	CreatedAt            time.Time       `json:"created_at"`
	UpdatedAt            time.Time       `json:"updated_at"`
	ProcessingStatus     *string         `json:"processing_status"`
	CurrentStep          *string         `json:"current_step"`
	NoveltyStatus        *string         `json:"novelty_status"`
	CurrentFinanceStatus *string         `json:"current_finance_status"`
	BlockReason          *string         `json:"block_reason"`
	ErrorCode            *string         `json:"error_code"`
	ValidationStatus     *string         `json:"validation_status"`
	ValidationTaskID     *string         `json:"validation_task_id"`
	ValidationSource     *string         `json:"validation_source"`
	NoveltySource        *string         `json:"novelty_source"`
	Amount               json.RawMessage `json:"amount"`
}

type RegistryPage struct {
	Total int64          `json:"total"`
	Items []RegistryCard `json:"items"`
}

type VersionSummary struct {
	ID                string    `json:"id"`
	VersionNo         *int      `json:"version_no"`
	CreatedAt         time.Time `json:"created_at"`
	PublicationStatus string    `json:"publication_status"`
}

// Historical report snapshots retain every field supplied by their method version.
type CardDetail struct {
	RegistryCard
	Novelty         json.RawMessage  `json:"novelty"`
	Finance         json.RawMessage  `json:"finance"`
	HistoryURL      string           `json:"history_url"`
	Versions        []VersionSummary `json:"versions"`
	SnapshotCurrent *bool            `json:"snapshot_current"`
	CanReview       bool             `json:"can_review"`
	ObserverSummary json.RawMessage `json:"observer_summary,omitempty"`
	ObserverOnly    bool             `json:"observer_only"`
}

type FileVersion struct {
	VersionSummary
	InitiativeID  string     `json:"initiative_id"`
	BaseVersionID *string    `json:"base_version_id"`
	Filename      string     `json:"filename"`
	SizeBytes     int        `json:"size_bytes"`
	SHA256        string     `json:"sha256"`
	UploadedBy    string     `json:"uploaded_by"`
	PublishedAt   *time.Time `json:"published_at"`
}

type VersionHistory struct {
	VersionID         string           `json:"version_id"`
	VersionNo         *int             `json:"version_no"`
	Filename          string           `json:"filename"`
	SHA256            string           `json:"sha256"`
	PublicationStatus string           `json:"publication_status"`
	UploadedAt        time.Time        `json:"uploaded_at"`
	Tasks             []PreviousTask   `json:"tasks"`
	Reviews           []PreviousReview `json:"reviews"`
}

type PreviousTask struct {
	TaskID          string          `json:"task_id"`
	Status          string          `json:"status"`
	Step            string          `json:"step"`
	Attempt         int             `json:"attempt"`
	SnapshotCurrent bool            `json:"snapshot_current"`
	Novelty         json.RawMessage `json:"novelty"`
	Finance         json.RawMessage `json:"finance"`
	BlockReason     *string         `json:"block_reason"`
	ErrorCode       *string         `json:"error_code"`
	CreatedAt       time.Time       `json:"created_at"`
}

type PreviousReview struct {
	ID           string    `json:"id"`
	InitiativeID string    `json:"initiative_id"`
	VersionID    string    `json:"version_id"`
	RunID        string    `json:"run_id"`
	Decision     string    `json:"decision"`
	Comment      string    `json:"comment"`
	ReviewerID   string    `json:"reviewer_id"`
	ReviewMode   string    `json:"review_mode"`
	Revision     int64     `json:"revision"`
	CreatedAt    time.Time `json:"created_at"`
}

type TaskDetail struct {
	TaskID           string          `json:"task_id"`
	ResultID         *string         `json:"result_id"`
	InitiativeID     string          `json:"initiative_id"`
	VersionID        string          `json:"version_id"`
	ProcessingStatus string          `json:"processing_status"`
	Step             string          `json:"step"`
	Attempt          int             `json:"attempt"`
	Novelty          json.RawMessage `json:"novelty"`
	Finance          json.RawMessage `json:"finance"`
	BlockReason      *string         `json:"block_reason"`
	ErrorCode        *string         `json:"error_code"`
	ErrorMessage     *string         `json:"error_message"`
	CreatedAt        time.Time       `json:"created_at"`
	FinishedAt       *time.Time      `json:"finished_at"`
	Checkpoints      []Checkpoint    `json:"checkpoints"`
	SnapshotCurrent  bool            `json:"snapshot_current"`
}

type Checkpoint struct {
	Step       string    `json:"step"`
	FinishedAt time.Time `json:"finished_at"`
}

type AuditEntry struct {
	ID           int64           `json:"id"`
	InitiativeID *string         `json:"initiative_id"`
	VersionID    *string         `json:"version_id"`
	RunID        *string         `json:"run_id"`
	Actor        string          `json:"actor"`
	RequestID    *string         `json:"request_id"`
	Event        string          `json:"event"`
	Message      string          `json:"message"`
	Details      json.RawMessage `json:"details"`
	CreatedAt    time.Time       `json:"created_at"`
}

type Analytics struct {
	Annual        json.RawMessage      `json:"annual"`
	Financial     json.RawMessage      `json:"financial"`
	Estimates     json.RawMessage      `json:"estimates"`
	Imported      json.RawMessage      `json:"imported"`
	Total         int64                `json:"total"`
	Counts        []CountByDepartment  `json:"counts"`
	Effects       []EffectByDepartment `json:"effects"`
	WithoutAmount int64                `json:"without_amount"`
	Monthly       []CountByMonth       `json:"monthly"`
}

type CountByDepartment struct {
	Decision    string `json:"decision"`
	Status      string `json:"status"`
	Department  string `json:"department"`
	Stage       string `json:"stage"`
	Initiatives int64  `json:"initiatives"`
}

type EffectByDepartment struct {
	Status       string      `json:"status"`
	Department   string      `json:"department"`
	Kind         string      `json:"kind"`
	Period       string      `json:"period"`
	Initiatives  int64       `json:"initiatives"`
	TotalKopecks json.Number `json:"total_kopecks"`
}

type CountByMonth struct {
	Month       string `json:"month"`
	Initiatives int64  `json:"initiatives"`
}
