package integration_test

import (
	"context"
	"testing"
)

func TestInitiativeMessagesRealDatabaseAndHTTP(t *testing.T) {
	h := newIntegration(t)
	id := h.create("Обсуждение")
	path := "/initiatives/" + id + "/messages"
	payload := object{"version_id": "", "text": "Проверьте данные"}
	first := h.json(201, "POST", path, "ann", "message-key", payload)
	if first["author_id"] != "ann" || first["version_id"] != "" {
		t.Fatal(first)
	}
	repeated := h.json(201, "POST", path, "ann", "message-key", payload)
	if first["id"] != repeated["id"] {
		t.Fatal("same intent created duplicate", first, repeated)
	}
	h.json(409, "POST", path, "ann", "message-key", object{"version_id": "", "text": "Другое"})
	h.json(400, "POST", path, "ann", "", object{"version_id": "", "text": "Текст", "author_id": "rev"})
	h.json(422, "POST", path, "ann", "", object{"version_id": "", "text": "   "})
	visible := h.json(200, "GET", path, "rev", "", nil)
	if len(visible["items"].([]any)) != 1 {
		t.Fatal(visible)
	}
	up := h.upload(202, id, "verified.xlsx", "")
	if worked, err := h.worker.Next(context.Background()); !worked || err != nil {
		t.Fatalf("publish: %v %v", worked, err)
	}
	h.json(409, "POST", path, "ann", "", object{"version_id": "", "text": "Старая версия"})
	current := h.json(201, "POST", path, "rev", "", object{"version_id": up["version_id"], "text": "Валидатор ответил"})
	if current["author_id"] != "rev" || current["version_id"] != up["version_id"] {
		t.Fatal(current)
	}
	listed := h.json(200, "GET", path+"?limit=1&offset=0", "ann", "", nil)
	rows := listed["items"].([]any)
	if len(rows) != 1 || rows[0].(object)["id"] != current["id"] {
		t.Fatal(listed)
	}
}
