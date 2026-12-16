package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

const maxPrecheckContext = 240 << 10

var moneyCellCoordinate = regexp.MustCompile(`^\$?[A-Za-z]{1,3}\$?[1-9][0-9]{0,6}$`)

type PrecheckRun struct {
	ExpectedRevision *int64          `json:"expected_revision"`
	PreviousTaskID   string          `json:"previous_task_id"`
	Context          json.RawMessage `json:"context"`
}

func (s Tasks) Precheck(ctx context.Context, u domain.User, id string) (json.RawMessage, error) {
	v, err := s.Repo.Precheck(ctx, id)
	if err != nil {
		return nil, err
	}
	a, err := s.Repo.Access(ctx, v.Initiative, u)
	if err != nil {
		return nil, err
	}
	if !a.Sensitive(u) {
		return nil, domain.ErrForbidden
	}
	var outer map[string]json.RawMessage
	if json.Unmarshal(v.Data, &outer) != nil || outer == nil {
		return nil, domain.NewError(domain.Unavailable, "invalid_precheck_result", "Результат предварительной проверки недоступен.")
	}
	var status string
	if json.Unmarshal(outer["status"], &status) != nil || status != "needs_clarification" {
		delete(outer, "discovery")
	}
	// Only the initiative owner is prompted for missing financial inputs.
	if u.ID != v.Owner {
		view := outer
		if view != nil {
			delete(view, "discovery")
			// Legacy/client context is not a second channel for the private discovery payload.
			var contextFields map[string]json.RawMessage
			if json.Unmarshal(view["context"], &contextFields) == nil && contextFields != nil {
				delete(contextFields, "discovery")
				view["context"], err = json.Marshal(contextFields)
				if err != nil {
					return nil, err
				}
			}
			var questions []json.RawMessage
			if json.Unmarshal(view["questions"], &questions) == nil && len(questions) > 0 {
				kept := questions[:0]
				for _, q := range questions {
					var item struct {
						Code string `json:"code"`
					}
					if json.Unmarshal(q, &item) != nil || !strings.HasPrefix(item.Code, "money_") {
						kept = append(kept, q)
					}
				}
				if len(kept) != len(questions) {
					view["questions"], err = json.Marshal(kept)
					if err != nil {
						return nil, err
					}
				}
			}
			return json.Marshal(view)
		}
		return nil, domain.NewError(domain.Unavailable, "invalid_precheck_result", "Результат предварительной проверки недоступен.")
	}
	return json.Marshal(outer)
}

func (s Tasks) StartPrecheck(ctx context.Context, r domain.Request, version string, in PrecheckRun) (domain.Accepted, error) {
	var empty domain.Accepted
	if in.ExpectedRevision == nil {
		return empty, domain.NewError(domain.Invalid, "missing_revision", "Укажите expected_revision из карточки.")
	}
	if !domain.ValidID(in.PreviousTaskID) {
		return empty, domain.NewError(domain.Unprocessable, "invalid_precheck_request", "Укажите previous_task_id предыдущего запуска.")
	}
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.Accepted, error) {
		initiativeID, err := tx.VersionInitiative(ctx, version)
		if err != nil {
			return empty, err
		}
		card, err := tx.LockCard(ctx, initiativeID)
		if err != nil {
			return empty, err
		}
		if !r.User.CanWrite(card.Owner) {
			return empty, domain.ErrForbidden
		}
		if card.Version != version || card.Revision != *in.ExpectedRevision || card.Run != in.PreviousTaskID {
			return empty, domain.ErrRevision
		}
		versionSHA, err := tx.VersionSHA(ctx, version)
		if err != nil {
			return empty, err
		}
		normalized, err := normalizePrecheckContext(in.Context, card.ID, version, versionSHA)
		if err != nil {
			return empty, err
		}
		run, err := tx.NewRun(ctx, card.Card, version, r.User.ID, "precheck")
		if err != nil {
			return empty, err
		}
		contextVersion, err := tx.SavePrecheckContext(ctx, run, normalized, in.PreviousTaskID)
		if err != nil {
			return empty, err
		}
		if err = tx.SetCurrentRun(ctx, initiativeID, run); err != nil {
			return empty, err
		}
		result := domain.Accepted{
			Task: run, Version: version, Initiative: initiativeID, Status: "queued",
			Step: "precheck", URL: "/api/v1/tasks/" + run, ContextVersion: contextVersion,
		}
		return result, audit(ctx, tx, r, initiativeID, version, run, "precheck_requested",
			"Уточнения приняты и новый прогон поставлен в очередь.",
			map[string]string{"context_version": contextVersion, "previous_task_id": in.PreviousTaskID})
	})
}

