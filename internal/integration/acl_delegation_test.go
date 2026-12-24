package integration_test

import (
	"context"
	"testing"
	"time"
)

func TestDelegationAndObserverBoundaries(t *testing.T) {
	h := newIntegration(t)
	ctx := context.Background()
	if _, err := h.DB.Exec(ctx, `INSERT INTO directions(name,code,lead,active) VALUES('Операции','OPS','rev',true),('Архив','OLD','rev',false) ON CONFLICT(name) DO UPDATE SET lead=excluded.lead,active=excluded.active`); err != nil {
		t.Fatal(err)
	}
	h.pipeline.Precheck = readyPrecheck{}
	h.pipeline.ManualReviewWithoutAI = true
	id := h.create("Замещение")
	card := h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	h.json(200, "PUT", "/initiatives/"+id+"/observers", "ann", "", object{"items": []string{"other"}, "expected_revision": card["revision"]})
	up := h.upload(202, id, "verified.xlsx", "")
	for i := 0; i < 2; i++ {
		if worked, err := h.worker.Next(ctx); !worked || err != nil {
			t.Fatalf("worker %v %v", worked, err)
		}
	}
	run, version := up["task_id"].(string), up["version_id"].(string)
	observer := h.json(200, "GET", "/initiatives/"+id, "other", "", nil)
	if observer["observer_only"] != true || observer["can_review"] != false || observer["finance"] != nil || observer["amount"] != nil || len(observer["versions"].([]any)) != 0 {
		t.Fatal(observer)
	}
	if a := h.json(200, "GET", "/analytics", "other", "", nil); a["total"] != float64(0) {
		t.Fatal(a)
	}
	h.json(200, "GET", "/initiatives/"+id+"/messages", "other", "", nil)
	const comment = "Комментарий наблюдателя"
	created := h.json(201, "POST", "/initiatives/"+id+"/messages", "other", "", object{"text": comment, "version_id": version})
	thread := h.json(200, "GET", "/initiatives/"+id+"/messages", "ann", "", nil)
	items := thread["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected one observer comment, got %d", len(items))
	}
	msg := items[0].(object)
	if msg["id"] != created["id"] || msg["author_id"] != "other" || msg["version_id"] != version || msg["text"] != comment {
		t.Fatalf("unexpected observer comment: %v", msg)
	}
	h.json(404, "GET", "/initiatives/"+id+"/history", "other", "", nil)
	h.json(403, "GET", "/file-versions/"+version, "other", "", nil)
	h.json(403, "GET", "/tasks/"+run+"/precheck", "other", "", nil)
	h.json(403, "GET", "/tasks/"+run+"/logs", "other", "", nil)
	status := h.json(200, "GET", "/tasks/"+run, "other", "", nil)
	if status["finance"] != nil || status["novelty"] != nil {
		t.Fatal(status)
	}
	now := time.Now().UTC()
	grant := object{"to": "rev2", "role": "validator", "scope": "Операции", "start": now.Add(-time.Hour), "end": now.Add(time.Hour), "timezone": "Europe/Moscow", "reason": "Замещение"}
	h.json(403, "POST", "/delegations", "ann", "", grant)
	bad := object{"to": "rev2", "role": "validator", "scope": "Архив", "start": now.Add(-time.Hour), "end": now.Add(time.Hour), "timezone": "Europe/Moscow", "reason": "Замещение"}
	h.json(403, "POST", "/delegations", "rev", "", bad)
	d := h.json(201, "POST", "/delegations", "rev", "", grant)
	h.json(409, "POST", "/delegations", "rev", "", grant)
	detail := h.json(200, "GET", "/initiatives/"+id, "rev2", "", nil)
	if detail["can_review"] != true || detail["observer_only"] != false {
		t.Fatal(detail)
	}
	h.json(200, "GET", "/file-versions/"+version, "rev2", "", nil)
	h.json(403, "POST", "/delegations", "rev2", "", object{"to": "rev", "role": "validator", "scope": "Операции", "start": now.Add(-time.Hour), "end": now.Add(time.Hour), "timezone": "Europe/Moscow", "reason": "Цепочка"})
	card = h.json(200, "GET", "/initiatives/"+id, "ann", "", nil)
	h.json(201, "POST", "/initiatives/"+id+"/reviews", "rev2", "", object{"version_id": version, "task_id": run, "expected_revision": card["revision"], "decision": "approved", "review_mode": "manual_without_ai"})
	h.json(200, "DELETE", "/delegations/"+d["id"].(string), "rev", "", nil)
	h.json(404, "GET", "/initiatives/"+id, "rev2", "", nil)
	h.json(200, "GET", "/initiatives/"+id, "rev", "", nil)
}

func TestReaderLeadAdminDelegationsAndExpiry(t *testing.T) {
	h := newIntegration(t)
	ctx := context.Background()
	if _, err := h.DB.Exec(ctx, `INSERT INTO directions(name,code,lead,active) VALUES('Операции','OPS','rev',true) ON CONFLICT(name) DO UPDATE SET lead=excluded.lead,active=true`); err != nil {
		t.Fatal(err)
	}
	id := h.create("Границы замещения")
	now := time.Now().UTC()
	grant := func(to, role, scope string) object {
		return object{"to": to, "role": role, "scope": scope, "start": now.Add(-time.Hour), "end": now.Add(time.Hour), "timezone": "Europe/Moscow", "reason": "Замещение"}
	}
	reader := h.json(201, "POST", "/delegations", "ann", "", grant("other", "reader", "Операции"))
	if v := h.json(200, "GET", "/initiatives/"+id, "other", "", nil); v["observer_only"] != true {
		t.Fatal(v)
	}
	h.json(403, "POST", "/delegations", "other", "", grant("rev2", "reader", "Операции"))
	if _, err := h.DB.Exec(ctx, `UPDATE delegations SET end_at=$2 WHERE id=$1`, reader["id"], now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.json(404, "GET", "/initiatives/"+id, "other", "", nil)
	lead := h.json(201, "POST", "/delegations", "rev", "", grant("other", "lead", "Операции"))
	var manages bool
	if err := h.DB.QueryRow(ctx, `SELECT gpb_manages('other','Операции')`).Scan(&manages); err != nil || !manages {
		t.Fatal(manages, err)
	}
	h.json(403, "POST", "/delegations", "other", "", grant("rev2", "lead", "Операции"))
	h.json(200, "DELETE", "/delegations/"+lead["id"].(string), "rev", "", nil)
	if err := h.DB.QueryRow(ctx, `SELECT gpb_manages('other','Операции')`).Scan(&manages); err != nil || manages {
		t.Fatal(manages, err)
	}
	admin := h.json(201, "POST", "/delegations", "rev2", "", grant("other", "admin", "workspace"))
	if err := h.DB.QueryRow(ctx, `SELECT gpb_manages('other','')`).Scan(&manages); err != nil || !manages {
		t.Fatal(manages, err)
	}
	// Workspace settings rights do not grant any initiative data.
	h.json(404, "GET", "/initiatives/"+id, "other", "", nil)
	h.json(200, "DELETE", "/delegations/"+admin["id"].(string), "rev2", "", nil)
	if err := h.DB.QueryRow(ctx, `SELECT gpb_manages('other','')`).Scan(&manages); err != nil || manages {
		t.Fatal(manages, err)
	}
}
