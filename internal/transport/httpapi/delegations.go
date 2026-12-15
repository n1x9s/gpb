package httpapi

import (
	"github.com/n1x9s/gpb/internal/domain"
	"net/http"
	"strings"
)

func (s *Server) listDelegations(w http.ResponseWriter, r *http.Request, u domain.User) error {
	items, err := s.initiatives.Delegations(r.Context(), u)
	return reply(w, http.StatusOK, map[string]any{"items": items}, err)
}
func (s *Server) createDelegation(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in domain.NewDelegation
	if err := body(w, r, &in); err != nil {
		return err
	}
	in.To = strings.TrimSpace(in.To)
	rec, ok := s.users[in.To]
	if !ok {
		return domain.NewError(domain.Unprocessable, "invalid_user", "Укажите существующего пользователя.")
	}
	if in.Role == "validator" && !rec.user.CanReview() {
		return domain.NewError(domain.Unprocessable, "invalid_reviewer", "Заместитель валидатора должен иметь право проверки.")
	}
	out, err := s.initiatives.CreateDelegation(r.Context(), request(r, u, http.StatusCreated), in)
	return reply(w, http.StatusCreated, out, err)
}
func (s *Server) revokeDelegation(w http.ResponseWriter, r *http.Request, u domain.User) error {
	out, err := s.initiatives.RevokeDelegation(r.Context(), request(r, u, http.StatusOK), r.PathValue("id"))
	return reply(w, http.StatusOK, out, err)
}
func (s *Server) observers(w http.ResponseWriter, r *http.Request, u domain.User) error {
	items, err := s.initiatives.Observers(r.Context(), u, r.PathValue("id"))
	return reply(w, http.StatusOK, map[string]any{"items": items}, err)
}
func (s *Server) setObservers(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in domain.ObserverUpdate
	if err := body(w, r, &in); err != nil {
		return err
	}
	for _, id := range in.Items {
		if _, ok := s.users[id]; !ok {
			return domain.NewError(domain.Unprocessable, "invalid_user", "Наблюдатель не найден.")
		}
	}
	out, err := s.initiatives.SetObservers(r.Context(), request(r, u, http.StatusOK), r.PathValue("id"), in)
	return reply(w, http.StatusOK, out, err)
}
