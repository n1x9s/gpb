package httpapi

import (
	"context"
	"net/http"
	"sort"
	"sync"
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
	live        subscriptions
	sessionMu   sync.Mutex
	sessions    map[string]session
}

func New(initiatives service.Initiatives, files service.Files, tasks service.Tasks, ping func(context.Context) error, accounts string) (*Server, error) {
	users, err := parseAccounts(accounts)
	if err != nil {
		return nil, err
	}
	return &Server{initiatives: initiatives, files: files, tasks: tasks, ping: ping, users: users, sessions: make(map[string]session)}, nil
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
	mux.HandleFunc("POST /api/v1/session", s.createSession)
	mux.HandleFunc("GET /api/v1/session", s.getSession)
	bind("DELETE /api/v1/session", s.deleteSession)
	bind("GET /api/v1/events", s.events)
	bind("GET /api/v1/initiatives/{id}/events", s.events)
	bind("GET /api/v1/me", func(w http.ResponseWriter, r *http.Request, u domain.User) error { respond(w, 200, u); return nil })
	bind("GET /api/v1/validators", s.validators)
	bind("GET /api/v1/users", s.userList)
	bind("GET /api/v1/delegations", s.listDelegations)
	bind("POST /api/v1/delegations", s.createDelegation)
	bind("DELETE /api/v1/delegations/{id}", s.revokeDelegation)
	bind("POST /api/v1/initiatives", s.create)
	bind("GET /api/v1/initiatives", s.list)
	bind("GET /api/v1/initiatives/{id}", s.detail)
	bind("PATCH /api/v1/initiatives/{id}", s.edit)
	bind("POST /api/v1/initiatives/{id}/uploads", s.upload)
	bind("GET /api/v1/initiatives/{id}/history", s.history)
	bind("GET /api/v1/initiatives/{id}/messages", s.messages)
	bind("POST /api/v1/initiatives/{id}/messages", s.addMessage)
	bind("GET /api/v1/initiatives/{id}/role-transfers", s.roleTransfers)
	bind("POST /api/v1/initiatives/{id}/role-transfers", s.transferRole)
	bind("GET /api/v1/initiatives/{id}/observers", s.observers)
	bind("PUT /api/v1/initiatives/{id}/observers", s.setObservers)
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
	bind("GET /api/v1/directions", s.directions)
	bind("POST /api/v1/directions", s.saveDirection)
	bind("PATCH /api/v1/directions/{code}", s.saveDirection)
	bind("GET /api/v1/initiatives/{id}/financial-plan", s.financialPlan)
	bind("PUT /api/v1/initiatives/{id}/effect-period", s.savePeriod)
	bind("PUT /api/v1/initiatives/{id}/financial-plan", s.savePlan)
	return mux
}

func (s *Server) validators(w http.ResponseWriter, _ *http.Request, _ domain.User) error {
	items := make([]domain.User, 0)
	for _, entry := range s.users {
		if entry.user.CanReview() {
			items = append(items, entry.user)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	respond(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) userList(w http.ResponseWriter, _ *http.Request, _ domain.User) error {
	items := make([]domain.User, 0, len(s.users))
	for _, entry := range s.users {
		items = append(items, entry.user)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	respond(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) validateExecutor(id string) error {
	if id == "" {
		return nil
	}
	if _, ok := s.users[id]; !ok {
		return domain.NewError(domain.Unprocessable, "invalid_executor", "Укажите существующего пользователя.")
	}
	return nil
}

func (s *Server) validateReviewer(id string) error {
	if id == "" {
		return nil
	}
	entry, ok := s.users[id]
	if !ok || !entry.user.CanReview() {
		return domain.NewError(domain.Unprocessable, "invalid_reviewer", "Укажите существующего пользователя с правом проверки.")
	}
	return nil
}

func request(r *http.Request, u domain.User, code int) domain.Request {
	return domain.Request{User: u, RequestID: r.Header.Get("X-Request-ID"), Key: r.Header.Get("Idempotency-Key"), Operation: r.Method + " " + r.URL.Path, ResponseCode: code}
}
