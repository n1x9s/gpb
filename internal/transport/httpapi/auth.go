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
	user domain.User
	hash [32]byte
}

func parseAccounts(accounts string) (map[string]login, error) {
	users := map[string]login{}
	for _, a := range strings.Split(accounts, ",") {
		parts := strings.SplitN(a, ":", 3)
		if len(parts) != 3 || parts[0] == "" || parts[2] == "" {
			return nil, fmt.Errorf("APP_USERS: ожидается логин:роль:пароль")
		}
		role := domain.Role(parts[1])
		switch role {
		case domain.Author, domain.Reviewer, domain.Manager, domain.Admin:
		default:
			return nil, fmt.Errorf("неизвестная роль APP_USERS")
		}
		if _, ok := users[parts[0]]; ok {
			return nil, fmt.Errorf("повтор логина APP_USERS")
		}
		users[parts[0]] = login{domain.User{ID: parts[0], Role: role}, sha256.Sum256([]byte(parts[2]))}
	}
	return users, nil
}

func (s *Server) authenticated(h route) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 128 {
			id = domain.NewID()
		}
		w.Header().Set("X-Request-ID", id)
		r.Header.Set("X-Request-ID", id)
		name, password, _ := r.BasicAuth()
		record, ok := s.users[name]
		hash := sha256.Sum256([]byte(password))
		if subtle.ConstantTimeCompare(record.hash[:], hash[:]) != 1 || !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="gpb-registry", charset="UTF-8"`)
			writeErr(w, domain.NewError(domain.Unauthorized, "unauthorized", "Введите учётные данные."), id)
			return
		}
		if v := r.PathValue("id"); v != "" && !domain.ValidID(v) {
			writeErr(w, domain.ErrNotFound, id)
			return
		}
		if len(r.Header.Get("Idempotency-Key")) > 160 {
			writeErr(w, domain.NewError(domain.Invalid, "invalid_key", "Слишком длинный Idempotency-Key."), id)
			return
		}
		if err := h(w, r, record.user); err != nil {
			writeErr(w, err, id)
		}
	}
}
