package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/n1x9s/gpb/api"
	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/service"
)

type Server struct {
	initiatives service.Initiatives
	files       service.Files
	tasks       service.Tasks
	ping        func(context.Context) error
	users       map[string]login
}

func New(initiatives service.Initiatives, files service.Files, tasks service.Tasks, ping func(context.Context) error, accounts string) (*Server, error) {
	users, err := parseAccounts(accounts)
	if err != nil {
		return nil, err
	}
	return &Server{initiatives, files, tasks, ping, users}, nil
}

type route func(http.ResponseWriter, *http.Request, domain.User) error

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if s.ping(ctx) != nil {
			respond(w, 503, map[string]string{"status": "unavailable"})
			return
		}
		respond(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(api.Spec)
	})
	bind := func(pattern string, h route) { mux.HandleFunc(pattern, s.authenticated(h)) }
	bind("GET /api/v1/me", func(w http.ResponseWriter, r *http.Request, u domain.User) error { respond(w, 200, u); return nil })
	bind("POST /api/v1/initiatives", s.create)
	bind("GET /api/v1/initiatives", s.list)
	bind("GET /api/v1/initiatives/{id}", s.detail)
	bind("PATCH /api/v1/initiatives/{id}", s.edit)
	bind("POST /api/v1/initiatives/{id}/uploads", s.upload)
	bind("GET /api/v1/initiatives/{id}/history", s.history)
	bind("GET /api/v1/file-versions/{id}", s.version)
	bind("GET /api/v1/file-versions/{id}/download", s.download)
	bind("POST /api/v1/file-versions/{id}/tasks", s.rerun)
	bind("POST /api/v1/file-versions/{id}/precheck-runs", s.startPrecheck)
	bind("GET /api/v1/tasks/{id}", s.task)
	bind("GET /api/v1/tasks/{id}/result", s.result)
	bind("GET /api/v1/tasks/{id}/precheck", s.precheckTask)
	bind("GET /api/v1/tasks/{id}/logs", s.logs)
	bind("POST /api/v1/tasks/{id}/retry", s.retry)
	bind("POST /api/v1/initiatives/{id}/reviews", s.review)
	bind("GET /api/v1/analytics", s.analytics)
	return mux
}

func request(r *http.Request, u domain.User, code int) domain.Request {
	return domain.Request{User: u, RequestID: r.Header.Get("X-Request-ID"), Key: r.Header.Get("Idempotency-Key"), Operation: r.Method + " " + r.URL.Path, ResponseCode: code}
}
