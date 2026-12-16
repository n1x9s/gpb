package integration_test

import "testing"

func TestRegistryBoardReflectsCurrentReview(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyWithEstimates{}
	h.pipeline.ManualReviewWithoutAI = true
	id := h.create("Статус на доске")
	path := "/initiatives/" + id
	check := func(actor, status string, want int) {
		t.Helper()
		page := h.json(200, "GET", "/initiatives?q="+id[:8]+"&board_status="+status, actor, "", nil)
		rows := page["items"].([]any)
		if len(rows) != want || (want == 1 && rows[0].(object)["board_status"] != status) {
			t.Fatal(page)
		}
		if want == 1 && status == "confirmed" && rows[0].(object)["version_no"] != float64(1) {
			t.Fatal(rows)
		}
	}
	check("ann", "draft", 1)
	h.json(400, "GET", "/initiatives?board_status=other", "ann", "", nil)
	h.json(400, "GET", "/initiatives?quarter=5", "ann", "", nil)
	card := h.json(200, "GET", path, "ann", "", nil)
	h.json(200, "PUT", path+"/observers", "ann", "", object{"items": []string{"other"}, "expected_revision": card["revision"]})
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if ok, err := h.worker.Next(t.Context()); err != nil || !ok {
			t.Fatal(err)
		}
	}
	check("rev", "review", 1)
	check("ann", "confirmed", 0)
	card = h.json(200, "GET", path, "ann", "", nil)
	h.json(201, "POST", path+"/reviews", "rev", "", object{"decision": "approved", "task_id": up["task_id"], "version_id": up["version_id"], "expected_revision": card["revision"], "review_mode": "manual_without_ai"})
	check("ann", "confirmed", 1)
	check("other", "confirmed", 0)
	card = h.json(200, "GET", path, "ann", "", nil)
	h.json(200, "PATCH", path, "ann", "", object{"title": "Новая ревизия", "expected_revision": card["revision"]})
	check("ann", "draft", 1)
	check("ann", "confirmed", 0)
}

// A server-confirmed blocker is a property of the run, never a human review.
func TestRegistryAutoReturn(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyWithImported{}
	id := h.create("Блокирующее замечание")
	path := "/initiatives/" + id
	card := h.json(200, "GET", path, "ann", "", nil)
	h.json(200, "PUT", path+"/observers", "ann", "", object{"items": []string{"other"}, "expected_revision": card["revision"]})
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if ok, err := h.worker.Next(t.Context()); err != nil || !ok {
			t.Fatal(err)
		}
	}
	result, err := h.DB.Exec(t.Context(), `UPDATE runs SET status='completed', step='done', novelty='{"status":"new"}',
        finance='{"auto_returned":true,"status":"verification_error","amount":{"kind":"forecast","period":"annual","kopecks":99999},"checks":[{"severity":"blocker","rule":"excel_error","outcome":"error"}]}'
        WHERE id=$1 AND step='novelty'`, up["task_id"])
	if err != nil || result.RowsAffected() != 1 {
		t.Fatal(result, err)
	}
	check := func(actor, status string, want bool) {
		t.Helper()
		card = h.json(200, "GET", path, actor, "", nil)
		if card["auto_returned"] != want {
			t.Fatal(card)
		}
		page := h.json(200, "GET", "/initiatives?q="+id+"&board_status="+status, actor, "", nil)
		rows := page["items"].([]any)
		if len(rows) != 1 || rows[0].(object)["auto_returned"] != want {
			t.Fatal(page)
		}
	}
	check("other", "review", false)
	check("ann", "clarification", true)
	check("rev", "clarification", true)
	for _, decision := range []string{"approved", "changes_requested"} {
		h.json(409, "POST", path+"/reviews", "rev", "", object{"decision": decision, "task_id": up["task_id"], "version_id": up["version_id"], "expected_revision": card["revision"], "comment": "Проверка"})
	}
	a := h.json(200, "GET", "/analytics", "ann", "", nil)
	if len(a["effects"].([]any)) != 0 || len(a["imported"].([]any)) != 0 {
		t.Fatal(a)
	}
	h.json(200, "PATCH", path, "ann", "", object{"title": "Уточнённая версия", "expected_revision": card["revision"]})
	check("ann", "draft", false)
	hist := h.json(200, "GET", path+"/history", "rev", "", nil)
	v := hist["versions"].([]any)[0].(object)
	if len(v["reviews"].([]any)) != 0 || v["tasks"].([]any)[0].(object)["finance"].(object)["auto_returned"] != true {
		t.Fatal(v)
	}
}

func TestApprovalReasonForCurrentFinance(t *testing.T) {
	for _, status := range []string{"insufficient_data", "verification_error", "verified"} {
		t.Run(status, func(t *testing.T) {
			h := newIntegration(t)
			h.pipeline.Precheck = readyWithImported{}
			id := h.create("Проверка обоснования")
			path := "/initiatives/" + id
			up := h.upload(202, id, "verified.xlsx", "")
			for i := 0; i < 2; i++ {
				if ok, err := h.worker.Next(t.Context()); err != nil || !ok {
					t.Fatal(err)
				}
			}
			result, err := h.DB.Exec(t.Context(), `UPDATE runs SET status='completed',step='done',novelty='{"status":"new"}',finance=jsonb_build_object('status',$2::text) WHERE id=$1 AND step='novelty'`, up["task_id"], status)
			if err != nil || result.RowsAffected() != 1 {
				t.Fatal(result, err)
			}
			card := h.json(200, "GET", path, "rev", "", nil)
			in := object{"task_id": up["task_id"], "version_id": up["version_id"], "expected_revision": card["revision"], "decision": "approved"}
			if status != "verified" {
				h.json(422, "POST", path+"/reviews", "rev", "", in)
				in["comment"] = " \n\t "
				h.json(422, "POST", path+"/reviews", "rev", "", in)
				in["comment"] = "Основание подтверждено дополнительным замером."
			}
			h.json(201, "POST", path+"/reviews", "rev", "", in)
			hist := h.json(200, "GET", path+"/history", "rev", "", nil)
			reviews := hist["versions"].([]any)[0].(object)["reviews"].([]any)
			if len(reviews) != 1 || status != "verified" && reviews[0].(object)["comment"] != in["comment"] {
				t.Fatal(reviews)
			}
		})
	}
}
