package checks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/n1x9s/gpb/internal/domain"
)

func TestQwenScopedFinance(t *testing.T) {
	ref := Ref{"Выбранный лист", "B7"}
	book := Book{Cells: []Cell{{Ref: ref, Value: "110", Number: "110", Formula: "=120+30-40"}}, PrecheckContext: json.RawMessage(`{"conditional_units":true}`)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string }
			Effort   string `json:"reasoning_effort"`
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Effort != "none" || len(req.Messages) != 2 {
			t.Error("wrong request")
			return
		}
		for _, word := range []string{"PnL", "маржа", "остаточный риск", "ПШЕ", "conditional_units"} {
			if !strings.Contains(req.Messages[0].Content, word) {
				t.Errorf("missing %s", word)
			}
		}
		if !strings.Contains(req.Messages[1].Content, `"Выбранный лист":{"B7":["110","110","=120+30-40"]}`) {
			t.Error("missing scoped formula")
		}
		var findings []Finding
		for _, rule := range Rules {
			findings = append(findings, Finding{Rule: rule.ID, Outcome: "ok", Explanation: "fixture", Evidence: []Ref{ref}})
		}
		body, _ := json.Marshal(map[string]any{"checks": findings, "amount": AmountSource{Ref: ref, Unit: "rub", Period: "annual", Kind: "forecast"}})
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(body)}}}})
	}))
	defer srv.Close()
	report, err := (Model{Model: "qwen3.8:27b", BaseURL: srv.URL + "/v1"}).Finance(context.Background(), domain.Card{}, book)
	if err != nil || report.Amount != nil || report.Status != "insufficient_data" {
		t.Fatalf("conditional amount: %+v %v", report, err)
	}
}

func TestQwenDisputeCannotApproveOrInventEvidence(t *testing.T) {
	ref := Ref{"Выбранный лист", "B7"}
	book := Book{Cells: []Cell{{Ref: ref, Value: "110", Number: "110"}}, PrecheckContext: json.RawMessage(`{"conditional_units":true}`)}
	for _, test := range []struct {
		outcome, cell string
		valid         bool
	}{
		{"missing", "B7", true}, {"error", "B7", true}, {"ok", "B7", false}, {"error", "D1", false},
	} {
		t.Run(test.outcome+test.cell, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Messages []struct{ Content string } }
				if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 {
					t.Error("wrong request")
					return
				}
				var findings []Finding
				if strings.Contains(req.Messages[1].Content, `"disputes"`) {
					findings = []Finding{{Rule: "baseline", Outcome: test.outcome, Action: "Сверьте", Explanation: "Проверено", Evidence: []Ref{{ref.Sheet, test.cell}}}}
				} else {
					for _, rule := range Rules {
						findings = append(findings, Finding{Rule: rule.ID, Outcome: "ok", Explanation: "fixture", Evidence: []Ref{ref}})
					}
					findings[0].Outcome = "error"
					findings[0].Action = "Уточните базу"
				}
				body, _ := json.Marshal(map[string]any{"checks": findings})
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(body)}}}})
			}))
			defer srv.Close()
			report, err := (Model{Model: "qwen3.8:27b", BaseURL: srv.URL + "/v1"}).Finance(context.Background(), domain.Card{}, book)
			if test.valid != (err == nil) || test.valid && (report.Checks[0].Outcome != test.outcome || report.Status == "verified") {
				t.Fatalf("invalid review: %+v %v", report, err)
			}
		})
	}
}

func TestQwenCompletesOnlyMissingRules(t *testing.T) {
	findings := []Finding{{Rule: "uncertainty", Outcome: "missing", Action: "Допущения?", Explanation: "Нет пояснений"}}
	for _, r := range Rules {
		if r.ID != "baseline" && r.ID != "double_count" {
			findings = append(findings, Finding{Rule: r.ID, Outcome: "missing", Action: "Источник?", Explanation: "Нет источника"})
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string }
			Format   struct{ Type string } `json:"response_format"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || req.Format.Type != "json_schema" {
			t.Error("wrong request")
			return
		}
		var in struct{ Rules []Rule }
		if json.Unmarshal([]byte(req.Messages[1].Content), &in) != nil || len(in.Rules) != 2 || in.Rules[0].ID != "baseline" || in.Rules[1].ID != "double_count" {
			t.Error("wrong rules")
			return
		}
		extra := []Finding{}
		for _, rule := range in.Rules {
			extra = append(extra, Finding{Rule: rule.ID, Outcome: "missing", Action: "Уточните", Explanation: "Нет данных"})
		}
		body, _ := json.Marshal(map[string]any{"checks": extra})
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(body)}}}})
	}))
	defer srv.Close()
	out, err := (Model{Model: "qwen3.8:27b", BaseURL: srv.URL + "/v1"}).completeRules(context.Background(), domain.Card{}, Book{}, Book{}, findings)
	if err != nil || len(out) != len(findings)+2 || out[0].Explanation != findings[0].Explanation {
		t.Fatalf("incomplete supplement: %v", err)
	}
	if _, err := Assess(domain.Card{}, Book{}, out, nil); err != nil {
		t.Fatal(err)
	}
}
