package registry

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *Server) rerun(w http.ResponseWriter, r *http.Request, u User) error {
	var in struct {
		Revision *int64 `json:"expected_revision"`
	}
	if r.ContentLength != 0 {
		if err := body(w, r, &in); err != nil {
			return err
		}
	}
	ctx := r.Context()
	version := r.PathValue("id")
	return s.mutate(w, r, u, in, func(tx pgx.Tx) (int, any, error) {
		var id string
		if err := tx.QueryRow(ctx, "SELECT initiative_id::text FROM file_versions WHERE id=$1", version).Scan(&id); err != nil {
			return 0, nil, err
		}
		c, err := lockCard(ctx, tx, id)
		if err != nil {
			return 0, nil, err
		}
		if !u.canReadFile(c.Owner) {
			return 0, nil, denied()
		}
		if c.Version != version || (in.Revision != nil && *in.Revision != c.Revision) {
			return 0, nil, conflict()
		}
		run, err := newRun(ctx, tx, c.Card, version, u.ID, "novelty")
		if err != nil {
			return 0, nil, err
		}
		if _, err = tx.Exec(ctx, "UPDATE initiatives SET current_task_id=$2,revision=revision+1,updated_at=now() WHERE id=$1", id, run); err != nil {
			return 0, nil, err
		}
		if err = checkpoint(ctx, tx, run, "intake", map[string]string{"reused_version_id": version}); err != nil {
			return 0, nil, err
		}
		err = event(ctx, tx, id, version, run, u.ID, r.Header.Get("X-Request-ID"), "check_requested", "Запрошена новая проверка сохранённой версии.", nil)
		return 202, map[string]any{"task_id": run, "version_id": version, "processing_status": "queued", "status_url": "/api/v1/tasks/" + run}, err
	})
}

const taskSelect = `SELECT jsonb_build_object('task_id',t.id,'result_id',CASE WHEN t.status='completed' THEN t.id END,
 'initiative_id',t.initiative_id,'version_id',t.version_id,'processing_status',t.status,'step',t.step,'attempt',t.attempt,
 'novelty',t.novelty,'finance',t.finance,'block_reason',t.block_reason,'error_code',t.error_code,'error_message',t.error_message,
 'created_at',t.created_at,'finished_at',t.finished_at,'checkpoints',coalesce((SELECT jsonb_agg(jsonb_build_object('step',c.step,'finished_at',c.finished_at) ORDER BY c.finished_at,c.step) FROM checkpoints c WHERE c.run_id=t.id),'[]'::jsonb)),
 i.created_by,v.version_no IS NULL,t.status FROM runs t JOIN initiatives i ON i.id=t.initiative_id JOIN file_versions v ON v.id=t.version_id WHERE t.id=$1`

