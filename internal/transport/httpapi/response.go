package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/n1x9s/gpb/internal/checks"
	"github.com/n1x9s/gpb/internal/domain"
)

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func reply(w http.ResponseWriter, status int, v any, err error) error {
	if err != nil {
		return err
	}
	respond(w, status, v)
	return nil
}

var httpStatus = map[domain.ErrorKind]int{domain.Invalid: 400, domain.Unauthorized: 401, domain.Forbidden: 403, domain.NotFound: 404, domain.Conflict: 409, domain.TooLarge: 413, domain.Unsupported: 415, domain.Unprocessable: 422, domain.Unavailable: 503}

func writeErr(w http.ResponseWriter, err error, id string) {
	status, code, message := 500, "internal_error", "Внутренняя ошибка сервиса."
	var app *domain.Error
	var file *checks.Problem
	switch {
	case errors.As(err, &app):
		status, code, message = httpStatus[app.Kind], app.Code, app.Message
	case errors.As(err, &file):
		status, code, message = 422, file.Code, file.Message
		switch code {
		case "file_too_large", "workbook_limit":
			status = 413
		case "not_excel":
			status = 415
		case "reader_unavailable":
			status = 503
		}
	default:
		slog.Error("Ошибка запроса", "request_id", id, "error", err)
	}
	respond(w, status, map[string]string{"code": code, "message": message, "request_id": id})
}

func body(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return domain.NewError(domain.Invalid, "invalid_json", "Проверьте поля и формат JSON.")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return domain.NewError(domain.Invalid, "invalid_json", "Ожидается один JSON-объект.")
	}
	return nil
}
