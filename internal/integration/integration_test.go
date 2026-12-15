package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
	"github.com/n1x9s/gpb/internal/service"
	"github.com/n1x9s/gpb/internal/storage"
	"github.com/n1x9s/gpb/internal/transport/httpapi"
	"github.com/n1x9s/gpb/internal/worker"
)

type integration struct {
	t             *testing.T
	DB            *pgxpool.Pool
	Files         string
	repo          *postgres.Store
	pipeline      *service.Pipeline
	worker        worker.Worker
	http          http.Handler
	calls         atomic.Int32
	duplicate     atomic.Bool
	failLastBatch atomic.Bool
	fullBatches   atomic.Int32
}

func newIntegration(t *testing.T) *integration {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Укажите TEST_DATABASE_URL для теста PostgreSQL и HTTP API.")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_" + strings.ReplaceAll(domain.NewID(), "-", "")
	if _, err = root.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); root.Close() })
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	h := &integration{t: t, DB: db, Files: t.TempDir(), repo: postgres.New(db)}
	archive := storage.Directory{Root: h.Files}
	if err = h.repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = h.repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	srv, err := httpapi.New(service.Initiatives{Repo: h.repo}, service.Files{Repo: h.repo, Archive: archive}, service.Tasks{Repo: h.repo}, h.repo.Ping, "ann:author:pw,other:author:pw,rev:reviewer:pw,rev2:reviewer+workspace:pw,mgr:manager:pw")
	if err != nil {
		t.Fatal(err)
	}
	h.http = srv.Handler()
	provider := httptest.NewServer(http.HandlerFunc(h.mock))
	t.Cleanup(provider.Close)
	h.pipeline = &service.Pipeline{Repo: h.repo, Archive: archive, Analyzer: checks.Model{BaseURL: provider.URL + "/v1", Model: "contract-fixture"}, ModelName: "contract-fixture", MaxAttempts: 3}
	h.worker = worker.Worker{Queue: h.repo, Pipeline: h.pipeline, Lease: time.Minute}
	return h
}
func (h *integration) mock(w http.ResponseWriter, r *http.Request) {
	var request struct{ Messages []struct{ Content string } }
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) != 2 {
		http.Error(w, "bad request", 400)
		return
	}
	var input struct {
		Candidates []domain.Card
		Workbook   checks.Book
	}
	if err := json.Unmarshal([]byte(request.Messages[1].Content), &input); err != nil {
		http.Error(w, "bad context", 400)
		return
	}
	var answer any
	if strings.Contains(request.Messages[0].Content, "GPB_NOVELTY") {
		if len(input.Candidates) == checks.ComparisonBatch {
			h.fullBatches.Add(1)
		}
		if len(input.Candidates) == 1 && h.failLastBatch.Swap(false) {
			http.Error(w, "fixture unavailable", 503)
			return
		}
		comparisons := []map[string]any{}
		for _, c := range input.Candidates {
			comparisons = append(comparisons, map[string]any{"initiative_id": c.ID, "similar": h.duplicate.Load(), "reason": "Проверены бизнес-задача и процесс."})
		}
		answer = map[string]any{"comparisons": comparisons}
	} else {
		h.calls.Add(1)
		idx := input.Workbook.Index()
		anchor := checks.Ref{Sheet: "Экономика", Cell: "A1"}
		findings := []checks.Finding{}
		for _, rule := range checks.Rules {
			f := checks.Finding{Rule: rule.ID, Outcome: "ok", Explanation: "Ответ тестового REST-провайдера.", Evidence: []checks.Ref{anchor}}
			if rule.ID == "net_costs" && (idx[checks.Ref{Sheet: "Экономика", Cell: "B6"}].Number == "" || idx[checks.Ref{Sheet: "Экономика", Cell: "B4"}].Number == "") {
				f.Outcome = "missing"
				f.Action = "Укажите размер затрат и источник."
			}
			findings = append(findings, f)
		}
		var amount *checks.AmountSource
		ref := checks.Ref{Sheet: "Экономика", Cell: "B7"}
		if idx[ref].Number != "" && idx[ref].Fault == "" {
			amount = &checks.AmountSource{Ref: ref, Unit: "rub", Period: "annual", Kind: "forecast"}
		}
		var components []checks.Component
		if idx[checks.Ref{Sheet: "Экономика", Cell: "B8"}].Number != "" {
			for i, cell := range []string{"B8", "B5", "B6"} {
				op := "subtract"
				if i == 0 {
					op = "add"
				}
				components = append(components, checks.Component{Ref: checks.Ref{Sheet: "Экономика", Cell: cell}, Unit: "rub", Operation: op})
			}
		}
		answer = map[string]any{"checks": findings, "amount": amount, "components": components}
	}
	data, _ := json.Marshal(answer)
	json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": string(data)}}}})
}

