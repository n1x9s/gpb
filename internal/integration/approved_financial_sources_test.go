package integration_test

import (
	"context"
	"testing"
)

// Exercise the actual precheck, review and read endpoints. The finance result is
// a database fixture: this test is independent of the model's prompt and reply.
func TestApprovedModelWorkbookSources(t *testing.T) {
	for _, tc := range []struct{ field, invalidate string }{
		{"imported", "edit"},
		{"estimates", "rerun"},
		{"imported", "replace"},
	} {
		t.Run(tc.field+"/"+tc.invalidate, func(t *testing.T) {
			field := tc.field
			h := newIntegration(t)
			ctx := context.Background()
			h.pipeline.Precheck = readyWithImported{}
			if field == "estimates" {
				h.pipeline.Precheck = readyWithEstimates{}
			}
			id := h.create("Финансы из книги")
			path := "/initiatives/" + id
			up := h.upload(202, id, "verified.xlsx", "")
			run := up["task_id"].(string)
			for i := 0; i < 2; i++ {
				if ok, err := h.worker.Next(ctx); err != nil || !ok {
					t.Fatal(ok, err)
				}
			}
			conditional := tc.invalidate == "edit"
			status := "verified"
			if field == "estimates" {
				status = "insufficient_data"
			}
			// A model amount must never be booked alongside the workbook rows.
			result, err := h.DB.Exec(ctx, `UPDATE runs SET status='completed',step='done',
				novelty='{"status":"new"}', precheck=precheck||jsonb_build_object('conditional_units',$3::boolean),
				finance=jsonb_build_object('status',$2::text,'amount',
				    '{"kind":"forecast","period":"annual","kopecks":99999}'::jsonb)
				WHERE id=$1 AND step='novelty' AND precheck->>'status'='ready_for_ai'`, run, status, conditional)
			if err != nil || result.RowsAffected() != 1 {
				t.Fatal(result, err)
			}
			check := func(want int) {
				t.Helper()
				a := h.json(200, "GET", "/analytics", "ann", "", nil)
				if a["total"] != float64(1) || len(a[field].([]any)) != want || len(a["effects"].([]any)) != 0 || len(a["financial"].([]any)) != 0 {
					t.Fatal(a)
				}
				p := h.json(200, "GET", path+"/financial-plan", "rev", "", nil)
				if p["can_edit"] != false || p["plan"] != nil || len(p[field].([]any)) != want {
					t.Fatal(p)
				}
				if want > 0 && field == "imported" {
					if (a["without_amount"] == float64(1)) != conditional {
						t.Fatal(a)
					}
					for _, view := range []object{a, p} {
						row := view[field].([]any)[0].(object)
						if row["conditional_units"] != conditional || row["income"] != float64(12345) || row["expense"] != float64(1200) {
							t.Fatal(row)
						}
					}
				}
			}
			review := func(decision string) {
				t.Helper()
				card := h.json(200, "GET", path, "ann", "", nil)
				h.json(201, "POST", path+"/reviews", "rev", "", object{
					"task_id": run, "version_id": up["version_id"], "expected_revision": card["revision"],
					"review_mode": "ai", "decision": decision, "comment": "Проверка расчёта",
				})
			}
			check(0)
			review("approved")
			check(2)
			review("approved")
			check(2)
			for _, query := range []string{"quarter=2", "team=A", "effect_year=2026", "department=Другое"} {
				if a := h.json(200, "GET", "/analytics?"+query, "ann", "", nil); len(a[field].([]any)) != 0 {
					t.Fatal(query, a)
				}
			}
			review("changes_requested")
			check(0)
			review("approved")
			check(2)
			card := h.json(200, "GET", path, "ann", "", nil)
			switch tc.invalidate {
			case "edit":
				h.json(200, "PATCH", path, "ann", "", object{"expected_revision": card["revision"], "description": "Условия изменены"})
			case "rerun":
				h.json(202, "POST", "/file-versions/"+up["version_id"].(string)+"/tasks", "ann", "", object{"expected_revision": card["revision"]})
			case "replace":
				next := h.upload(202, id, "missing.xlsx", "")
				if ok, err := h.worker.Next(ctx); err != nil || !ok {
					t.Fatal(ok, err)
				}
				if got := h.json(200, "GET", path, "ann", "", nil); got["current_version_id"] != next["version_id"] {
					t.Fatal(got)
				}
			}
			check(0)
		})
	}
}

func TestNoveltyOnlyApprovalDoesNotImport(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyWithImported{}
	h.create("Существующая инициатива")
	h.duplicate.Store(true)
	id := h.create("Возможный дубль")
	up := h.upload(202, id, "verified.xlsx", "")
	run := up["task_id"].(string)
	result := h.finish(run)
	if result["processing_status"] != "completed" || result["finance"] != nil || result["block_reason"] != "similar_initiatives" {
		t.Fatal(result)
	}
	path := "/initiatives/" + id
	card := h.json(200, "GET", path, "ann", "", nil)
	h.json(201, "POST", path+"/reviews", "rev", "", object{
		"task_id": run, "version_id": up["version_id"], "expected_revision": card["revision"],
		"review_mode": "ai", "decision": "approved",
	})
	for _, endpoint := range []string{"/analytics", path + "/financial-plan"} {
		if got := h.json(200, "GET", endpoint, "ann", "", nil); len(got["imported"].([]any)) != 0 {
			t.Fatal(endpoint, got)
		}
	}
}
