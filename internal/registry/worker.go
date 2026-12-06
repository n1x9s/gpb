package registry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/n1x9s/gpb/internal/checks"
)

type Worker struct {
	Store
	Model       checks.Model
	Lease       time.Duration
	MaxAttempts int
}
type job struct {
	ID, Initiative, Version, Step, Token string
	Attempt                              int
}

var errLease = errors.New("аренда задачи перешла другому исполнителю")

func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		worked, err := w.Next(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("Обработка очереди", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (w Worker) claim(ctx context.Context) (job, error) {
	var j job
	err := pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `WITH next AS (SELECT id FROM runs WHERE (status='queued' AND available_at<=now()) OR (status='running' AND lease_until<=now()) ORDER BY available_at,created_at FOR UPDATE SKIP LOCKED LIMIT 1)
  UPDATE runs r SET status='running',attempt=attempt+1,lease_token=gen_random_uuid(),lease_until=clock_timestamp()+make_interval(secs=>$1)
  FROM next WHERE r.id=next.id RETURNING r.id::text,initiative_id::text,version_id::text,step,lease_token::text,attempt`, w.Lease.Seconds()).Scan(&j.ID, &j.Initiative, &j.Version, &j.Step, &j.Token, &j.Attempt)
		if err != nil {
			return err
		}
		return event(ctx, tx, j.Initiative, j.Version, j.ID, "worker", "", "step_started", "Начат шаг "+j.Step, map[string]any{"attempt": j.Attempt})
	})
	return j, err
}
func (w Worker) Next(ctx context.Context) (bool, error) {
	j, err := w.claim(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	attempt, cancel := context.WithTimeout(ctx, 240*time.Second)
	defer cancel()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		ticker := time.NewTicker(max(w.Lease/4, time.Millisecond))
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-attempt.Done():
				return
			case <-ticker.C:
				tag, e := w.DB.Exec(attempt, `UPDATE runs SET lease_until=clock_timestamp()+make_interval(secs=>$3) WHERE id=$1 AND lease_token=$2 AND status='running' AND lease_until>clock_timestamp()`, j.ID, j.Token, w.Lease.Seconds())
				if e != nil || tag.RowsAffected() != 1 {
					cancel()
					return
				}
			}
		}
	}()
	start := time.Now()
	var result any
	if j.Attempt > w.MaxAttempts {
		err = checks.Invalid("retry_exhausted", "Исчерпаны попытки восстановления шага.")
	} else {
		result, err = w.execute(attempt, j)
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	duration := time.Since(start)
	finishErr := pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		var owned bool
		e := tx.QueryRow(ctx, `SELECT lease_until>clock_timestamp() AND status='running' AND lease_token=$2 FROM runs WHERE id=$1 FOR UPDATE`, j.ID, j.Token).Scan(&owned)
		if e != nil {
			return e
		}
		if !owned {
			return errLease
		}
		if err != nil {
			return w.failStep(ctx, tx, j, err, duration)
		}
		return w.finish(ctx, tx, j, result, duration)
	})
	if errors.Is(finishErr, errLease) {
		return true, nil
	}
	if finishErr == nil {
		slog.Info("Шаг обработки", "task_id", j.ID, "step", j.Step, "attempt", j.Attempt, "duration_ms", duration.Milliseconds(), "success", err == nil)
	}
	return true, finishErr
}
func (w Worker) execute(ctx context.Context, j job) (any, error) {
	switch j.Step {
	case "publish":
		var key, hash string
		var content []byte
		err := w.DB.QueryRow(ctx, `SELECT v.storage_key,v.sha256,p.content FROM file_versions v JOIN file_payloads p ON p.version_id=v.id WHERE v.id=$1`, j.Version).Scan(&key, &hash, &content)
		if err != nil {
			return nil, err
		}
		if err = publish(w.Files, key, hash, content); err != nil {
			return nil, err
		}
		return map[string]any{"sha256": hash, "storage_key": key}, nil
	case "novelty":
		return w.compareRegistry(ctx, j)
	case "finance":
		var card checks.Card
		var book checks.Book
		if err := w.DB.QueryRow(ctx, "SELECT r.card,v.workbook FROM runs r JOIN file_versions v ON v.id=r.version_id WHERE r.id=$1", j.ID).Scan(&card, &book); err != nil {
			return nil, err
		}
		return w.Model.Finance(ctx, card, book)
	}
	return nil, fmt.Errorf("неизвестный шаг %s", j.Step)
}
func publish(root, key, hash string, content []byte) error {
	if !filepath.IsLocal(key) || digest(content) != hash {
		return checks.Invalid("integrity_error", "Контрольная сумма исходного файла не совпала.")
	}
	path := filepath.Join(root, key)
	verify := func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if digest(data) != hash {
			return checks.Invalid("integrity_error", "Сохранённая копия Excel имеет другую контрольную сумму.")
		}
		return nil
	}
	if err := verify(); !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".publish-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(content); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Link(f.Name(), path); err != nil && !os.IsExist(err) {
		return err
	}
	return verify()
}
func (w Worker) failStep(ctx context.Context, tx pgx.Tx, j job, cause error, d time.Duration) error {
	var p *checks.Problem
	if !errors.As(cause, &p) {
		p = &checks.Problem{Code: "processing_unavailable", Message: "Технический сбой обработки. Завершённые шаги сохранены.", Temporary: true}
		slog.Error("Ошибка зависимости", "task_id", j.ID, "step", j.Step, "error", cause)
	}
	status, name := "failed", "technical_failure"
	if p.Temporary && j.Attempt < w.MaxAttempts {
		status, name = "queued", "step_retry"
	}
	_, err := tx.Exec(ctx, `UPDATE runs SET status=$2,error_code=$3,error_message=$4,lease_token=NULL,lease_until=NULL,available_at=now()+make_interval(secs=>$5),finished_at=CASE WHEN $2='failed' THEN now() END WHERE id=$1`, j.ID, status, p.Code, p.Message, float64(j.Attempt*j.Attempt*2))
	if err != nil {
		return err
	}
	return event(ctx, tx, j.Initiative, j.Version, j.ID, "worker", "", name, p.Message, map[string]any{"step": j.Step, "code": p.Code, "attempt": j.Attempt, "duration_ms": d.Milliseconds()})
}
func (w Worker) finish(ctx context.Context, tx pgx.Tx, j job, result any, d time.Duration) error {
	next, status := "done", "completed"
	details := map[string]any{"step": j.Step, "attempt": j.Attempt, "duration_ms": d.Milliseconds()}
	if j.Step != "publish" {
		details["model"] = w.Model.Model
		details["method"] = checks.MethodVersion
	}
	switch j.Step {
	case "publish":
		card, err := lockCard(ctx, tx, j.Initiative)
		if err != nil {
			return err
		}
		var base string
		err = tx.QueryRow(ctx, `UPDATE file_versions SET publication_status='ready',published_at=now() WHERE id=$1 RETURNING coalesce(base_version_id::text,'')`, j.Version).Scan(&base)
		if err != nil {
			return err
		}
		if card.Version != base {
			if err = checkpoint(ctx, tx, j.ID, "publish", result); err != nil {
				return err
			}
			return w.failStep(ctx, tx, j, checks.Invalid("base_version_conflict", "Параллельно появилась новая версия. Черновик сохранён. Объедините правки и загрузите файл на базе текущей версии."), d)
		}
		_, err = tx.Exec(ctx, `UPDATE file_versions SET version_no=(SELECT coalesce(max(version_no),0)+1 FROM file_versions WHERE initiative_id=$2) WHERE id=$1`, j.Version, j.Initiative)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE initiatives SET current_version_id=$2,current_task_id=$3,revision=revision+1,updated_at=now() WHERE id=$1`, j.Initiative, j.Version, j.ID)
		if err != nil {
			return err
		}
		next, status = "novelty", "queued"
	case "novelty":
		n := result.(checks.Novelty)
		details["status"] = n.Status
		details["compared"] = n.Compared
		details["matches"] = n.Matches
		var block *string
		if n.Status == "similar" {
			reason := "similar_initiatives"
			block = &reason
		} else {
			next, status = "finance", "queued"
		}
		if _, err := tx.Exec(ctx, "UPDATE runs SET novelty=$2,block_reason=$3 WHERE id=$1", j.ID, n, block); err != nil {
			return err
		}
	case "finance":
		f := result.(checks.Finance)
		for i := range f.Checks {
			f.Checks[i].ID = uuid()
		}
		result = f
		details["status"] = f.Status
		var issues []checks.Finding
		for _, c := range f.Checks {
			if c.Outcome == "error" || c.Outcome == "missing" {
				issues = append(issues, c)
			}
		}
		details["findings"] = issues
		if _, err := tx.Exec(ctx, "UPDATE runs SET finance=$2 WHERE id=$1", j.ID, f); err != nil {
			return err
		}
	}
	if err := checkpoint(ctx, tx, j.ID, j.Step, map[string]any{"output": result, "model": modelFor(j.Step, w.Model.Model), "method": checks.MethodVersion}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE runs SET step=$2,status=$3,attempt=0,available_at=now(),lease_until=NULL,lease_token=NULL,error_code=NULL,error_message=NULL,finished_at=CASE WHEN $3='completed' THEN now() END WHERE id=$1`, j.ID, next, status); err != nil {
		return err
	}
	return event(ctx, tx, j.Initiative, j.Version, j.ID, "worker", "", "step_completed", "Завершён шаг "+j.Step, details)
}
func modelFor(step, model string) string {
	if step == "publish" {
		return ""
	}
	return model
}