type object = map[string]any

func TestInitiativeVisibilityFollowsAuthorAndAssignedReviewer(t *testing.T) {
	h := newIntegration(t)
	id := h.create("Приватная инициатива")
	card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	h.json(200, "PATCH", "/initiatives/"+id, "ann", "", object{"expected_revision": card["revision"], "executor_id": "other"})
	up := h.upload(202, id, "verified.xlsx", "")
	run, version := up["task_id"].(string), up["version_id"].(string)
	if worked, err := h.worker.Next(context.Background()); !worked || err != nil {
		t.Fatalf("publish: %v %v", worked, err)
	}
	for _, user := range []string{"ann", "rev"} {
		if v := h.json(200, "GET", "/initiatives", user, "", nil); v["total"] != float64(1) {
			t.Fatalf("%s list %+v", user, v)
		}
		if v := h.json(200, "GET", "/analytics", user, "", nil); v["total"] != float64(1) {
			t.Fatalf("%s analytics %+v", user, v)
		}
		h.json(200, "GET", "/initiatives/"+id, user, "", nil)
		h.json(200, "GET", "/initiatives/"+id+"/history", user, "", nil)
		h.json(200, "GET", "/initiatives/"+id+"/messages", user, "", nil)
		h.json(200, "GET", "/tasks/"+run, user, "", nil)
		h.json(200, "GET", "/tasks/"+run+"/precheck", user, "", nil)
		h.json(200, "GET", "/tasks/"+run+"/logs", user, "", nil)
		h.json(200, "GET", "/file-versions/"+version, user, "", nil)
	}
	for _, user := range []string{"rev2", "other"} {
		if v := h.json(200, "GET", "/initiatives", user, "", nil); v["total"] != float64(0) {
			t.Fatalf("%s list %+v", user, v)
		}
		if v := h.json(200, "GET", "/analytics", user, "", nil); v["total"] != float64(0) {
			t.Fatalf("%s analytics %+v", user, v)
		}
		h.json(404, "GET", "/initiatives/"+id, user, "", nil)
		h.json(404, "GET", "/initiatives/"+id+"/history", user, "", nil)
		h.json(404, "GET", "/initiatives/"+id+"/messages", user, "", nil)
		h.json(404, "GET", "/initiatives/"+id+"/role-transfers", user, "", nil)
		h.json(404, "POST", "/initiatives/"+id+"/messages", user, "", object{"version_id": version, "text": "Текст"})
		h.json(403, "GET", "/tasks/"+run, user, "", nil)
		h.json(403, "GET", "/tasks/"+run+"/precheck", user, "", nil)
		h.json(403, "GET", "/tasks/"+run+"/logs", user, "", nil)
		h.json(403, "GET", "/file-versions/"+version, user, "", nil)
		h.json(403, "GET", "/file-versions/"+version+"/download", user, "", nil)
	}
	if v := h.json(200, "GET", "/analytics", "mgr", "", nil); v["total"] != float64(1) {
		t.Fatal(v)
	}
	h.json(200, "GET", "/initiatives/"+id, "mgr", "", nil)
	h.json(403, "GET", "/file-versions/"+version+"/download", "mgr", "", nil)
	card = h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	h.json(200, "POST", "/initiatives/"+id+"/role-transfers", "ann", "", object{"role": "validator", "target_id": "rev2", "reason": "Передача", "expected_revision": card["revision"]})
	h.json(404, "GET", "/initiatives/"+id, "rev", "", nil)
	h.json(403, "GET", "/tasks/"+run, "rev", "", nil)
	h.json(200, "GET", "/initiatives/"+id, "rev2", "", nil)
	h.json(200, "GET", "/tasks/"+run, "rev2", "", nil)
}

