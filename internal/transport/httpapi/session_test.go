package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/n1x9s/gpb/internal/service"
)

func TestSessionLifecycleAndCSRF(t *testing.T) {
	s, err := New(service.Initiatives{}, service.Files{}, service.Tasks{}, nil, "alex:reviewer:demo-password")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	call := func(method, path string, cookie *http.Cookie, csrf, origin string, basic bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://test.local"+path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if basic {
			r.SetBasicAuth("alex", "demo-password")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call("GET", "/api/v1/session", nil, "", "", false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "/api/v1/session", nil, "", "https://evil.example", true); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := call("POST", "/api/v1/session", nil, "", "http://test.local", true)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api/v1" || cookie.MaxAge != int(sessionTTL.Seconds()) {
		t.Fatal(cookie)
	}
	var response struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.CSRF == "" {
		t.Fatal(err, w.Body.String())
	}
	if w = call("GET", "/api/v1/session", cookie, "", "", false); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w = call("GET", "/api/v1/me", cookie, "", "", false); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w = call("DELETE", "/api/v1/session", cookie, "", "http://test.local", false); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w = call("DELETE", "/api/v1/session", cookie, response.CSRF, "http://evil.example", false); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w = call("DELETE", "/api/v1/session", cookie, response.CSRF, "http://test.local", false); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w = call("GET", "/api/v1/session", cookie, "", "", false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w = call("GET", "/api/v1/me", nil, "", "", true); w.Code != 200 {
		t.Fatal("Basic compatibility", w.Code)
	}
	w = call("POST", "/api/v1/session", nil, "", "http://test.local", true)
	cookie = w.Result().Cookies()[0]
	s.sessionMu.Lock()
	value := s.sessions[cookie.Value]
	value.expires = time.Now().Add(-time.Second)
	s.sessions[cookie.Value] = value
	s.sessionMu.Unlock()
	if w = call("GET", "/api/v1/session", cookie, "", "", false); w.Code != 401 {
		t.Fatal("expired", w.Code)
	}
}

func TestDirectoryOnlyCannotAuthenticate(t *testing.T) {
	s, err := New(service.Initiatives{}, service.Files{}, service.Tasks{}, nil, "demo:reviewer:test,anna:reviewer:!")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, endpoint := range []struct{ method, path string }{{"POST", "/api/v1/session"}, {"GET", "/api/v1/me"}, {"GET", "/api/v1/validators"}} {
		req := httptest.NewRequest(endpoint.method, endpoint.path, nil)
		req.SetBasicAuth("anna", "!")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
			t.Fatalf("%s returned %d", endpoint.path, w.Code)
		}
	}
	req := httptest.NewRequest("GET", "/api/v1/validators", nil)
	req.SetBasicAuth("demo", "test")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var response struct{ Items []struct{ ID string } }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Items) != 2 || response.Items[0].ID != "anna" {
		t.Fatal(w.Body.String())
	}
}
