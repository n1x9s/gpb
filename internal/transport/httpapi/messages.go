package httpapi

import (
	"github.com/n1x9s/gpb/internal/domain"
	"net/http"
)

func (s *Server) messages(w http.ResponseWriter, r *http.Request, u domain.User) error {
	page, err := pagination(r.URL.Query())
	if err != nil {
		return err
	}
	items, err := s.initiatives.Messages(r.Context(), u, r.PathValue("id"), page)
	return reply(w, http.StatusOK, map[string]any{"items": items}, err)
}
func (s *Server) addMessage(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var input domain.NewMessage
	if err := body(w, r, &input); err != nil {
		return err
	}
	result, err := s.initiatives.AddMessage(r.Context(), request(r, u, http.StatusCreated), r.PathValue("id"), input)
	return reply(w, http.StatusCreated, result, err)
}
