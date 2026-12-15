package integration_test

import (
	"context"
	"testing"
)

func TestDirectionLifecycle(t *testing.T) {
	h := newIntegration(t)
	input := object{"code": "OPS", "name": "Операции", "lead": "ann", "active": true}
	h.json(403, "POST", "/directions", "rev", "", input)
	d := h.json(201, "POST", "/directions", "rev2", "create", input)
	h.json(409, "POST", "/directions", "rev2", "", input)
	id := h.create("До архивирования")
	if h.json(200, "GET", "/initiatives", "rev2", "", nil)["total"] != float64(0) {
		t.Fatal("settings permission granted registry access")
	}
	h.json(403, "PATCH", "/directions/OPS", "ann", "", object{"lead": "rev", "active": false, "expected_revision": d["revision"]})
	h.json(200, "PATCH", "/directions/OPS", "ann", "", object{"lead": "ann", "active": false, "expected_revision": d["revision"]})
	h.json(409, "PATCH", "/directions/OPS", "rev2", "", object{"lead": "ann", "active": true, "expected_revision": d["revision"]})
	h.json(422, "POST", "/initiatives", "ann", "", object{"title": "Новая", "description": "Описание", "department": "Операции"})
	c := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	h.json(200, "PATCH", "/initiatives/"+id, "ann", "", object{"title": "После архива", "expected_revision": c["revision"]})
}

func TestFinancialPlanCurrentApprovedRun(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyPrecheck{}
	h.pipeline.ManualReviewWithoutAI = true
	id := h.create("Квартальная аналитика")
	path := "/initiatives/" + id
	plan := path + "/financial-plan"
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if ok, err := h.worker.Next(context.Background()); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	c := h.json(200, "GET", path, "ann", "", nil)
	q := object{"quarter": 2, "income": 123456, "payroll": 450, "infrastructure": 0, "equipment": 0, "hiring": 0}
	data := object{"task_id": up["task_id"], "team": "A", "effect_year": 2026, "launch_year": 2025, "source": "Пример", "quarters": []object{q}, "expected_revision": c["revision"]}
	h.json(409, "PUT", plan, "rev", "", data)
	approved := h.json(201, "POST", path+"/reviews", "rev", "", object{"decision": "approved", "task_id": up["task_id"], "version_id": up["version_id"], "expected_revision": c["revision"], "review_mode": "manual_without_ai"})
	data["expected_revision"] = approved["revision"]
	h.json(403, "PUT", plan, "ann", "", data)
	h.json(403, "PUT", plan, "rev2", "", data)
	delete(q, "hiring")
	h.json(422, "PUT", plan, "rev", "", data)
	q["hiring"] = 0
	data["quarters"] = []object{q, q}
	h.json(422, "PUT", plan, "rev", "", data)
	data["quarters"] = []object{q}
	saved := h.json(200, "PUT", plan, "rev", "save", data)
	h.json(200, "PUT", plan, "rev", "save", data)
	h.json(409, "PUT", plan, "rev", "", data)
	data["expected_revision"] = saved["revision"]
	q["income"] = 600
	latest := h.json(200, "PUT", plan, "rev", "", data)
	a := h.json(200, "GET", "/analytics?team=A&quarter=2&effect_year=2026&launch_year=2025", "ann", "", nil)
	rows := a["financial"].([]any)
	if len(rows) != 1 || rows[0].(object)["income"] != float64(600) || rows[0].(object)["quarter_complete"] != true {
		t.Fatal(a)
	}
	for _, filter := range []string{"team=B", "quarter=1", "effect_year=2024", "launch_year=2026"} {
		if h.json(200, "GET", "/analytics?"+filter, "ann", "", nil)["total"] != float64(0) {
			t.Fatal(filter)
		}
	}
	h.json(400, "GET", "/analytics?quarter=5", "ann", "", nil)
	h.json(404, "GET", plan, "other", "", nil)
	h.json(200, "PATCH", path, "ann", "", object{"expected_revision": latest["revision"], "title": "Изменено"})
	v := h.json(200, "GET", plan, "ann", "", nil)
	if v["plan"] != nil || len(v["history"].([]any)) != 2 {
		t.Fatal(v)
	}
	if len(h.json(200, "GET", "/analytics", "ann", "", nil)["financial"].([]any)) != 0 {
		t.Fatal("stale plan included")
	}
}

func TestQuarterFilterKeepsAnnualCoverage(t *testing.T) {
	h := newIntegration(t)
	h.pipeline.Precheck = readyPrecheck{}
	h.pipeline.ManualReviewWithoutAI = true
	for _, quarter := range []int{1, 2} {
		id := h.create("Команда А")
		path := "/initiatives/" + id
		up := h.upload(202, id, "verified.xlsx", "")
		for i := 0; i < 2; i++ {
			if ok, err := h.worker.Next(context.Background()); err != nil || !ok {
				t.Fatal(ok, err)
			}
		}
		c := h.json(200, "GET", path, "ann", "", nil)
		approved := h.json(201, "POST", path+"/reviews", "rev", "", object{"decision": "approved", "task_id": up["task_id"], "version_id": up["version_id"], "expected_revision": c["revision"], "review_mode": "manual_without_ai"})
		q := object{"quarter": quarter, "income": 100, "payroll": 0, "infrastructure": 0, "equipment": 0, "hiring": 0}
		h.json(200, "PUT", path+"/financial-plan", "rev", "", object{"task_id": up["task_id"], "team": "A", "effect_year": 2026, "launch_year": 2025, "source": "Пример", "quarters": []object{q}, "expected_revision": approved["revision"]})
	}
	for _, query := range []string{"quarter=1", "quarter=2"} {
		a := h.json(200, "GET", "/analytics?team=A&"+query, "ann", "", nil)
		rows := a["financial"].([]any)
		if len(rows) != 1 || a["total"] != float64(1) || rows[0].(object)["quarter_complete"] != false {
			t.Fatal(a)
		}
	}
}
