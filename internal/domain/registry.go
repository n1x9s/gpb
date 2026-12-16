package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

type Role string

const (
	Author   Role = "author"
	Reviewer Role = "reviewer"
	Manager  Role = "manager"
	Admin    Role = "admin"
)

type User struct {
	WorkspaceAdmin bool   `json:"workspace_admin,omitempty"`
	ID             string `json:"id"`
	Role           Role   `json:"role"`
}

func (u User) CanReadFile(owner, reviewer string) bool {
	return u.ID == owner || u.Role == Admin || (u.Role == Reviewer && reviewer != "" && u.ID == reviewer)
}
func (u User) CanView(owner, reviewer string) bool {
	return u.Role == Manager || u.CanReadFile(owner, reviewer)
}
func (u User) CanViewAll() bool { return u.Role == Admin || u.Role == Manager }

func (u User) CanWrite(owner string) bool { return u.ID == owner || u.Role == Admin }
func (u User) CanReview() bool            { return u.Role == Reviewer || u.Role == Admin }
func (u User) CanRun(owner, reviewer string) bool {
	return u.CanWrite(owner) || (reviewer != "" && u.ID == reviewer && u.CanReview())
}

type Initiative struct {
	Card
	Owner, Version, Run string
	Revision            int64
}

type EditCard struct {
	Title, Description, Department, Stage, Process *string
	ExpectedOutcome                                *string `json:"expected_outcome"`
	ReviewerID                                     *string `json:"reviewer_id"`
	ExecutorID                                     *string `json:"executor_id"`
	Revision                                       *int64  `json:"expected_revision"`
}

type Review struct {
	Version    string `json:"version_id"`
	Run        string `json:"task_id"`
	Result     string `json:"result_id"`
	Decision   string `json:"decision"`
	Comment    string `json:"comment"`
	Revision   *int64 `json:"expected_revision"`
	ReviewMode string `json:"review_mode,omitempty"`
}

type Filter struct {
	EffectYear, LaunchYear, Quarter                int
	Team                                           string
	Search, Department, Stage, Validation, Novelty string
	BoardStatus, Participation, Actor              string
	VisibilityActor                                string
	ViewAll, ViewerReviewer                        bool
	From, Until                                    *time.Time
}

type Page struct{ Limit, Offset int }
type View[T any] struct {
	Data                                T
	Owner, Reviewer, Status, Initiative string
	Draft                               bool
}

type File struct {
	ID, Initiative, Filename, Key, Hash, Owner, Reviewer string
	Size                                                 int
}

type RunState struct {
	Owner, Initiative, Version, Step, Status, ErrorCode string
	AutoReturned                                        bool
	FinanceStatus                                       string
}
type Job struct {
	ID, Initiative, Version, Step, Token string
	Attempt                              int
}

type Event struct {
	Initiative, Version, Run, Actor, Request, Name, Message string
	Details                                                 any
}

type Request struct {
	User                      User
	Key, RequestID, Operation string
	ResponseCode              int
}

// Reply keeps a mutation's original representation for idempotent replays.
type Reply struct {
	Status int
	Body   json.RawMessage
}

type EditResult struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type Accepted struct {
	Task           string `json:"task_id"`
	Version        string `json:"version_id,omitempty"`
	Initiative     string `json:"initiative_id,omitempty"`
	Status         string `json:"processing_status"`
	Publication    string `json:"publication_status,omitempty"`
	Step           string `json:"step,omitempty"`
	URL            string `json:"status_url,omitempty"`
	ContextVersion string `json:"context_version,omitempty"`
}

type ReviewResult struct {
	ID       string `json:"review_id"`
	Revision int64  `json:"revision"`
}

var validID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidID(s string) bool { return validID.MatchString(s) }

func NewID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func Digest(data []byte) string { hash := sha256.Sum256(data); return hex.EncodeToString(hash[:]) }
