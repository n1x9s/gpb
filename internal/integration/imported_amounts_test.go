package integration_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/n1x9s/gpb/internal/checks"
)

type readyWithImported struct{}

func (readyWithImported) Run(_ context.Context, in checks.PrecheckInput) (checks.PrecheckResult, error) {
	public, _ := json.Marshal(map[string]any{"status": "ready_for_ai", "task_id": in.TaskID, "initiative_id": in.InitiativeID, "version_id": in.VersionID, "context_version": in.ContextVersion, "source_sha256": in.SourceSHA256, "questions": []any{}, "draft_selection": map[string]any{}, "rules_version": "test", "imported": []object{
		{"period": "T+1", "income": int64(12345), "expense": int64(1200), "income_source": "Лист!B2", "expense_source": "Лист!B3"},
		{"period": "T+2", "income": int64(22400), "expense": int64(2300), "income_source": "Лист!C2", "expense_source": "Лист!C3"},
	}})
	return checks.PrecheckResult{Status: "ready_for_ai", Public: public, AIInput: json.RawMessage(`{"synthetic":true}`)}, nil
}

func TestImportedAmountsCurrentApprovedScopedAndNoDoubleCounting(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyWithImported{}
	h.pipeline.ManualReviewWithoutAI = true
	id := h.create("Импортированные суммы")
	path := "/initiatives/" + id
	card := h.json(200, "GET", path, "ann", "", nil)
	h.json(200, "PUT", path+"/observers", "ann", "", object{"items": []string{"other"}, "expected_revision": card["revision"]})
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if ok, err := h.worker.Next(context.Background()); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	run := up["task_id"].(string)
	pre := h.json(200, "GET", "/tasks/"+run+"/precheck", "ann", "", nil)
	if len(pre["imported"].([]any)) != 2 {
		t.Fatal(pre)
	}
	plan := h.json(200, "GET", path+"/financial-plan", "rev", "", nil)
	if plan["can_edit"] != false || len(plan["imported"].([]any)) != 2 {
		t.Fatal(plan)
	}
	if rows := h.json(200, "GET", "/analytics", "ann", "", nil)["imported"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
	card = h.json(200, "GET", path, "ann", "", nil)
	approved := h.json(201, "POST", path+"/reviews", "rev", "", object{"decision": "approved", "task_id": run, "version_id": up["version_id"], "expected_revision": card["revision"], "review_mode": "manual_without_ai"})
	q := object{"quarter": 1, "income": 100, "payroll": 0, "infrastructure": 0, "equipment": 0, "hiring": 0}
	h.json(409, "PUT", path+"/financial-plan", "rev", "", object{"task_id": run, "team": "A", "effect_year": 2026, "launch_year": 2025, "source": "Ручной", "quarters": []object{q}, "expected_revision": approved["revision"]})
	// An older saved plan cannot be counted alongside new imported values.
	if _, err := h.DB.Exec(context.Background(), `INSERT INTO financial_plans(run_id,revision,actor,payload) VALUES ($1,1,'rev','{"team":"A","effect_year":2026,"launch_year":2025,"quarters":[{"quarter":1,"income":100,"payroll":0,"infrastructure":0,"equipment":0,"hiring":0}]}'::jsonb)`, run); err != nil {
		t.Fatal(err)
	}
	a := h.json(200, "GET", "/analytics", "ann", "", nil)
	items := a["imported"].([]any)
	if len(items) != 2 || len(a["financial"].([]any)) != 0 {
		t.Fatal(a)
	}
	first := items[0].(object)
	if first["id"] != id || first["period"] != "T+1" || first["income"] != float64(12345) || first["expense"] != float64(1200) || first["income_source"] != "Лист!B2" {
		t.Fatal(first)
	}
	if len(h.json(200, "GET", path+"/financial-plan", "rev", "", nil)["imported"].([]any)) != 2 {
		t.Fatal("missing current imported")
	}
	for _, filter := range []string{"effect_year=2026", "launch_year=2025", "quarter=1", "team=A", "department=Другие"} {
		if v := h.json(200, "GET", "/analytics?"+filter, "ann", "", nil); len(v["imported"].([]any)) != 0 {
			t.Fatal(filter, v)
		}
	}
	if v := h.json(200, "GET", "/analytics", "other", "", nil); len(v["imported"].([]any)) != 0 {
		t.Fatal("observer leak", v)
	}
	h.json(404, "GET", path+"/financial-plan", "other", "", nil)
	card = h.json(200, "GET", path, "ann", "", nil)
	h.json(200, "PATCH", path, "ann", "", object{"title": "Новая ревизия", "expected_revision": card["revision"]})
	if v := h.json(200, "GET", "/analytics", "ann", "", nil); len(v["imported"].([]any)) != 0 {
		t.Fatal("stale run", v)
	}
}
