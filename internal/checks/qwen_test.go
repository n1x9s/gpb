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
		body, _ := json.Marshal(map[string]any{"checks": keyedTestChecks(findings), "amount": AmountSource{Ref: ref, Unit: "rub", Period: "annual", Kind: "forecast"}})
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
	book := Book{Cells: []Cell{{Ref: ref, Value: "110", Number: "110"}, {Ref: Ref{ref.Sheet, "B8"}, Value: "пояснение"}, {Ref: Ref{ref.Sheet, "B9"}, Value: "другое"}}, PrecheckContext: json.RawMessage(`{"conditional_units":true}`)}
	for _, test := range []struct {
		outcome, cell string
		valid         bool
	}{
		{"missing", "B7", true}, {"error", "B7", true}, {"ok", "B7", false}, {"error", "D1", false}, {"ok", "B8,B9", true}, {"ok", "B7,B8", true},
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
					findings = []Finding{{Rule: "baseline", Outcome: test.outcome, Action: "Сверьте", Explanation: "Проверено"}}
					for _, a := range strings.Split(test.cell, ",") {
						findings[0].Evidence = append(findings[0].Evidence, Ref{ref.Sheet, a})
					}
				} else {
					for _, rule := range Rules {
						findings = append(findings, Finding{Rule: rule.ID, Outcome: "ok", Explanation: "fixture", Evidence: []Ref{ref}})
					}
					findings[0].Outcome = "error"
					findings[0].Action = "Уточните базу"
				}
				var payload any = findings
				if len(findings) > 1 {
					payload = keyedTestChecks(findings)
				}
				body, _ := json.Marshal(map[string]any{"checks": payload})
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(body)}}}})
			}))
			defer srv.Close()
			report, err := (Model{Model: "qwen3.8:27b", BaseURL: srv.URL + "/v1"}).Finance(context.Background(), domain.Card{}, book)
			want := test.outcome
			if test.cell == "B8,B9" {
				want = "missing"
			}
			if test.valid != (err == nil) || test.valid && (report.Checks[0].Outcome != want || (report.Status == "verified" && want != "ok")) {
				t.Fatalf("invalid review: %+v %v", report, err)
			}
		})
	}
}

func keyedTestChecks(fs []Finding) map[string]Finding {
	out := map[string]Finding{}
	for _, f := range fs {
		key := f.Rule
		f.Rule = ""
		out[key] = f
	}
	return out
}
func TestRuleKeys(t *testing.T) {
	b, _ := json.Marshal(qwenFormat(Book{}, false, false))
	for _, r := range Rules {
		if !strings.Contains(string(b), r.ID) {
			t.Fatal(r.ID)
		}
	}
}

func TestQwenRechecksPositiveNoveltyMatches(t *testing.T) {
	for _, outcome := range []string{"true", "false", "null"} {
		t.Run(outcome, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				body := `{"comparisons":[{"initiative_id":"second","similar":true,"reason":"общая технология"},{"initiative_id":"third","similar":false,"reason":"иная операция"}]}`
				if calls == 2 {
					body = `{"same_operation_and_object":` + outcome + `,"reason":"сверили процессы"}`
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": body}}}})
			}))
			defer srv.Close()
			report, err := (Model{Model: "qwen3.8:27b", BaseURL: srv.URL + "/v1"}).Novelty(context.Background(), domain.Card{ID: "first"}, []domain.Card{{ID: "second"}, {ID: "third"}})
			if calls != 2 || (err != nil) != (outcome == "null") || (report.Status == "similar") != (outcome == "true") {
				t.Fatalf("calls=%d result=%+v err=%v", calls, report, err)
			}
		})
	}
}

func TestInvalidScopedReplyStopsAfterOneRepair(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) < 1 || (calls == 2 && !strings.Contains(req.Messages[0].Content, "не прошёл проверку формата")) {
			t.Error("missing correction prompt")
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "{}"}}}})
	}))
	defer srv.Close()
	b := Book{Cells: []Cell{{Ref: Ref{"Проект", "C3"}, Number: "100"}}, PrecheckContext: json.RawMessage(`{}`)}
	f, err := (Model{Model: "qwen3.8:27b", BaseURL: srv.URL + "/v1"}).Finance(t.Context(), domain.Card{}, b)
	expectCode(t, err, "llm_invalid_response")
	if calls != 2 || f.Status != "" || f.AutoReturned {
		t.Fatal(calls, f)
	}
}
