package integration_test

import (
	"context"
	"encoding/json"
	"github.com/n1x9s/gpb/internal/checks"
	"strings"
	"testing"
)

type clarificationWithDiscovery struct{}

func (clarificationWithDiscovery) Run(_ context.Context, in checks.PrecheckInput) (checks.PrecheckResult, error) {
	top := map[string]any{"schema_version": "precheck-1.0", "adapter_schema_version": "adapter-1.0", "status": "needs_clarification", "task_id": in.TaskID, "version_id": in.VersionID, "initiative_id": in.InitiativeID, "context_version": in.ContextVersion, "source_sha256": in.SourceSHA256, "rules_version": "v2", "questions": []any{map[string]any{"code": "money_missing", "name": "Данные", "status": "missing", "action": "Выберите"}}, "draft_selection": map[string]any{}, "error": nil, "ai_input": nil,
		"discovery": map[string]any{"sheets": []any{map[string]any{"name": "Расчёт", "role": "основной"}}, "options": []any{map[string]any{"title": "Вариант", "sheet": "Расчёт", "range": "A1:F6", "related": []string{"A7:F9"}, "notes": []string{"рубли ₽"}, "values": []any{map[string]any{"label": "Доход", "cell": "E4", "value": "12,34 ₽", "period": "2026", "unit": "₽"}}}}}}
	raw, _ := json.Marshal(top)
	return checks.ValidatePrecheckOutput(raw, in)
}
func TestDiscoveryIsVisibleOnlyToInitiativeAuthor(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = clarificationWithDiscovery{}
	h.pipeline.ManualReviewWithoutAI = true
	id := h.create("Выбор области")
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if ok, err := h.worker.Next(context.Background()); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	run := up["task_id"].(string)
	owner := h.json(200, "GET", "/tasks/"+run+"/precheck", "ann", "", nil)
	encoded, _ := json.Marshal(owner["discovery"])
	if !strings.Contains(string(encoded), "Расчёт") || !strings.Contains(string(encoded), "₽") || !strings.Contains(string(encoded), "A7:F9") {
		t.Fatal(owner)
	}
	view := h.json(200, "GET", "/tasks/"+run+"/precheck", "rev", "", nil)
	if _, ok := view["discovery"]; ok {
		t.Fatalf("discovery leaked to reviewer: %+v", view)
	}
	h.json(403, "GET", "/tasks/"+run+"/precheck", "mgr", "", nil)
	for _, user := range []string{"rev", "mgr"} {
		for _, path := range []string{"/tasks/" + run, "/initiatives/" + id, "/initiatives/" + id + "/history"} {
			value := h.json(200, "GET", path, user, "", nil)
			raw, _ := json.Marshal(value)
			if strings.Contains(string(raw), "A7:F9") || strings.Contains(string(raw), "12,34 ₽") {
				t.Fatalf("leak to %s %s: %s", user, path, raw)
			}
		}
	}
	h.json(403, "GET", "/tasks/"+run+"/precheck", "rev2", "", nil)
}
