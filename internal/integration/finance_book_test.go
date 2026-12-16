package integration_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/n1x9s/gpb/internal/repository/postgres"
)

// Exercise the actual SQL snapshot. The adapter contract itself is tested in
// checks.TestFinanceBookEducationalWorkbook without requiring Python here.
func TestFinanceBookSnapshot(t *testing.T) {
	h := newIntegration(t)
	ctx := context.Background()
	id := h.create("Проверка области")
	up := h.upload(202, id, "verified.xlsx", "")
	run := up["task_id"].(string)
	if ok, err := h.worker.Next(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		tag, err := h.DB.Exec(ctx, query, args...)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal(tag, err)
		}
	}
	// Keep the conditional-unit disclaimer outside the selected area.
	exec(`UPDATE file_versions SET workbook=jsonb_set(workbook,'{cells,0,value}','"В условных денежных единицах"'::jsonb) WHERE id=$1`, up["version_id"])
	in, err := h.repo.PrecheckInput(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	area := object{"sheet": "Экономика", "range": "A2:B2", "confirmed": true, "provenance": "тест"}
	initiative := object{"initiative_id": id, "name": "Выбор показателей", "confirmed": true, "provenance": "тест"}
	exec(`UPDATE runs SET step='finance',status='running',precheck_context=$2 WHERE id=$1`, run, object{"initiative": initiative, "areas": []object{area}})
	packet := object{
		"schema_version": "ai-input-2.0", "task_id": run, "version_id": in.VersionID, "source_sha256": in.SourceSHA256, "context_version": in.ContextVersion,
		"rules_version": "v2", "methodology_rules_version": "test", "gate_policy": "v2", "profile": nil, "methodology": nil,
		"initiative": initiative, "areas": []object{area}, "resolved_areas": []object{area},
		"context_sources": object{}, "selection": object{}, "irrelevant_features": object{},
		"composite_tables": []any{}, "evidence": []any{}, "note": "test",
		"extraction": object{"source_sha256": in.SourceSHA256, "sheets": []object{{"name": "Экономика", "visibility": "visible", "cells": []object{{"coordinate": "A2"}, {"coordinate": "B2"}, {"coordinate": "C2"}}}}, "candidates": []any{}},
	}
	top := object{"schema_version": "precheck-1.0", "adapter_schema_version": "adapter-1.0", "status": "ready_for_ai", "task_id": run, "version_id": in.VersionID, "initiative_id": id, "context_version": in.ContextVersion, "source_sha256": in.SourceSHA256, "rules_version": "v2", "questions": []any{}, "draft_selection": object{}, "error": nil}
	pub, _ := json.Marshal(top)
	ai, _ := json.Marshal(packet)
	if err = h.repo.WithinTx(ctx, func(tx postgres.Tx) error { return tx.SavePrecheckResult(ctx, run, pub, ai) }); err != nil {
		t.Fatal(err)
	}
	if pre := h.json(200, "GET", "/tasks/"+run+"/precheck", "ann", "", nil); pre["conditional_units"] != true {
		t.Fatal(pre)
	}
	card, book, err := h.repo.FinanceInput(ctx, run)
	if err != nil || card.ID != "" || card.ReviewerID != "" || len(book.Cells) != 2 || len(book.Sheets) != 1 || !strings.Contains(string(book.PrecheckContext), `"conditional_units":true`) {
		t.Fatal(card, book, err)
	}
	denied := func() {
		t.Helper()
		if _, b, err := h.repo.FinanceInput(ctx, run); err == nil || len(b.Cells) > 0 {
			t.Fatal("stale finance scope")
		}
	}
	exec(`UPDATE runs SET precheck_ai_input=NULL WHERE id=$1`, run)
	denied()
	exec(`UPDATE runs SET precheck_ai_input=$2,precheck_context_version='new' WHERE id=$1`, run, packet)
	denied()
	exec(`UPDATE runs SET precheck_context_version=$2 WHERE id=$1`, run, in.ContextVersion)
	exec(`UPDATE initiatives SET title='Изменено' WHERE id=$1`, id)
	denied()
	exec(`UPDATE initiatives SET title='Проверка области',current_task_id=NULL WHERE id=$1`, id)
	denied()
}
