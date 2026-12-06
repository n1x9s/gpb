package httpapi

import (
	"net/http"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/service"
)

func (s *Server) rerun(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in service.Rerun
	if r.ContentLength != 0 {
		if err := body(w, r, &in); err != nil {
			return err
		}
	}
	result, err := s.tasks.Rerun(r.Context(), request(r, u, http.StatusAccepted), r.PathValue("id"), in)
	return reply(w, http.StatusAccepted, result, err)
}

func (s *Server) task(w http.ResponseWriter, r *http.Request, u domain.User) error {
	result, err := s.tasks.Get(r.Context(), u, r.PathValue("id"), false)
	return reply(w, http.StatusOK, result, err)
}

func (s *Server) result(w http.ResponseWriter, r *http.Request, u domain.User) error {
	result, err := s.tasks.Get(r.Context(), u, r.PathValue("id"), true)
	return reply(w, http.StatusOK, result, err)
}

func (s *Server) retry(w http.ResponseWriter, r *http.Request, u domain.User) error {
	result, err := s.tasks.Retry(r.Context(), request(r, u, http.StatusAccepted), r.PathValue("id"))
	return reply(w, http.StatusAccepted, result, err)
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request, u domain.User) error {
	events, err := s.tasks.Logs(r.Context(), u, r.PathValue("id"))
	return reply(w, http.StatusOK, map[string]any{"events": events}, err)
}

func (s *Server) review(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in domain.Review
	if err := body(w, r, &in); err != nil {
		return err
	}
	result, err := s.tasks.Review(r.Context(), request(r, u, http.StatusCreated), r.PathValue("id"), in)
	return reply(w, http.StatusCreated, result, err)
}
