package httpapi

import (
	"net/http"
	"strings"

	"github.com/n1x9s/gpb/internal/domain"
)

func (s *Server) transferRole(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var in domain.RoleTransferInput
	if err := body(w, r, &in); err != nil {
		return err
	}
	in.TargetID = strings.TrimSpace(in.TargetID)
	if in.Role == "validator" {
		if err := s.validateReviewer(in.TargetID); err != nil {
			return err
		}
	}
	if in.Role == "executor" {
		if err := s.validateExecutor(in.TargetID); err != nil {
			return err
		}
	}
	out, err := s.initiatives.TransferRole(r.Context(), request(r, u, http.StatusOK), r.PathValue("id"), in)
	return reply(w, http.StatusOK, out, err)
}

func (s *Server) roleTransfers(w http.ResponseWriter, r *http.Request, u domain.User) error {
	page, err := pagination(r.URL.Query())
	if err != nil {
		return err
	}
	items, err := s.initiatives.RoleTransfers(r.Context(), u, r.PathValue("id"), page)
	return reply(w, http.StatusOK, map[string]any{"items": items}, err)
}
