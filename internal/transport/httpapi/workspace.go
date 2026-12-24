package httpapi

import (
	"github.com/n1x9s/gpb/internal/domain"
	"net/http"
)

func (s *Server) directions(w http.ResponseWriter, r *http.Request, u domain.User) error {
	d, err := s.initiatives.Repo.Directions(r.Context(), u)
	return reply(w, 200, d, err)
}
func (s *Server) saveDirection(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in domain.DirectionInput
	if err := body(w, r, &in); err != nil {
		return err
	}
	if err := s.validateExecutor(in.Lead); err != nil {
		return err
	}
	create := r.Method == http.MethodPost
	status := 201
	if !create {
		status = 200
		if in.Code != "" {
			return domain.NewError(domain.Invalid, "immutable_code", "Код направления нельзя менять.")
		}
		in.Code = r.PathValue("code")
	}
	result, err := s.initiatives.SaveDirection(r.Context(), request(r, u, status), in, create)
	return reply(w, status, result, err)
}
func (s *Server) financialPlan(w http.ResponseWriter, r *http.Request, u domain.User) error {
	v, err := s.initiatives.Repo.FinancialPlan(r.Context(), r.PathValue("id"), u)
	return reply(w, 200, v, err)
}
func (s *Server) savePlan(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in domain.PlanInput
	if err := body(w, r, &in); err != nil {
		return err
	}
	result, err := s.initiatives.SavePlan(r.Context(), request(r, u, 200), r.PathValue("id"), in)
	return reply(w, 200, result, err)
}

func (s *Server) savePeriod(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in domain.PeriodInput
	if err := body(w, r, &in); err != nil {
		return err
	}
	result, err := s.initiatives.SavePeriod(r.Context(), request(r, u, 200), r.PathValue("id"), in)
	return reply(w, 200, result, err)
}
