package checks

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/n1x9s/gpb/internal/domain"
)

func TestFinanceBookScopesAndBinds(t *testing.T) {
	in := PrecheckInput{TaskID: "task", VersionID: "v", ContextVersion: "ctx", InitiativeID: "i", SourceSHA256: strings.Repeat("a", 64)}
	area := map[string]any{"sheet": "Лист", "range": "B3:D12", "confirmed": true, "provenance": "тест"}
	ctx := map[string]any{"initiative": map[string]any{"initiative_id": "i", "name": "Инициатива", "confirmed": true, "provenance": "проверено"}, "areas": []any{area},
		"selection":       map[string]any{"loss": map[string]any{"confirmed": true, "selected_id": "context:chosen", "rejected_ids": []string{"context:discarded", `file:["Лист","B3","B5"]`}, "reason": "уточнение", "provenance": "инициатор"}},
		"context_sources": map[string]any{"loss": []any{map[string]any{"id": "chosen", "confirmed": true, "value": 0, "provenance": "акт"}, map[string]any{"id": "discarded", "confirmed": false, "value": "SECRET"}}},
		"methodology":     map[string]any{"confirmed": true, "method": "loss_totals", "unknown": "SECRET"}}
	in.Context, _ = json.Marshal(ctx)
	req, _ := adapterContext(in.Context, in)
	rawBook := Book{SHA256: in.SourceSHA256, Sheets: []string{"Лист", "SECRET"}, Cells: []Cell{
		{Ref: Ref{"SECRET", "A1"}, Value: "SECRET · значения в условных денежных единицах"},
		{Ref: Ref{"Лист", "B3"}, Value: "Риск"},
		{Ref: Ref{"Лист", "B4"}, Value: "7", Number: "7"},
		{Ref: Ref{"Лист", "B5"}, Value: "SECRET"},
		{Ref: Ref{"Лист", "C5"}, Value: "SECRET"},
		{Ref: Ref{"Лист", "D5"}, Formula: "SECRET!A1", Value: "SECRET"},
		{Ref: Ref{"Лист", "A4"}, Value: "SECRET"},
	}}
	cells := []any{}
	for _, v := range rawBook.Cells[1:] {
		cells = append(cells, map[string]any{"coordinate": v.Cell, "hidden_row": v.Cell == "C5"})
	}
	packet := map[string]any{
		"schema_version": "ai-input-2.0", "task_id": "task", "version_id": "v", "source_sha256": in.SourceSHA256, "context_version": "ctx",
		"rules_version": "v2", "methodology_rules_version": "test", "gate_policy": "v2", "profile": nil, "methodology": req["methodology"],
		"initiative": req["initiative"], "areas": req["areas"], "resolved_areas": req["areas"],
		"context_sources": req["context_sources"], "selection": req["selection"], "irrelevant_features": map[string]any{},
		"composite_tables": []any{}, "evidence": []any{}, "note": "SECRET", "estimates": []any{map[string]string{"kind": "risk_limit", "amount": "7", "unit": "у.е.", "period": "T", "source": "Лист!B4", "label": "Предел", "warning": "Оценка"}},
		"extraction": map[string]any{"source_sha256": in.SourceSHA256, "sheets": []any{map[string]any{"name": "Лист", "visibility": "visible", "cells": cells}}, "candidates": []any{}, "private": "SECRET"},
	}
	top := map[string]any{"schema_version": "precheck-1.0", "adapter_schema_version": "adapter-1.0", "status": "ready_for_ai", "task_id": "task", "version_id": "v", "initiative_id": "i", "context_version": "ctx", "source_sha256": in.SourceSHA256, "rules_version": "v2", "questions": []any{}, "draft_selection": map[string]any{}, "error": nil}
	run := func(valid bool) {
		t.Helper()
		public, _ := json.Marshal(top)
		ai, _ := json.Marshal(packet)
		got, err := FinanceBook(rawBook, in, public, ai)
		if !valid {
			if err == nil || len(got.Cells) != 0 || len(got.PrecheckContext) != 0 {
				t.Fatal("broken binding permitted")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		result, _ := json.Marshal(got)
		for _, s := range []string{"SECRET", in.SourceSHA256, "extraction", "discarded", "B5", "C5", "A4", "context_version"} {
			if strings.Contains(string(result), s) {
				t.Fatal(s, string(result))
			}
		}
		for _, s := range []string{`"conditional_units":true`, `"value":0`, "risk_limit", "loss_totals", "context:chosen", "Лист!B4"} {
			if !strings.Contains(string(result), s) {
				t.Fatal(s, string(result))
			}
		}
		if len(got.Cells) != 3 || !got.Cells[2].FormulaUnreadable || len(got.Sheets) != 1 {
			t.Fatal(got)
		}
	}
	run(true)
	rawBook.Cells = append(rawBook.Cells, Cell{Ref: Ref{"Лист", "D11"}, Formula: "SUM(B4:B4)", Number: "0"})
	run(false)
	rawBook.Cells = rawBook.Cells[:len(rawBook.Cells)-1]
	for _, fields := range []map[string]any{top, packet} {
		for _, key := range []string{"task_id", "version_id", "context_version", "source_sha256", "rules_version"} {
			prior := fields[key]
			fields[key] = "other"
			run(false)
			fields[key] = prior
		}
	}
	top["status"] = "needs_clarification"
	run(false)
	top["status"] = "ready_for_ai"
	packet["resolved_areas"] = []any{map[string]any{"sheet": "SECRET", "range": "A1", "confirmed": true, "provenance": "test"}}
	run(false)
	packet["resolved_areas"] = req["areas"]
	rawBook.SHA256 = strings.Repeat("b", 64)
	run(false)
}

// Optional local acceptance, no model call or workbook checked into git.
func TestFinanceBookEducationalWorkbook(t *testing.T) {
	path := os.Getenv("GPB_OCR_XLSX")
	if path == "" {
		t.Skip("Set GPB_OCR_XLSX to OCR v5.1")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	book, err := ParseWorkbook("example.xlsx", content)
	if err != nil {
		t.Fatal(err)
	}
	book.SHA256 = domain.Digest(content)
	for _, tc := range []struct {
		sheet               string
		ranges              []string
		estimates, imported int
	}{
		{"Автоматизация ввода данных", []string{"A1:K27"}, 3, 0},
		{"OCR отчётность", []string{"B3:M35"}, 0, 8},
		{"OCR отчётность ЮЛ", []string{"A3:H21"}, 2, 0},
		{"Проверка первичных документов", []string{"A2:B9"}, 2, 0},
		{"Проверка первичных документов", []string{"A14:B17", "A4:B5"}, 1, 0},
	} {
		t.Run(tc.sheet+"_"+tc.ranges[0], func(t *testing.T) {
			in := PrecheckInput{TaskID: "task", VersionID: "v", ContextVersion: "ctx", InitiativeID: "i", SourceSHA256: book.SHA256, Content: content}
			var areas []financeArea
			for _, r := range tc.ranges {
				areas = append(areas, financeArea{tc.sheet, r, true, "test"})
			}
			in.Context, _ = json.Marshal(map[string]any{"initiative": map[string]any{"initiative_id": "i", "name": "Пример", "confirmed": true, "provenance": "тест"}, "areas": areas})
			pre, err := (Adapter{Dir: "../../python-adapter"}).Run(context.Background(), in)
			if err != nil || pre.Status != "ready_for_ai" {
				t.Fatal(err, pre.Status, pre.Error)
			}
			got, err := FinanceBook(book, in, pre.Public, pre.AIInput)
			if err != nil {
				t.Fatal(err)
			}
			var projection financeContext
			if json.Unmarshal(got.PrecheckContext, &projection) != nil || !projection.Conditional || len(projection.Imported) != tc.imported || len(projection.Estimates) != tc.estimates || len(got.Sheets) != 1 || got.Sheets[0] != tc.sheet || len(got.Cells) == 0 {
				t.Fatal("invalid scope")
			}
			for _, r := range projection.Imported {
				if !r.ConditionalUnits {
					t.Fatal("conditional amount labeled as real currency")
				}
			}
			for _, c := range got.Cells {
				if c.FormulaUnreadable {
					t.Errorf("unreadable %s", c.Cell)
				}
				if tc.sheet == "OCR отчётность ЮЛ" && c.Cell == "C19" && c.Number != "59" {
					t.Error(c.Number)
				}
			}
			if tc.ranges[0] == "A2:B9" && populationConflict(got, projection.Estimates) == nil {
				t.Error("expected a conflict between B9 and A3")
			}
			if tc.sheet == "OCR отчётность" {
				for addr, want := range map[string]int64{"M16": 218616, "M24": -132392, "M33": 86224, "F4": -132392, "G4": 65, "H4": 52424} {
					if n, ok := kopecks(got.Index()[Ref{tc.sheet, addr}].Number, 100); !ok || n != want {
						t.Errorf("%s: %d want %d", addr, n, want)
					}
				}
				if len(mixedFlows(got)) == 0 {
					t.Error("expected mixed flows")
				}
			}
			t.Logf("cells=%d, estimates=%d, direct=%d", len(got.Cells), len(projection.Estimates), len(projection.Imported))
		})
	}
}

func TestBoundMoney(t *testing.T) {
	rows := []domain.ImportedAmounts{{Period: "T", Income: 12, Expense: 1234, IncomeSource: "Лист!B4 (выбор инициатора, кеш формулы)", ExpenseSource: "Инициатор: акт"}}
	index := map[string]bool{"Лист!B4": true, "Лист!B5": true}
	raw := `{"money_cells":{"sheet":"Лист","income":"$B$4","confirmed":true},"money_answers":{"expense:T":{"value":"12.34","source":"акт"}}}`
	if !boundMoney(rows, index, []byte(raw)) {
		t.Fatal("valid override rejected")
	}
	for _, pair := range [][2]string{{"12.34", "0"}, {"акт", "другой"}, {"$B$4", "B5"}, {"true", "false"}, {"expense:T", "expense:T+1"}} {
		if boundMoney(rows, index, []byte(strings.ReplaceAll(raw, pair[0], pair[1]))) {
			t.Fatal("stale override", pair)
		}
	}
}
