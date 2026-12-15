package checks

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDiscoveryIsWhitelistedAndOnlyClarification(t *testing.T) {
	in := PrecheckInput{TaskID: "task", VersionID: "version", InitiativeID: "initiative", ContextVersion: "context", SourceSHA256: strings.Repeat("a", 64)}
	top := map[string]any{"schema_version": "precheck-1.0", "adapter_schema_version": "adapter-1.0", "status": "needs_clarification", "task_id": in.TaskID, "version_id": in.VersionID, "initiative_id": in.InitiativeID, "context_version": in.ContextVersion, "source_sha256": in.SourceSHA256, "rules_version": "v2", "questions": []any{map[string]any{"code": "money_missing"}}, "draft_selection": map[string]any{}, "error": nil, "ai_input": nil,
		"discovery": map[string]any{"unrelated_secret": "SECRET", "sheets": []any{map[string]any{"name": "Расчёт", "role": "основной", "secret": "SECRET"}}, "options": []any{map[string]any{"title": "Сценарий 1", "sheet": "Расчёт", "range": "A1:F6", "related": []string{"A7:F9"}, "notes": []string{"Проверить масштаб ₽"}, "summary": "Эффект в рублях", "values": []any{map[string]any{"label": "Доход", "cell": "E4", "value": "12,34 ₽", "period": "2026", "unit": "₽", "secret": "SECRET"}}}}}}
	raw, _ := json.Marshal(top)
	got, err := ValidatePrecheckOutput(raw, in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got.Public), "SECRET") || !strings.Contains(string(got.Public), "12,34 ₽") || !strings.Contains(string(got.Public), "A7:F9") {
		t.Fatal(string(got.Public))
	}
	top["discovery"] = map[string]any{"sheets": []any{}, "options": []any{map[string]any{"title": "t", "sheet": "s", "range": "A1", "values": []any{}, "notes": "bad"}}}
	raw, _ = json.Marshal(top)
	if _, err = ValidatePrecheckOutput(raw, in); err == nil {
		t.Fatal("malformed discovery accepted")
	}
	top["status"] = "processing_failed"
	top["error"] = map[string]any{"code": "failure", "message": "error"}
	raw, _ = json.Marshal(top)
	got, err = ValidatePrecheckOutput(raw, in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got.Public), "discovery") {
		t.Fatal(string(got.Public))
	}
}