// Reconcile walks the complete archive in bounded pages. Database bytes remain the canonical copy.
func (w Worker) Reconcile(ctx context.Context) {
	var cursor string
	for ctx.Err() == nil {
		rows, err := w.DB.Query(ctx, `SELECT id::text,storage_key,sha256 FROM file_versions WHERE publication_status='ready' AND ($1='' OR id>NULLIF($1,'')::uuid) ORDER BY id LIMIT 32`, cursor)
		if err == nil {
			type file struct{ id, key, hash string }
			var files []file
			for rows.Next() {
				var f file
				if err = rows.Scan(&f.id, &f.key, &f.hash); err != nil {
					break
				}
				files = append(files, f)
			}
			rows.Close()
			for _, f := range files {
				cursor = f.id
				if _, e := os.Stat(filepath.Join(w.Files, f.key)); e == nil {
					continue
				}
				var b []byte
				if e := w.DB.QueryRow(ctx, "SELECT content FROM file_payloads WHERE version_id=$1", f.id).Scan(&b); e == nil {
					if e = publish(w.Files, f.key, f.hash, b); e != nil {
						slog.Warn("Восстановление копии Excel", "version_id", f.id, "error", e)
					} else {
						slog.Info("Копия Excel восстановлена", "version_id", f.id)
					}
				}
			}
			if len(files) < 32 {
				cursor = ""
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
