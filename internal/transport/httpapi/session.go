package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/url"
	"time"

	"github.com/n1x9s/gpb/internal/domain"
)

const sessionCookie = "gpb_session"
const sessionTTL = 8 * time.Hour

type session struct {
	user    domain.User
	csrf    string
	expires time.Time
}

func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if raw := r.Header.Get("Origin"); raw != "" {
		u, err := url.Parse(raw)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host == r.Host
	}
	return true
}

func (s *Server) getSessionValue(r *http.Request) (string, session, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || len(cookie.Value) != 43 {
		return "", session{}, false
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	v, ok := s.sessions[cookie.Value]
	if ok && !time.Now().Before(v.expires) {
		delete(s.sessions, cookie.Value)
		ok = false
	}
	return cookie.Value, v, ok
}
func (s *Server) sessionUser(r *http.Request) (domain.User, bool) {
	_, v, ok := s.getSessionValue(r)
	return v.user, ok
}
func (s *Server) validCSRF(r *http.Request) bool {
	_, v, ok := s.getSessionValue(r)
	return ok && subtle.ConstantTimeCompare([]byte(v.csrf), []byte(r.Header.Get("X-CSRF-Token"))) == 1
}
func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !sameOrigin(r) {
		writeErr(w, domain.ErrForbidden, "")
		return
	}
	name, password, _ := r.BasicAuth()
	record, ok := s.users[name]
	hash := sha256.Sum256([]byte(password))
	if !ok || subtle.ConstantTimeCompare(record.hash[:], hash[:]) != 1 {
		writeErr(w, domain.NewError(domain.Unauthorized, "unauthorized", "Введите учётные данные."), "")
		return
	}
	id, err := randomToken()
	if err != nil {
		writeErr(w, domain.NewError(domain.Unavailable, "session_unavailable", "Не удалось создать сессию."), "")
		return
	}
	csrf, err := randomToken()
	if err != nil {
		writeErr(w, domain.NewError(domain.Unavailable, "session_unavailable", "Не удалось создать сессию."), "")
		return
	}
	now := time.Now()
	s.sessionMu.Lock()
	for key, value := range s.sessions {
		if !now.Before(value.expires) {
			delete(s.sessions, key)
		}
	}
	s.sessions[id] = session{user: record.user, csrf: csrf, expires: now.Add(sessionTTL)}
	s.sessionMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: "/api/v1", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	respond(w, http.StatusOK, map[string]any{"user": record.user, "csrf_token": csrf})
}
func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	_, v, ok := s.getSessionValue(r)
	if !ok {
		writeErr(w, domain.NewError(domain.Unauthorized, "unauthorized", "Войдите в систему."), "")
		return
	}
	respond(w, http.StatusOK, map[string]any{"user": v.user, "csrf_token": v.csrf})
}
func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request, _ domain.User) error {
	w.Header().Set("Cache-Control", "no-store")
	id, _, ok := s.getSessionValue(r)
	if !ok {
		return domain.NewError(domain.Unauthorized, "unauthorized", "Сессия отсутствует.")
	}
	s.sessionMu.Lock()
	delete(s.sessions, id)
	s.sessionMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/api/v1", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	respond(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}
