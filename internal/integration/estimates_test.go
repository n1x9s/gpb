package integration_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/n1x9s/gpb/internal/checks"
)

type readyWithEstimates struct{}

func (readyWithEstimates) Run(_ context.Context, in checks.PrecheckInput) (checks.PrecheckResult, error) {
	rows := []object{}
	for _, source := range []string{"Риск!A8", "Риск!A9"} {
		rows = append(rows, object{"kind": "risk_limit", "source": source, "amount": "9999999999999999.123456789012", "unit": "у.е.", "period": "T", "warning": "Не суммировать", "label": "Оценка"})
	}
	public, _ := json.Marshal(object{"status": "ready_for_ai", "questions": []any{}, "estimates": rows, "rules_version": "test", "task_id": in.TaskID, "version_id": in.VersionID, "initiative_id": in.InitiativeID, "context_version": in.ContextVersion, "source_sha256": in.SourceSHA256, "draft_selection": object{}})
	return checks.PrecheckResult{Status: "ready_for_ai", Public: public, AIInput: json.RawMessage(`{"synthetic":true}`)}, nil
}

func TestEstimatesApprovedCurrentAndNeverSummed(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyWithEstimates{}
	h.pipeline.ManualReviewWithoutAI = true
	id := h.create("Предел потерь")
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
	plan := h.json(200, "GET", path+"/financial-plan", "rev", "", nil)
	if plan["can_edit"] != false || len(plan["estimates"].([]any)) != 2 {
		t.Fatal(plan)
	}
	checkEmpty := func(user, query string) {
		t.Helper()
		if got := h.json(200, "GET", "/analytics"+query, user, "", nil); len(got["estimates"].([]any)) != 0 {
			t.Fatal(user, query, got)
		}
	}
	checkEmpty("ann", "")
	card = h.json(200, "GET", path, "ann", "", nil)
	approved := h.json(201, "POST", path+"/reviews", "rev", "", object{"decision": "approved", "task_id": run, "version_id": up["version_id"], "expected_revision": card["revision"], "review_mode": "manual_without_ai"})
	q := object{"quarter": 1, "income": 100, "payroll": 0, "infrastructure": 0, "equipment": 0, "hiring": 0}
	h.json(409, "PUT", path+"/financial-plan", "rev", "", object{"task_id": run, "team": "A", "effect_year": 2026, "launch_year": 2025, "source": "Ручной", "quarters": []object{q}, "expected_revision": approved["revision"]})
	a := h.json(200, "GET", "/analytics", "ann", "", nil)
	rows := a["estimates"].([]any)
	if len(rows) != 2 || len(a["financial"].([]any)) != 0 || len(a["imported"].([]any)) != 0 || len(a["effects"].([]any)) != 0 {
		t.Fatal(a)
	}
	for i, source := range []string{"Риск!A8", "Риск!A9"} {
		row := rows[i].(object)
		if row["source"] != source || row["amount"] != "9999999999999999.123456789012" || row["id"] != id || row["title"] != "Предел потерь" || row["kind"] != "risk_limit" {
			t.Fatal(row)
		}
	}
	checkEmpty("other", "")
	checkEmpty("ann", "?quarter=1")
	checkEmpty("ann", "?department=Другие")
	card = h.json(200, "GET", path, "ann", "", nil)
	h.json(200, "PATCH", path, "ann", "", object{"title": "Новая ревизия", "expected_revision": card["revision"]})
	checkEmpty("ann", "")
}