func (s *Server) showTask(w http.ResponseWriter, r *http.Request, u User, completed bool) error {
	var out json.RawMessage
	var owner, status string
	var draft bool
	if err := s.DB.QueryRow(r.Context(), taskSelect, r.PathValue("id")).Scan(&out, &owner, &draft, &status); err != nil {
		return err
	}
	if draft && !u.canReadFile(owner) {
		return denied()
	}
	if completed && status != "completed" {
		return fail(409, "result_not_ready", "Итог пока отсутствует. Состояние и причина технического сбоя доступны в карточке задачи.")
	}
	respond(w, 200, out)
	return nil
}
func (s *Server) task(w http.ResponseWriter, r *http.Request, u User) error {
	return s.showTask(w, r, u, false)
}
func (s *Server) result(w http.ResponseWriter, r *http.Request, u User) error {
	return s.showTask(w, r, u, true)
}
func (s *Server) logs(w http.ResponseWriter, r *http.Request, u User) error {
	var out json.RawMessage
	var owner string
	err := s.DB.QueryRow(r.Context(), `SELECT coalesce((SELECT jsonb_agg(to_jsonb(a) ORDER BY a.id) FROM audit_events a WHERE a.run_id=t.id),'[]'::jsonb),i.created_by FROM runs t JOIN initiatives i ON i.id=t.initiative_id WHERE t.id=$1`, r.PathValue("id")).Scan(&out, &owner)
	if err != nil {
		return err
	}
	if !u.canReadFile(owner) {
		return denied()
	}
	respond(w, 200, map[string]any{"events": out})
	return nil
}
func (s *Server) retry(w http.ResponseWriter, r *http.Request, u User) error {
	ctx := r.Context()
	run := r.PathValue("id")
	return s.mutate(w, r, u, run, func(tx pgx.Tx) (int, any, error) {
		var owner, id, version, step, status, code string
		err := tx.QueryRow(ctx, `SELECT i.created_by,t.initiative_id::text,t.version_id::text,t.step,t.status,coalesce(t.error_code,'') FROM runs t JOIN initiatives i ON i.id=t.initiative_id WHERE t.id=$1 FOR UPDATE OF t`, run).Scan(&owner, &id, &version, &step, &status, &code)
		if err != nil {
			return 0, nil, err
		}
		if !u.canReadFile(owner) {
			return 0, nil, denied()
		}
		if status != "failed" || code == "base_version_conflict" {
			return 0, nil, fail(409, "retry_unavailable", "Повтор доступен после технического сбоя. При конфликте версий загрузите объединённый файл.")
		}
		if _, err = tx.Exec(ctx, "UPDATE runs SET status='queued',attempt=0,available_at=now(),finished_at=NULL,error_code=NULL,error_message=NULL WHERE id=$1", run); err != nil {
			return 0, nil, err
		}
		err = event(ctx, tx, id, version, run, u.ID, r.Header.Get("X-Request-ID"), "resumed", "Проверка продолжится с шага "+step, nil)
		return 202, map[string]any{"task_id": run, "processing_status": "queued", "step": step}, err
	})
}
func (s *Server) review(w http.ResponseWriter, r *http.Request, u User) error {
	if u.Role != "reviewer" && u.Role != "admin" {
		return denied()
	}
	var in struct {
		Version  string `json:"version_id"`
		Run      string `json:"task_id"`
		Result   string `json:"result_id"`
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
		Revision *int64 `json:"expected_revision"`
	}
	if err := body(w, r, &in); err != nil {
		return err
	}
	if in.Run == "" {
		in.Run = in.Result
	}
	if in.Revision == nil || !uuidPattern.MatchString(in.Version) || !uuidPattern.MatchString(in.Run) || (in.Result != "" && in.Result != in.Run) || (in.Decision != "approved" && in.Decision != "changes_requested") || (in.Decision == "changes_requested" && strings.TrimSpace(in.Comment) == "") {
		return fail(422, "invalid_review", "Укажите версию, задачу, ревизию, решение и причину возврата на доработку.")
	}
	ctx := r.Context()
	return s.mutate(w, r, u, in, func(tx pgx.Tx) (int, any, error) {
		c, err := lockCard(ctx, tx, r.PathValue("id"))
		if err != nil {
			return 0, nil, err
		}
		if c.Version != in.Version || c.Run != in.Run || c.Revision != *in.Revision {
			return 0, nil, conflict()
		}
		var finished bool
		if err = tx.QueryRow(ctx, "SELECT status='completed' FROM runs WHERE id=$1", in.Run).Scan(&finished); err != nil {
			return 0, nil, err
		}
		if !finished {
			return 0, nil, fail(409, "result_not_ready", "Дождитесь заключения по этой версии.")
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO reviews(initiative_id,version_id,run_id,decision,comment,reviewer_id,revision) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`, c.ID, c.Version, c.Run, in.Decision, in.Comment, u.ID, c.Revision+1).Scan(&id)
		if err != nil {
			return 0, nil, err
		}
		if _, err = tx.Exec(ctx, "UPDATE initiatives SET revision=revision+1,updated_at=now() WHERE id=$1", c.ID); err != nil {
			return 0, nil, err
		}
		err = event(ctx, tx, c.ID, c.Version, c.Run, u.ID, r.Header.Get("X-Request-ID"), "review_recorded", "Сохранено решение проверяющего.", map[string]string{"decision": in.Decision, "review_id": id})
		return 201, map[string]any{"review_id": id, "revision": c.Revision + 1}, err
	})
}
