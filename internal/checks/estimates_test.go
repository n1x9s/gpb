package checks

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEstimatePublicContract(t *testing.T) {
	in := PrecheckInput{TaskID: "task", VersionID: "v", ContextVersion: "ctx", InitiativeID: "i", SourceSHA256: strings.Repeat("a", 64)}
	area := map[string]any{"sheet": "Лист", "range": "B3:D12", "confirmed": true, "provenance": "тест"}
	ctx := map[string]any{"initiative": map[string]string{"initiative_id": "i"}, "areas": []any{area}}
	in.Context, _ = json.Marshal(ctx)
	row := map[string]string{"kind": "risk_limit", "source": "Лист!B3", "amount": "0.001", "label": "Предел", "unit": "у.е.", "period": "T", "warning": "Оценка"}
	packet := map[string]any{
		"schema_version": "ai-input-2.0", "task_id": "task", "version_id": "v", "source_sha256": in.SourceSHA256, "context_version": "ctx",
		"rules_version": "v2", "methodology_rules_version": "test", "gate_policy": "v2", "profile": nil, "methodology": nil,
		"initiative": ctx["initiative"], "areas": ctx["areas"], "resolved_areas": ctx["areas"],
		"context_sources": map[string]any{}, "selection": map[string]any{}, "irrelevant_features": map[string]any{},
		"composite_tables": []any{}, "evidence": []any{}, "note": "test", "estimates": []any{row},
		"extraction": map[string]any{"source_sha256": in.SourceSHA256, "sheets": []any{map[string]string{"name": "Лист"}}, "candidates": []any{}, "private": "secret"},
	}
	top := map[string]any{"schema_version": "precheck-1.0", "adapter_schema_version": "adapter-1.0", "status": "ready_for_ai", "task_id": "task", "version_id": "v", "initiative_id": "i", "context_version": "ctx", "source_sha256": in.SourceSHA256, "rules_version": "v2", "questions": []any{}, "draft_selection": map[string]any{}, "error": nil, "ai_input": packet}
	check := func(valid bool) {
		t.Helper()
		raw, _ := json.Marshal(top)
		result, err := ValidatePrecheckOutput(raw, in)
		if !valid {
			if err == nil {
				t.Fatalf("invalid estimate accepted %v", row)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(result.Public), "secret") || !strings.Contains(string(result.Public), `"estimates":[`) || !strings.Contains(string(result.Public), row["source"]) {
			t.Fatal(string(result.Public))
		}
	}
	check(true)
	for key, values := range map[string][]string{
		"kind": {"income", "expense"}, "amount": {"-1", "1e4", "0,01", "12345678901234567", "0.1234567890123"}, "source": {"Лист!A3", "Лист!D13", "Лист!B3:D4", "Другой!B3", "Лист!B3 secret"}, "warning": {" ", strings.Repeat("я", 601)}, "extra": {"private"},
	} {
		original, exists := row[key]
		for _, v := range values {
			row[key] = v
			check(false)
		}
		if exists {
			row[key] = original
		} else {
			delete(row, key)
		}
	}
	area["confirmed"] = false
	in.Context, _ = json.Marshal(ctx)
	check(false)
	area["confirmed"] = true
	in.Context, _ = json.Marshal(ctx)
	packet["estimates"] = []any{row, row}
	check(false)
	packet["estimates"] = []any{}
	check(false)
	packet["estimates"] = []any{row}
	row["kind"] = "potential_income"
	row["amount"] = "9999999999999999.123456789012"
	check(true)
	row["kind"] = "resource"
	row["amount"] = "0"
	check(true)
}
