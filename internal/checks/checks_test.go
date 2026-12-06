package checks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/n1x9s/gpb/internal/domain"

	"github.com/xuri/excelize/v2"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join("../../testdata/calculations", name))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func expectCode(t *testing.T, err error, want string) {
	t.Helper()
	var p *Problem
	if !errors.As(err, &p) || p.Code != want {
		t.Fatalf("want %s, got %v", want, err)
	}
}
func TestWorkbook(t *testing.T) {
	for _, c := range []struct{ name, sheet, cell, want string }{{"verified.xlsx", "Экономика", "B7", "1800000"}, {"other-layout.xlsx", "Решение", "G17", "120000"}} {
		b, e := ParseWorkbook(c.name, fixture(t, c.name))
		if e != nil {
			t.Fatal(e)
		}
		v := b.Index()[Ref{c.sheet, c.cell}]
		if v.Formula == "" || v.Number != c.want {
			t.Fatalf("%s: %+v", c.name, v)
		}
	}
	b, e := ParseWorkbook("mixed.xlsx", fixture(t, "mixed.xlsx"))
	if e != nil {
		t.Fatal(e)
	}
	if got := b.Index()[Ref{"Экономика", "B7"}].Fault; got != "#DIV/0!" {
		t.Fatalf("formula fault %q", got)
	}
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{{"empty.xlsx", fixture(t, "empty.xlsx"), "empty_file"}, {"none.xlsx", nil, "empty_file"}, {"file.pdf", []byte("%PDF"), "not_excel"}, {"renamed.xlsx", []byte("%PDF-1.6"), "not_excel"}, {"bad.xlsx", []byte("PK\x03\x04broken"), "damaged_file"}} {
		_, e := ParseWorkbook(c.name, c.data)
		expectCode(t, e, c.want)
	}
	f := excelize.NewFile()
	defer f.Close()
	f.SetCellValue("Sheet1", "A1", "Закрытый расчёт")
	var buf bytes.Buffer
	e = f.Write(&buf, excelize.Options{Password: "sample-password"})
	if e != nil {
		t.Fatal(e)
	}
	_, e = ParseWorkbook("protected.xlsx", buf.Bytes())
	expectCode(t, e, "encrypted_file")
}
func TestLegacyWorkbook(t *testing.T) {
	if exec.Command("python3", "-I", "-c", "import xlrd").Run() != nil {
		t.Skip("xlrd доступен в штатном Docker-образе")
	}
	b, e := ParseWorkbook("old.xls", fixture(t, "legacy.xls"))
	if e != nil {
		t.Fatal(e)
	}
	idx := b.Index()
	if idx[Ref{"Смета", "D5"}].Number != "2000.0" || !strings.Contains(idx[Ref{"Смета", "D7"}].Formula, "D5") {
		t.Fatalf("legacy cells: %+v", b.Cells)
	}
}
func rulesOK(ref Ref) []Finding {
	var out []Finding
	for _, r := range Rules {
		out = append(out, Finding{Rule: r.ID, Outcome: "ok", Explanation: "Данные проверены по учебному ответу.", Evidence: []Ref{ref}})
	}
	return out
}
func TestVerdictAndEvidence(t *testing.T) {
	ref := Ref{"Лист 3", "G9"}
	book := Book{Cells: []Cell{{Ref: ref, Number: "1.80125"}}}
	card := domain.Card{Stage: "pilot"}
	fs := rulesOK(ref)
	src := &AmountSource{ref, "million_rub", "annual", "forecast"}
	for _, c := range []struct{ outcome, status string }{{"ok", "verified"}, {"missing", "insufficient_data"}, {"error", "verification_error"}} {
		fs[0].Outcome = c.outcome
		fs[0].Action = "Проверьте базу"
		v, e := Assess(card, book, fs, src)
		if e != nil || v.Status != c.status || v.Amount.Kopecks != 180125000 {
			t.Fatalf("%+v %v", v, e)
		}
	}
	fs[1].Outcome = "missing"
	fs[1].Action = "Укажите источник"
	v, e := Assess(card, book, fs, nil)
	if e != nil || v.Status != "verification_error" || v.Checks[1].Outcome != "missing" {
		t.Fatalf("mixed: %+v %v", v, e)
	}
	fs[0].Evidence = []Ref{{"Лист 3", "Z99"}}
	_, e = Assess(card, book, fs, nil)
	expectCode(t, e, "llm_invalid_response")
	_, e = Assess(card, book, fs[:0], nil)
	expectCode(t, e, "llm_invalid_response")
}
func TestSemanticContract(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong provider path/auth")
		}
		var input struct{ Messages []struct{ Content string } }
		if e := json.NewDecoder(r.Body).Decode(&input); e != nil {
			t.Error(e)
		}
		if len(input.Messages) != 2 || !strings.Contains(input.Messages[1].Content, "сверяет счета") {
			t.Error("business context missing")
		}
		switch mode {
		case "rate":
			w.WriteHeader(429)
			return
		case "bad":
			w.Write([]byte("{}"))
			return
		}
		answer := `{"comparisons":[{"initiative_id":"b","similar":true,"reason":"Одинаковая проверка сумм в счетах."}]}`
		if mode == "omitted" {
			answer = `{"comparisons":[]}`
		}
		if mode == "foreign" {
			answer = strings.Replace(answer, `"b"`, `"unknown"`, 1)
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}})
	}))
	defer srv.Close()
	m := Model{BaseURL: srv.URL + "/v1", Model: "contract-test", Key: "test"}
	card := domain.Card{ID: "a", Title: "Контроль", Description: "Бухгалтер сверяет счета"}
	for _, value := range []string{"ok", "omitted", "foreign", "bad", "rate"} {
		mode = value
		res, err := m.Novelty(context.Background(), card, []domain.Card{card, {ID: "b", Title: "До оплаты", Description: "Верификация выставленных сумм"}})
		if value == "ok" {
			if err != nil || res.Status != "similar" || res.Compared != 1 || res.Matches[0].ID != "b" {
				t.Fatalf("%+v %v", res, err)
			}
		} else if value == "rate" {
			expectCode(t, err, "llm_http_error")
		} else {
			expectCode(t, err, "llm_invalid_response")
		}
	}
	res, err := (Model{}).Novelty(context.Background(), card, []domain.Card{card})
	if err != nil || res.Status != "new" {
		t.Fatal(res, err)
	}
	_, err = (Model{}).Finance(context.Background(), card, Book{})
	expectCode(t, err, "llm_not_configured")
}