func normalizePrecheckContext(raw json.RawMessage, initiativeID, versionID, versionSHA string) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Передайте контекст уточнений объектом.")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Передайте контекст уточнений объектом.")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Ожидается один JSON-объект контекста.")
	}
	for _, key := range []string{"task_id", "version_id", "context_version", "expected_initiative_id", "expected_sha256", "discovery"} {
		if _, forbidden := obj[key]; forbidden {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Служебные идентификаторы задаёт сервер.")
		}
	}
	if value, ok := obj["initiative"]; ok && value != nil {
		initiative, ok := value.(map[string]any)
		if !ok {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Инициатива контекста должна быть объектом.")
		}
		if idValue, ok := initiative["initiative_id"]; ok && idValue != nil && idValue != "" {
			id, ok := idValue.(string)
			if !ok {
				return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Идентификатор инициативы в контексте должен быть строкой.")
			}
			if id != initiativeID {
				return nil, domain.NewError(domain.Unprocessable, "identity_mismatch", "Инициатива контекста не совпадает с карточкой.")
			}
		}
	}
	if value, ok := obj["profile"]; ok && value != nil {
		if _, ok := value.(string); !ok {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Профиль расчёта должен быть строкой.")
		}
	}
	if value, ok := obj["areas"]; ok && value != nil {
		if _, ok := value.([]any); !ok {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Области должны быть списком.")
		}
	}
	if value, ok := obj["money_cells"]; ok {
		cells, ok := value.(map[string]any)
		if !ok || cells == nil {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Выбор ячеек должен быть объектом.")
		}
		for key := range cells {
			if key != "sheet" && key != "income" && key != "expense" && key != "confirmed" {
				return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Неизвестное поле выбора ячеек.")
			}
		}
		sheet, ok := cells["sheet"].(string)
		if !ok || strings.TrimSpace(sheet) == "" {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Укажите лист выбранных ячеек.")
		}
		confirmed, ok := cells["confirmed"].(bool)
		if !ok || !confirmed {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Подтвердите выбранные ячейки.")
		}
		count := 0
		for _, key := range []string{"income", "expense"} {
			if raw, exists := cells[key]; exists {
				coordinate, ok := raw.(string)
				if !ok || !moneyCellCoordinate.MatchString(coordinate) {
					return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Укажите непустой адрес ячейки в формате A1.")
				}
				count++
			}
		}
		if count == 0 {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Укажите ячейку дохода или расхода.")
		}
	}
	if value, ok := obj["context_sources"]; ok && value != nil {
		sources, ok := value.(map[string]any)
		if !ok {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Внешние источники должны быть объектом по параметрам.")
		}
		for _, rawItems := range sources {
			items, ok := rawItems.([]any)
			if !ok {
				return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Список внешних источников параметра должен быть массивом.")
			}
			for _, rawItem := range items {
				item, ok := rawItem.(map[string]any)
				if !ok {
					return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Элемент внешнего источника должен быть объектом.")
				}
				id, ok := item["id"].(string)
				if !ok || strings.TrimSpace(id) == "" {
					return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Укажите идентификатор внешнего источника.")
				}
				if _, present := item["context_version"]; present {
					return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Версию контекста задаёт сервер.")
				}
				if resolves, ok := item["resolves"].(map[string]any); ok {
					if err := validateServerBinding(resolves, versionID, versionSHA); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	for _, key := range []string{"methodology", "selection", "irrelevant_features"} {
		if value, ok := obj[key]; ok && value != nil {
			entries, ok := value.(map[string]any)
			if !ok {
				return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Поле "+key+" должно быть объектом.")
			}
			if key == "selection" {
				for _, rawChoice := range entries {
					choice, ok := rawChoice.(map[string]any)
					if !ok {
						return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Выбор источника должен быть объектом.")
					}
					if _, present := choice["context_version"]; present {
						return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Версию контекста задаёт сервер.")
					}
					if err := validateServerBinding(choice, versionID, versionSHA); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if value, ok := obj["gate_mode"]; ok && value != nil {
		mode, ok := value.(string)
		if !ok || (mode != "document_sufficiency" && mode != "methodology_profile") {
			return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Неизвестный режим предварительной проверки.")
		}
	}
	normalized, err := json.Marshal(obj)
	if err != nil {
		return nil, domain.NewError(domain.Unprocessable, "invalid_context", "Некорректный контекст уточнений.")
	}
	if len(normalized) > maxPrecheckContext {
		return nil, domain.NewError(domain.TooLarge, "context_too_large", "Размер контекста превышает допустимый предел.")
	}
	return normalized, nil
}

func validateServerBinding(value map[string]any, versionID, versionSHA string) error {
	if raw, ok := value["version_id"]; ok && raw != nil && raw != "" {
		id, ok := raw.(string)
		if !ok || id != versionID {
			return domain.NewError(domain.Unprocessable, "identity_mismatch", "Привязка к версии файла не совпадает с загруженной версией.")
		}
	}
	if raw, ok := value["source_sha256"]; ok && raw != nil && raw != "" {
		sha, ok := raw.(string)
		if !ok || sha != versionSHA {
			return domain.NewError(domain.Unprocessable, "hash_mismatch", "Хеш файла не совпадает с загруженной версией.")
		}
	}
	return nil
}

func sameCardSnapshot(a, b domain.Card) bool {
	return strings.TrimSpace(a.Title) == strings.TrimSpace(b.Title) &&
		strings.TrimSpace(a.Description) == strings.TrimSpace(b.Description) &&
		strings.TrimSpace(a.Department) == strings.TrimSpace(b.Department) &&
		a.Stage == b.Stage &&
		a.Process == b.Process &&
		a.ExpectedOutcome == b.ExpectedOutcome
}
