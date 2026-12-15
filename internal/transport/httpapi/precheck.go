package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/service"
)

func (s *Server) precheckTask(w http.ResponseWriter, r *http.Request, u domain.User) error {
	result, err := s.tasks.Precheck(r.Context(), u, r.PathValue("id"))
	return reply(w, http.StatusOK, result, err)
}

func (s *Server) startPrecheck(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in service.PrecheckRun
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, (256<<10)+8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return domain.NewError(domain.TooLarge, "context_too_large", "Размер контекста превышает допустимый предел.")
		}
		return domain.NewError(domain.Invalid, "invalid_json", "Проверьте поля и формат JSON.")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return domain.NewError(domain.Invalid, "invalid_json", "Ожидается один JSON-объект.")
	}
	result, err := s.tasks.StartPrecheck(r.Context(), request(r, u, http.StatusAccepted), r.PathValue("id"), in)
	return reply(w, http.StatusAccepted, result, err)
}
