package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	"github.com/n1x9s/gpb/internal/domain"
)

type login struct {
	user          domain.User
	hash          [32]byte
	directoryOnly bool
}

func parseAccounts(accounts string) (map[string]login, error) {
	users := map[string]login{}
	for _, a := range strings.Split(accounts, ",") {
		parts := strings.SplitN(a, ":", 3)
		if len(parts) != 3 || parts[0] == "" || parts[2] == "" {
			return nil, fmt.Errorf("APP_USERS: ожидается логин:роль:пароль")
		}
		workspaceAdmin := parts[1] == "reviewer+workspace"
		role := domain.Role(parts[1])
		if workspaceAdmin {
			role = domain.Reviewer
		}
		switch role {
		case domain.Author, domain.Reviewer, domain.Manager, domain.Admin:
		default:
			return nil, fmt.Errorf("неизвестная роль APP_USERS")
		}
		if _, ok := users[parts[0]]; ok {
			return nil, fmt.Errorf("повтор логина APP_USERS")
		}
		users[parts[0]] = login{user: domain.User{ID: parts[0], Role: role, WorkspaceAdmin: workspaceAdmin || role == domain.Admin}, hash: sha256.Sum256([]byte(parts[2])), directoryOnly: parts[2] == "!"}
	}
	return users, nil
}

// A password field of "!" reserves a directory entry without enabling login.
func (s *Server) credentials(r *http.Request) (domain.User, bool) {
	name, password, basic := r.BasicAuth()
	record, ok := s.users[name]
	hash := sha256.Sum256([]byte(password))
	return record.user, subtle.ConstantTimeCompare(record.hash[:], hash[:]) == 1 && basic && ok && !record.directoryOnly
}

func (s *Server) authenticated(h route) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 128 {
			id = domain.NewID()
		}
		w.Header().Set("X-Request-ID", id)
		r.Header.Set("X-Request-ID", id)
		user, sessionOK := s.sessionUser(r)
		if sessionOK && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !s.validCSRF(r) || !sameOrigin(r) {
				writeErr(w, domain.NewError(domain.Forbidden, "csrf_invalid", "Не удалось подтвердить запрос."), id)
				return
			}
		}
		if !sessionOK {
			var ok bool
			user, ok = s.credentials(r)
			if !ok {
				w.Header().Set("WWW-Authenticate", `Basic realm="gpb-registry", charset="UTF-8"`)
				writeErr(w, domain.NewError(domain.Unauthorized, "unauthorized", "Введите учётные данные."), id)
				return
			}
		}
		if v := r.PathValue("id"); v != "" && !domain.ValidID(v) {
			writeErr(w, domain.ErrNotFound, id)
			return
		}
		if len(r.Header.Get("Idempotency-Key")) > 160 {
			writeErr(w, domain.NewError(domain.Invalid, "invalid_key", "Слишком длинный Idempotency-Key."), id)
			return
		}
		if err := h(w, r, user); err != nil {
			writeErr(w, err, id)
			return
		}
		if r.Method != http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/initiatives") {
			s.live.changed(r.PathValue("id"), strings.HasSuffix(r.URL.Path, "/messages"))
		}
	}
}