func TestExecutorAssignmentIsStoredAuditedAndGrantsNoRights(t *testing.T) {
	h := newIntegration(t)
	users := h.json(200, "GET", "/users", "ann", "", nil)
	if len(users["items"].([]any)) != 5 {
		t.Fatal(users)
	}
	input := object{"title": "Исполнитель", "description": "Обработка данных", "department": "Операции", "stage": "pilot", "executor_id": "missing-user"}
	h.json(422, "POST", "/initiatives", "ann", "", input)
	input["executor_id"] = "other"
	id := h.json(201, "POST", "/initiatives", "ann", "", input)["id"].(string)
	card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	if card["executor_id"] != "other" {
		t.Fatal(card)
	}
	list := h.json(200, "GET", "/initiatives", "ann", "", nil)
	if list["items"].([]any)[0].(object)["executor_id"] != "other" {
		t.Fatal(list)
	}
	h.json(403, "PATCH", "/initiatives/"+id, "other", "", object{"expected_revision": card["revision"], "title": "Чужая правка"})
	h.json(422, "PATCH", "/initiatives/"+id, "ann", "", object{"expected_revision": card["revision"], "executor_id": "missing-user"})
	h.json(409, "PATCH", "/initiatives/"+id, "ann", "", object{"expected_revision": card["revision"], "executor_id": "rev"})
	h.json(200, "POST", "/initiatives/"+id+"/role-transfers", "ann", "", object{"expected_revision": card["revision"], "role": "executor", "target_id": "rev", "reason": "Передача работы"})
	card = h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	if card["executor_id"] != "rev" {
		t.Fatal(card)
	}
	rows, err := h.DB.Query(context.Background(), `SELECT details->>'previous_executor_id',details->>'executor_id' FROM audit_events WHERE initiative_id=$1 AND event='executor_assigned' ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got [][2]string
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			t.Fatal(err)
		}
		got = append(got, [2]string{a, b})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != [2]string{"", "other"} {
		t.Fatal(got)
	}
	transfers := h.json(200, "GET", "/initiatives/"+id+"/role-transfers", "ann", "", nil)["items"].([]any)
	if len(transfers) != 1 || transfers[0].(object)["from_id"] != "other" || transfers[0].(object)["to_id"] != "rev" || transfers[0].(object)["reason"] != "Передача работы" {
		t.Fatal(transfers)
	}
}

func TestRoleTransferRightsRevisionAndClarification(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyPrecheck{}
	h.pipeline.ManualReviewWithoutAI = true
	id := h.create("Передача проверки")
	card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	url := "/initiatives/" + id + "/role-transfers"
	base := object{"role": "validator", "target_id": "rev2", "reason": "Замена проверяющего", "expected_revision": card["revision"]}
	h.json(403, "POST", url, "rev", "", base)
	h.json(422, "POST", url, "ann", "", object{"role": "validator", "target_id": "other", "reason": "Причина", "expected_revision": card["revision"]})
	h.json(422, "POST", url, "ann", "", object{"role": "validator", "target_id": "rev2", "reason": "  ", "expected_revision": card["revision"]})
	h.json(409, "PATCH", "/initiatives/"+id, "ann", "", object{"reviewer_id": "rev2", "expected_revision": card["revision"]})
	h.json(409, "POST", url, "ann", "", object{"role": "executor", "target_id": "other", "reason": "Причина", "expected_revision": card["revision"]})
	h.json(200, "POST", url, "ann", "transfer-key", base)
	h.json(200, "POST", url, "ann", "transfer-key", base)
	h.json(409, "POST", url, "ann", "", base)
	card = h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	if card["reviewer_id"] != "rev2" {
		t.Fatal(card)
	}
	items := h.json(200, "GET", url, "ann", "", nil)["items"].([]any)
	if len(items) != 1 || items[0].(object)["from_id"] != "rev" || items[0].(object)["to_id"] != "rev2" {
		t.Fatal(items)
	}
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if worked, err := h.worker.Next(context.Background()); !worked || err != nil {
			t.Fatalf("worker: %v %v", worked, err)
		}
	}
	card = h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	h.json(201, "POST", "/initiatives/"+id+"/reviews", "rev2", "", object{"version_id": up["version_id"], "task_id": up["task_id"], "expected_revision": card["revision"], "decision": "changes_requested", "comment": "Уточните данные", "review_mode": "manual_without_ai"})
	card = h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	h.json(409, "POST", url, "ann", "", object{"role": "validator", "target_id": "rev", "reason": "Замена", "expected_revision": card["revision"]})
	if got := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil); got["reviewer_id"] != "rev2" {
		t.Fatal(got)
	}
}

type readyPrecheck struct{}

type failedArchive struct{ storage.Archive }

func (failedArchive) Publish(string, string, []byte) error {
	return checks.Invalid("archive_unavailable", "Тестовый сбой архива.")
}

func (readyPrecheck) Run(_ context.Context, in checks.PrecheckInput) (checks.PrecheckResult, error) {
	public, _ := json.Marshal(map[string]any{"status": "ready_for_ai", "task_id": in.TaskID, "initiative_id": in.InitiativeID, "version_id": in.VersionID, "context_version": in.ContextVersion, "source_sha256": in.SourceSHA256, "questions": []any{}, "draft_selection": map[string]any{}, "rules_version": "test"})
	return checks.PrecheckResult{Status: "ready_for_ai", Public: public, AIInput: json.RawMessage(`{"test":"synthetic"}`)}, nil
}

func TestAssignedManualReviewWithoutModel(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyPrecheck{}
	h.pipeline.ManualReviewWithoutAI = true
	validators := h.json(200, "GET", "/validators", "ann", "", nil)
	if len(validators["items"].([]any)) != 2 {
		t.Fatal(validators)
	}
	cardInput := object{"title": "Инициатива", "description": "Обработка документов", "department": "Операции", "stage": "pilot", "reviewer_id": "rev"}
	h.json(422, "POST", "/initiatives", "rev", "", cardInput) // self-assignment
	cardInput["reviewer_id"] = "other"
	h.json(422, "POST", "/initiatives", "ann", "", cardInput) // no review capability
	id := h.create("Ручное решение")
	if list := h.json(200, "GET", "/initiatives?participation=author", "ann", "", nil); list["total"] != float64(1) {
		t.Fatal(list)
	}
	if list := h.json(200, "GET", "/initiatives?participation=reviewer", "rev", "", nil); list["total"] != float64(1) {
		t.Fatal(list)
	}
	if list := h.json(200, "GET", "/initiatives?participation=reviewer", "rev2", "", nil); list["total"] != float64(0) {
		t.Fatal(list)
	}
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if worked, err := h.worker.Next(context.Background()); !worked || err != nil {
			t.Fatalf("worker: %v %v", worked, err)
		}
	}
	run := up["task_id"].(string)
	task := h.json(200, "GET", "/tasks/"+run, "rev", "", nil)
	if task["processing_status"] != "waiting_manual_review" || task["step"] != "manual_review" || task["finance"] != nil || task["novelty"] != nil || h.calls.Load() != 0 {
		t.Fatal(task)
	}
	card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	in := object{"version_id": card["current_version_id"], "task_id": run, "expected_revision": card["revision"], "decision": "approved", "review_mode": "manual_without_ai"}
	h.json(403, "POST", "/initiatives/"+id+"/reviews", "rev2", "", in)
	wrong := object{"version_id": card["current_version_id"], "task_id": run, "expected_revision": card["revision"], "decision": "approved"}
	h.json(409, "POST", "/initiatives/"+id+"/reviews", "rev", "", wrong)
	h.json(201, "POST", "/initiatives/"+id+"/reviews", "rev", "", in)
	task = h.json(200, "GET", "/tasks/"+run, "rev", "", nil)
	if task["processing_status"] != "manual_reviewed" || task["finance"] != nil || task["novelty"] != nil || task["finished_at"] == nil {
		t.Fatal(task)
	}
	history := h.json(200, "GET", "/initiatives/"+id+"/history", "ann", "", nil)
	reviews := history["versions"].([]any)[0].(object)["reviews"].([]any)
	if len(reviews) != 1 || reviews[0].(object)["review_mode"] != "manual_without_ai" {
		t.Fatal(history)
	}
	cardInput["reviewer_id"] = "rev2"
	owned := h.json(201, "POST", "/initiatives", "rev", "", cardInput)
	self := object{"version_id": up["version_id"], "task_id": run, "expected_revision": 0, "decision": "approved", "review_mode": "manual_without_ai"}
	h.json(403, "POST", "/initiatives/"+owned["id"].(string)+"/reviews", "rev", "", self)
}

func TestRerunRetryRequiresOwnerOrAssignedReviewer(t *testing.T) {
	h := newIntegration(t)
	id := h.create("Контроль повтора")
	up := h.upload(202, id, "verified.xlsx", "")
	if worked, err := h.worker.Next(context.Background()); !worked || err != nil {
		t.Fatalf("publish: %v %v", worked, err)
	}
	card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	run, version := up["task_id"].(string), up["version_id"].(string)
	if _, err := h.DB.Exec(context.Background(), "UPDATE runs SET status='failed',error_code='llm_not_configured' WHERE id=$1", run); err != nil {
		t.Fatal(err)
	}
	runURL := "/file-versions/" + version + "/tasks"
	h.json(403, "POST", runURL, "rev2", "", object{"expected_revision": card["revision"]})
	h.json(403, "POST", "/tasks/"+run+"/retry", "rev2", "", nil)
	unchanged := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	if unchanged["current_task_id"] != run {
		t.Fatal("unauthorized run replaced current task", unchanged)
	}
	if got := h.json(200, "GET", "/tasks/"+run, "ann", "", nil); got["processing_status"] != "failed" {
		t.Fatal("unauthorized retry changed status", got)
	}
	h.json(202, "POST", "/tasks/"+run+"/retry", "ann", "", nil)
	if _, err := h.DB.Exec(context.Background(), "UPDATE runs SET status='failed',error_code='llm_not_configured' WHERE id=$1", run); err != nil {
		t.Fatal(err)
	}
	h.json(202, "POST", "/tasks/"+run+"/retry", "rev", "", nil)
	next := h.json(202, "POST", runURL, "rev", "", object{"expected_revision": card["revision"]})
	if next["task_id"] == run {
		t.Fatal("rerun did not create a new task", next)
	}
	h.json(409, "POST", "/tasks/"+run+"/retry", "ann", "", nil)
}

func TestPublishRetrySafeAndReplacementRace(t *testing.T) {
	h := newIntegration(t)
	ctx := context.Background()
	archive := h.pipeline.Archive
	failPublish := func(id string) object {
		up := h.upload(202, id, "verified.xlsx", "")
		h.pipeline.Archive = failedArchive{archive}
		if worked, err := h.worker.Next(ctx); !worked || err != nil {
			t.Fatalf("publish failure: %v %v", worked, err)
		}
		got := h.json(200, "GET", "/tasks/"+up["task_id"].(string), "ann", "", nil)
		if got["processing_status"] != "failed" || got["step"] != "publish" {
			t.Fatal(got)
		}
		h.pipeline.Archive = archive
		return up
	}
	id := h.create("Восстановление публикации")
	up := failPublish(id)
	run := up["task_id"].(string)
	h.json(403, "POST", "/tasks/"+run+"/retry", "rev", "", nil)
	h.json(202, "POST", "/tasks/"+run+"/retry", "ann", "", nil)
	if worked, err := h.worker.Next(ctx); !worked || err != nil {
		t.Fatalf("retried publish: %v %v", worked, err)
	}
	if card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil); card["current_version_id"] != up["version_id"] {
		t.Fatal(card)
	}
	// Consume the queued novelty and finance steps so the next claim is the intended upload.
	h.finish(run)
	tracedID := h.create("Гонка публикации")
	old := failPublish(tracedID)
	oldRun := old["task_id"].(string)
	h.json(202, "POST", "/tasks/"+oldRun+"/retry", "ann", "", nil)
	newer := h.upload(202, tracedID, "missing.xlsx", "")
	if worked, err := h.worker.Next(ctx); !worked || err != nil {
		t.Fatalf("stale retried publish: %v %v", worked, err)
	}
	if got := h.json(200, "GET", "/tasks/"+oldRun, "ann", "", nil); got["processing_status"] != "failed" || got["error_code"] != "retry_stale" {
		t.Fatal(got)
	}
	h.json(409, "POST", "/tasks/"+oldRun+"/retry", "ann", "", nil)
	if worked, err := h.worker.Next(ctx); !worked || err != nil {
		t.Fatalf("new publish: %v %v", worked, err)
	}
	if card := h.json(200, "GET", "/initiatives/"+tracedID, "ann", "", nil); card["current_version_id"] != newer["version_id"] {
		t.Fatal(card)
	}
}

func (h *integration) request(want int, method, path, user, key, contentType string, body []byte) object {
	h.t.Helper()
	r := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
	r.SetBasicAuth(user, "pw")
	r.Header.Set("Content-Type", contentType)
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	h.http.ServeHTTP(w, r)
	if w.Code != want {
		h.t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
	}
	var out object
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		h.t.Fatal(err)
	}
	return out
}
func (h *integration) json(want int, method, path, user, key string, in any) object {
	h.t.Helper()
	var data []byte
	if in != nil {
		data, _ = json.Marshal(in)
	}
	return h.request(want, method, path, user, key, "application/json", data)
}
func (h *integration) create(title string) string {
	h.t.Helper()
	out := h.json(201, "POST", "/initiatives", "ann", "", object{"title": title, "description": "Сокращение затрат на проверку документов подрядчиком.", "department": "Операции", "stage": "pilot", "reviewer_id": "rev"})
	return out["id"].(string)
}
func (h *integration) upload(want int, id, name, key string) object {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join("../../testdata/calculations", name))
	if err != nil {
		h.t.Fatal(err)
	}
	var buf bytes.Buffer
	m := multipart.NewWriter(&buf)
	part, _ := m.CreateFormFile("file", name)
	part.Write(b)
	m.Close()
	return h.request(want, "POST", "/initiatives/"+id+"/uploads", "ann", key, m.FormDataContentType(), buf.Bytes())
}
func (h *integration) finish(run string) object {
	h.t.Helper()
	for i := 0; i < 8; i++ {
		res := h.json(200, "GET", "/tasks/"+run, "ann", "", nil)
		if res["processing_status"] == "completed" || res["processing_status"] == "failed" {
			return res
		}
		worked, err := h.worker.Next(context.Background())
		if !worked || err != nil {
			h.t.Fatalf("worker %t %v; task %+v", worked, err, res)
		}
	}
	h.t.Fatal("task did not settle")
	return nil
}
func TestLiveRegistryPipeline(t *testing.T) {
	h := newIntegration(t)
	id := h.create("Цифровая сверка")
	ctx := context.Background()
	h.upload(422, id, "empty.xlsx", "invalid")
	var count int
	if err := h.DB.QueryRow(ctx, "SELECT count(*) FROM runs").Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid Excel scheduled", count, err)
	}
	var initialVersion, initialRun string
	for i, test := range []struct{ name, want string }{{"verified.xlsx", "verified"}, {"missing.xlsx", "insufficient_data"}, {"error.xlsx", "verification_error"}, {"mixed.xlsx", "verification_error"}, {"wrong-total.xlsx", "verification_error"}} {
		key := fmt.Sprint(i)
		up := h.upload(202, id, test.name, key)
		run, version := up["task_id"].(string), up["version_id"].(string)
		if i == 0 {
			initialVersion, initialRun = version, run
			if again := h.upload(202, id, test.name, key); again["task_id"] != run {
				t.Fatal("duplicate upload")
			}
			h.upload(409, id, "error.xlsx", key)
		}
		res := h.finish(run)
		if res["processing_status"] != "completed" {
			t.Fatal(res)
		}
		f := res["finance"].(object)
		if f["status"] != test.want {
			t.Fatal(f)
		}
		if i == 0 {
			if f["amount"].(object)["kopecks"] != float64(180000000) {
				t.Fatal(f)
			}
			a := h.json(200, "GET", "/analytics?department=Операции", "ann", "", nil)
			if len(a["effects"].([]any)) != 1 || a["effects"].([]any)[0].(object)["total_kopecks"] != float64(180000000) {
				t.Fatal(a)
			}
		}
		if i == 3 {
			var miss, wrong bool
			for _, raw := range f["checks"].([]any) {
				v := raw.(object)
				miss = miss || v["outcome"] == "missing"
				wrong = wrong || v["outcome"] == "error"
			}
			if !miss || !wrong {
				t.Fatal("mixed findings lost", f)
			}
		}
		if i == 4 {
			balance := f["reconciliation"].(object)
			if balance["expected_kopecks"] != float64(180000000) || balance["reported_kopecks"] != float64(190000000) {
				t.Fatal(balance)
			}
		}
	}
	card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	if card["history_url"] != "/api/v1/initiatives/"+id+"/history" || card["validation_source"] != "llm" || card["novelty_source"] != "registry" {
		t.Fatal("missing registry projection", card)
	}
	version := h.json(200, "GET", "/file-versions/"+initialVersion, "ann", "", nil)
	if version["version_no"] != float64(1) || version["sha256"] == nil || version["filename"] != "verified.xlsx" {
		t.Fatal("version metadata", version)
	}
	if card["validation_status"] != "verification_error" {
		t.Fatal(card)
	}
	history := h.json(200, "GET", "/initiatives/"+id+"/history", "ann", "", nil)
	if len(history["versions"].([]any)) != 5 {
		t.Fatal(history)
	}
	ls := h.json(200, "GET", "/initiatives?q=сверк&stage=pilot&validation_status=verification_error", "ann", "", nil)
	if ls["total"] != float64(1) {
		t.Fatal(ls)
	}
	h.json(403, "GET", "/file-versions/"+initialVersion+"/download", "other", "", nil)
	h.json(409, "POST", "/initiatives/"+id+"/reviews", "rev", "", object{"version_id": initialVersion, "task_id": initialRun, "decision": "approved", "expected_revision": card["revision"]})
	in := object{"task_id": card["current_task_id"], "version_id": card["current_version_id"], "decision": "changes_requested", "comment": "Уточните расходы.", "expected_revision": card["revision"]}
	h.json(201, "POST", "/initiatives/"+id+"/reviews", "rev", "review-once", in)
	h.json(201, "POST", "/initiatives/"+id+"/reviews", "rev", "review-once", in)
	h.json(409, "POST", "/initiatives/"+id+"/reviews", "rev", "another", in)
	h.duplicate.Store(true)
	id2 := h.create("Помощник бухгалтерии")
	before := h.calls.Load()
	up := h.upload(202, id2, "verified.xlsx", "")
	blocked := h.finish(up["task_id"].(string))
	if blocked["finance"] != nil || blocked["block_reason"] != "similar_initiatives" || h.calls.Load() != before {
		t.Fatal(blocked)
	}
	matches := blocked["novelty"].(object)["matches"].([]any)
	if len(matches) != 0 || blocked["novelty"].(object)["matches_redacted"] != true {
		t.Fatal(blocked)
	}
	manager := h.json(200, "GET", "/tasks/"+up["task_id"].(string), "mgr", "", nil)
	visibleMatches := manager["novelty"].(object)["matches"].([]any)
	if len(visibleMatches) != 1 || visibleMatches[0].(object)["initiative_id"] != id {
		t.Fatal(manager)
	}
}
func TestRecoveryAndTechnicalFailure(t *testing.T) {
	h := newIntegration(t)
	ctx := context.Background()
	id := h.create("Восстановление")
	up := h.upload(202, id, "verified.xlsx", "")
	run, version := up["task_id"].(string), up["version_id"].(string)
	first, err := h.repo.Claim(ctx, h.worker.Lease)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.pipeline.Execute(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err = h.DB.Exec(ctx, "UPDATE runs SET lease_until=now()-interval '1 second' WHERE id=$1", run); err != nil {
		t.Fatal(err)
	}
	provider := h.pipeline.Analyzer
	h.pipeline.Analyzer = checks.Model{}
	failed := h.finish(run)
	if failed["error_code"] != "llm_not_configured" || failed["step"] != "finance" || failed["finance"] != nil || failed["novelty"].(object)["status"] != "new" {
		t.Fatal(failed)
	}
	var steps int
	if err = h.DB.QueryRow(ctx, "SELECT count(*) FROM checkpoints WHERE run_id=$1", run).Scan(&steps); err != nil || steps != 3 {
		t.Fatal(steps, err)
	}
	h.pipeline.Analyzer = provider
	h.json(202, "POST", "/tasks/"+run+"/retry", "ann", "resume", nil)
	if res := h.finish(run); res["finance"].(object)["status"] != "verified" {
		t.Fatal(res)
	}
	logs := h.json(200, "GET", "/tasks/"+run+"/logs", "ann", "", nil)
	var noveltyCount int
	for _, item := range logs["events"].([]any) {
		ev := item.(object)
		if ev["event"] == "step_started" && ev["message"] == "Начат шаг novelty" {
			noveltyCount++
		}
	}
	if noveltyCount != 1 {
		t.Fatal("finished novelty step replayed", noveltyCount)
	}
	var key string
	if err = h.DB.QueryRow(ctx, "SELECT storage_key FROM file_versions WHERE id=$1", version).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(h.Files, key)); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/v1/file-versions/"+version+"/download", nil)
	r.SetBasicAuth("ann", "pw")
	w := httptest.NewRecorder()
	h.http.ServeHTTP(w, r)
	expected, _ := os.ReadFile("../../testdata/calculations/verified.xlsx")
	if w.Code != 200 || !bytes.Equal(expected, w.Body.Bytes()) {
		t.Fatal("database fallback")
	}
	// Two concurrent drafts preserve their payloads. Exactly one can become current.
	a := h.upload(202, id, "verified.xlsx", "a")
	b := h.upload(202, id, "missing.xlsx", "b")
	for i := 0; i < 9; i++ {
		ok, e := h.worker.Next(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if !ok {
			break
		}
	}
	statuses := map[any]int{}
	for _, x := range []object{a, b} {
		res := h.json(200, "GET", "/tasks/"+x["task_id"].(string), "ann", "", nil)
		statuses[res["processing_status"]]++
		if res["processing_status"] == "failed" && res["error_code"] != "base_version_conflict" {
			t.Fatal(res)
		}
	}
	if statuses["failed"] != 1 || statuses["completed"] != 1 {
		t.Fatal(statuses)
	}
}
