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
