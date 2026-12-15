package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/n1x9s/gpb/internal/checks"
)

func TestNoveltyResumesFromSavedBatch(t *testing.T) {
	h := newIntegration(t)
	ctx := context.Background()
	_, err := h.DB.Exec(ctx, `INSERT INTO initiatives(title,description,department,stage,created_by) SELECT 'Кейс '||n,'Обезличенное описание','Учебное','idea','mentor' FROM generate_series(1,17) n`)
	if err != nil {
		t.Fatal(err)
	}
	id := h.create("Целевая заявка")
	run := h.upload(202, id, "verified.xlsx", "")["task_id"].(string)
	h.failLastBatch.Store(true)
	for range 2 {
		if _, err = h.worker.Next(ctx); err != nil {
			t.Fatal(err)
		}
	}
	task := h.json(200, "GET", "/tasks/"+run, "ann", "", nil)
	if task["step"] != "novelty" || task["error_code"] != "llm_http_error" {
		t.Fatal(task)
	}
	if _, err = h.DB.Exec(ctx, "UPDATE runs SET available_at=now() WHERE id=$1", run); err != nil {
		t.Fatal(err)
	}
	res := h.finish(run)
	for _, actor := range []string{"ann", "rev"} {
		events := h.json(200, "GET", "/tasks/"+run+"/logs", actor, "", nil)
		payload, err := json.Marshal(events)
		if err != nil || !bytes.Contains(payload, []byte("candidates_compared")) {
			t.Fatalf("expected comparison audit event for %s: %v", actor, err)
		}
		for _, key := range []string{"decisions", "comparisons", "compared", "matches"} {
			if bytes.Contains(payload, []byte(`"`+key+`":`)) {
				t.Fatalf("comparison details %s visible to %s", key, actor)
			}
		}
	}
	manager := h.json(200, "GET", "/tasks/"+run, "mgr", "", nil)
	if res["processing_status"] != "completed" || manager["novelty"].(object)["compared"] != float64(checks.ComparisonBatch+1) || h.fullBatches.Load() != 1 {
		t.Fatal(res, h.fullBatches.Load())
	}
}

func TestConcurrentIdempotency(t *testing.T) {
	h := newIntegration(t)
	input := []byte(`{"title":"Анализ","description":"Разбор смет","department":"Пилот"}`)
	type reply struct {
		code int
		body []byte
	}
	answers := make(chan reply, 8)
	for range cap(answers) {
		go func() {
			req := httptest.NewRequest("POST", "/api/v1/initiatives", bytes.NewReader(input))
			req.SetBasicAuth("ann", "pw")
			req.Header.Set("Idempotency-Key", "concurrent")
			w := httptest.NewRecorder()
			h.http.ServeHTTP(w, req)
			answers <- reply{w.Code, w.Body.Bytes()}
		}()
	}
	var id string
	for range cap(answers) {
		a := <-answers
		var r struct{ ID string }
		if a.code != 201 || json.Unmarshal(a.body, &r) != nil || r.ID == "" {
			t.Fatalf("%d: %s", a.code, a.body)
		}
		if id != "" && id != r.ID {
			t.Fatal("two initiatives", id, r.ID)
		}
		id = r.ID
	}
	var n int
	if err := h.DB.QueryRow(context.Background(), "SELECT count(*) FROM initiatives").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
