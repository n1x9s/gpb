package checks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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
	a, b, c := Ref{"Лист", "B7"}, Ref{"Лист", "B8"}, Ref{"Лист", "B9"}
	book := Book{Cells: []Cell{{Ref: a, Value: "110"}, {Ref: b, Value: "120"}, {Ref: c, Value: "unrelated"}}}
	for _, tc := range []struct {
		name, outcome, want string
		refs, injected      []Ref
	}{
		{"single", "ok", "missing", []Ref{a}, nil},
		{"confirmed", "ok", "ok", []Ref{b, a}, nil},
		{"error", "error", "error", []Ref{a, b}, nil},
		{"inline", "ok", "missing", []Ref{a, b}, nil},
		{"switch", "ok", "", []Ref{a, b}, []Ref{a, c}},
		{"swap", "missing", "", []Ref{a, b}, []Ref{b, a}},
		{"invent", "error", "", []Ref{a, b}, []Ref{{"Другой", "C10"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Messages []struct{ Content string }
					Format   json.RawMessage `json:"response_format"`
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || strings.Contains(req.Messages[1].Content, "unrelated") || strings.Contains(string(req.Format), "evidence") || !strings.Contains(string(req.Format), "baseline") {
					t.Error("wrong request")
				}
				edit := map[string]any{"outcome": tc.outcome, "explanation": "Проверено", "next_action": "Уточните"}
				if tc.injected != nil {
					edit["evidence"] = tc.injected
				}
				if tc.name == "inline" {
					edit["explanation"] = "Смотрите B9"
				}
				data, _ := json.Marshal(map[string]any{"baseline": edit})
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(data)}}}})
			}))
			defer srv.Close()
			fs := []Finding{{Rule: "baseline", Outcome: "error", Evidence: slices.Clone(tc.refs)}}
			err := (Model{Model: "qwen3.8:27b", BaseURL: srv.URL + "/v1"}).recheck(t.Context(), domain.Card{}, book, fs)
			if !slices.Equal(fs[0].Evidence, tc.refs) || (tc.want == "") != (err != nil) || err == nil && fs[0].Outcome != tc.want {
				t.Fatal(err, fs)
			}
			if err != nil && (err.(*Problem).Code != "llm_invalid_recheck" || err.(*Problem).Temporary) {
				t.Fatal(err)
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
	b, _ := json.Marshal(qwenFormat(Book{}, false))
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
				body := `{"c1":{"similar":true,"reason":"общая технология"},"c2":{"similar":false,"reason":"иная операция"}}`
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

func TestRecheckPreservesUnmeasuredForecastSources(t *testing.T) {
	b := matrixFixture([3]string{"Фактический эффект", "руб.", "5"})
	note := Ref{"Отчёт", "K19"}
	other := Ref{"Отчёт", "B7"}
	b.Cells = append(b.Cells, Cell{Ref: note, Value: "Итог взят по прогнозу без замера"}, Cell{Ref: other, Value: "Период"})
	b.PrecheckContext = json.RawMessage(`{}`)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fs := rulesOK(b.Cells[2].Ref)
		f := Finding{Rule: "presentation", Evidence: []Ref{note, other}, Outcome: "error", Explanation: "Проверьте основание", Action: "Подтвердите замер"}
		for i := range fs {
			if fs[i].Rule == f.Rule {
				fs[i] = f
			}
		}
		body := map[string]any{"checks": keyedTestChecks(fs)}
		if calls == 2 {
			body = map[string]any{"presentation": map[string]string{"outcome": "missing", "explanation": "Нет фактического замера.", "next_action": "Укажите замер"}}
		}
		data, _ := json.Marshal(body)
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(data)}}}})
	}))
	defer server.Close()
	report, err := (Model{Model: "qwen3.8:27b", BaseURL: server.URL + "/v1"}).Finance(t.Context(), domain.Card{}, b)
	if err != nil || calls != 2 || report.Status != "insufficient_data" || report.AutoReturned {
		t.Fatal(err, calls, report.Status)
	}
	for _, f := range report.Checks {
		if f.Rule == "presentation" && f.Outcome == "missing" && slices.Equal(f.Evidence, []Ref{note, other}) {
			return
		}
	}
	t.Fatal("original references lost")
}
