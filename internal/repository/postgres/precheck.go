package postgres

import (
	"context"
	"encoding/json"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
)

func (q *transaction) SavePrecheckContext(ctx context.Context, run string, contextData []byte, previousTask string) (string, error) {
	var contextVersion string
	err := q.tx.QueryRow(ctx, `UPDATE runs SET
 precheck_context = CASE
   WHEN $2 = '' OR $2 = 'null' OR $2 = '{}' THEN NULL
   ELSE $2::jsonb
 END,
 precheck_previous_task_id = NULLIF($3,'')::uuid
 WHERE id=$1
 RETURNING precheck_context_version`, run, string(contextData), previousTask).Scan(&contextVersion)
	return contextVersion, translate(err)
}

func (q *transaction) SavePrecheckResult(ctx context.Context, run string, public, aiInput []byte) error {
	// A workbook-level disclaimer applies to all of its sheets, including
	// direct imported pairs. Store this alongside (not inside) the immutable packet.
	var book checks.Book
	if err := q.tx.QueryRow(ctx, `SELECT v.workbook FROM runs r JOIN file_versions v ON v.id=r.version_id WHERE r.id=$1`, run).Scan(&book); err != nil {
		return err
	}
	_, err := q.tx.Exec(ctx, `UPDATE runs SET precheck=$2::jsonb||jsonb_build_object('conditional_units',$4::boolean), precheck_ai_input=NULLIF($3,'')::jsonb WHERE id=$1`, run, string(public), string(aiInput), book.ConditionalUnits())
	return err
}

func (q *transaction) WaitClarification(ctx context.Context, run string) error {
	_, err := q.tx.Exec(ctx, `UPDATE runs SET status='waiting_clarification',step='precheck',
 lease_token=NULL,lease_until=NULL,available_at=now(),error_code=NULL,error_message=NULL,finished_at=NULL
 WHERE id=$1`, run)
	return err
}

func (q *transaction) RunReviewState(ctx context.Context, run string) (domain.Card, string, error) {
	var card domain.Card
	var status string
	err := q.tx.QueryRow(ctx, `SELECT card, coalesce(precheck->>'status','') FROM runs WHERE id=$1 FOR UPDATE`, run).Scan(&card, &status)
	return card, status, translate(err)
}

var _ Pipeline = (*Store)(nil)

func (s *Store) PrecheckInput(ctx context.Context, run string) (checks.PrecheckInput, error) {
	var in checks.PrecheckInput
	var contextData []byte
	err := s.pool.QueryRow(ctx, `SELECT t.id::text,t.initiative_id::text,t.version_id::text,v.sha256,
 t.precheck_context_version,coalesce(t.precheck_context,'null'::jsonb),p.content
 FROM runs t
 JOIN file_versions v ON v.id=t.version_id
 JOIN file_payloads p ON p.version_id=v.id
 WHERE t.id=$1`, run).Scan(&in.TaskID, &in.InitiativeID, &in.VersionID, &in.SourceSHA256, &in.ContextVersion, &contextData, &in.Content)
	if err != nil {
		return in, translate(err)
	}
	in.Context = append(json.RawMessage(nil), contextData...)
	return in, nil
}

func (s *Store) Precheck(ctx context.Context, run string) (domain.View[json.RawMessage], error) {
	var view domain.View[json.RawMessage]
	err := s.pool.QueryRow(ctx, `SELECT coalesce(t.precheck,'{}'::jsonb) || jsonb_build_object(
 'task_id', t.id,
 'initiative_id', t.initiative_id,
 'version_id', t.version_id,
 'source_sha256', v.sha256,
 'context_version', t.precheck_context_version,
 'rules_version', t.precheck->'rules_version',
 'status', coalesce(t.precheck->>'status','pending'),
 'questions', coalesce(t.precheck->'questions','[]'::jsonb),
 'draft_selection', coalesce(t.precheck->'draft_selection','{}'::jsonb),
 'error', coalesce(t.precheck->'error','null'::jsonb),
 'context', coalesce(t.precheck_context,'null'::jsonb)
), i.created_by, v.version_no IS NULL, i.reviewer_id, i.id::text
 FROM runs t
 JOIN initiatives i ON i.id=t.initiative_id
 JOIN file_versions v ON v.id=t.version_id
 WHERE t.id=$1`, run).Scan(&view.Data, &view.Owner, &view.Draft, &view.Reviewer, &view.Initiative)
	return view, translate(err)
}
