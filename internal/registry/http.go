package registry

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/n1x9s/gpb/api"
)

type login struct {
	User
	Hash [32]byte
}
type Server struct {
	Store
	users map[string]login
}

func NewServer(store Store, accounts string) (*Server, error) {
	s := &Server{store, map[string]login{}}
	for _, a := range strings.Split(accounts, ",") {
		parts := strings.SplitN(a, ":", 3)
		if len(parts) != 3 || parts[0] == "" || parts[2] == "" {
			return nil, fmt.Errorf("APP_USERS: ожидается логин:роль:пароль")
		}
		switch parts[1] {
		case "author", "reviewer", "manager", "admin":
		default:
			return nil, fmt.Errorf("неизвестная роль APP_USERS")
		}
		if _, ok := s.users[parts[0]]; ok {
			return nil, fmt.Errorf("повтор логина APP_USERS")
		}
		s.users[parts[0]] = login{User{parts[0], parts[1]}, sha256.Sum256([]byte(parts[2]))}
	}
	return s, nil
}

type route func(http.ResponseWriter, *http.Request, User) error

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if s.DB.Ping(ctx) != nil {
			respond(w, 503, map[string]string{"status": "unavailable"})
			return
		}
		respond(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(api.Spec)
	})
	bind := func(pattern string, h route) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get("X-Request-ID")
			if id == "" || len(id) > 128 {
				id = uuid()
			}
			w.Header().Set("X-Request-ID", id)
			r.Header.Set("X-Request-ID", id)
			name, pw, _ := r.BasicAuth()
			record, ok := s.users[name]
			hash := sha256.Sum256([]byte(pw))
			if subtle.ConstantTimeCompare(record.Hash[:], hash[:]) != 1 || !ok {
				w.Header().Set("WWW-Authenticate", `Basic realm="gpb-registry", charset="UTF-8"`)
				writeErr(w, fail(401, "unauthorized", "Введите учётные данные."), id)
				return
			}
			if v := r.PathValue("id"); v != "" && !uuidPattern.MatchString(v) {
				writeErr(w, notFound(), id)
				return
			}
			if err := h(w, r, record.User); err != nil {
				writeErr(w, err, id)
			}
		})
	}
	bind("GET /api/v1/me", func(w http.ResponseWriter, r *http.Request, u User) error { respond(w, 200, u); return nil })
	bind("POST /api/v1/initiatives", s.create)
	bind("GET /api/v1/initiatives", s.list)
	bind("GET /api/v1/initiatives/{id}", s.detail)
	bind("PATCH /api/v1/initiatives/{id}", s.edit)
	bind("POST /api/v1/initiatives/{id}/uploads", s.upload)
	bind("GET /api/v1/initiatives/{id}/history", s.history)
	bind("GET /api/v1/file-versions/{id}", s.version)
	bind("GET /api/v1/file-versions/{id}/download", s.download)
	bind("POST /api/v1/file-versions/{id}/tasks", s.rerun)
	bind("GET /api/v1/tasks/{id}", s.task)
	bind("GET /api/v1/tasks/{id}/result", s.result)
	bind("GET /api/v1/tasks/{id}/logs", s.logs)
	bind("POST /api/v1/tasks/{id}/retry", s.retry)
	bind("POST /api/v1/initiatives/{id}/reviews", s.review)
	bind("GET /api/v1/analytics", s.analytics)
	return mux
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, err error, id string) {
	e := &apiError{500, "internal_error", "Внутренняя ошибка сервиса."}
	var pg *pgconn.PgError
	var client *apiError
	switch {
	case errors.As(err, &client):
		e = client
	case errors.Is(err, pgx.ErrNoRows):
		e = &apiError{404, "not_found", "Запись не найдена."}
	case errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01"):
		e = &apiError{409, "concurrent_update", "Параллельное изменение. Повторите запрос."}
	default:
		slog.Error("Ошибка запроса", "request_id", id, "error", err)
	}
	respond(w, e.Status, map[string]string{"code": e.Code, "message": e.Message, "request_id": id})
}
func body(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fail(400, "invalid_json", "Проверьте поля и формат JSON.")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fail(400, "invalid_json", "Ожидается один JSON-объект.")
	}
	return nil
}

type mutation func(pgx.Tx) (int, any, error)

func (s *Server) mutate(w http.ResponseWriter, r *http.Request, u User, fingerprint any, fn mutation) error {
	key := r.Header.Get("Idempotency-Key")
	if len(key) > 160 {
		return fail(400, "invalid_key", "Слишком длинный Idempotency-Key.")
	}
	input, err := json.Marshal(fingerprint)
	if err != nil {
		return err
	}
	hash := digest(input)
	operation := r.Method + " " + r.URL.Path
	var code int
	var data []byte
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if key != "" {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", u.ID+"|"+operation+"|"+key); err != nil {
				return err
			}
			var prev string
			err := tx.QueryRow(ctx, "SELECT request_hash,status,response FROM idempotency_keys WHERE actor=$1 AND operation=$2 AND key=$3", u.ID, operation, key).Scan(&prev, &code, &data)
			if err == nil {
				if prev != hash {
					return fail(409, "idempotency_conflict", "Этот ключ уже использован для другого запроса.")
				}
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		status, result, err := fn(tx)
		if err != nil {
			return err
		}
		code = status
		data, err = json.Marshal(result)
		if err != nil {
			return err
		}
		if key != "" {
			_, err = tx.Exec(ctx, "INSERT INTO idempotency_keys(actor,operation,key,request_hash,status,response) VALUES($1,$2,$3,$4,$5,$6)", u.ID, operation, key, hash, code, json.RawMessage(data))
		}
		return err
	})
	if err != nil {
		return err
	}
	respond(w, code, json.RawMessage(data))
	return nil
}
func pagination(r *http.Request) (int, int, error) {
	q := r.URL.Query()
	limit, offset := 50, 0
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			return 0, 0, fail(400, "invalid_limit", "limit должен быть от 1 до 200.")
		}
	}
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 {
			return 0, 0, fail(400, "invalid_offset", "offset должен быть неотрицательным.")
		}
	}
	return limit, offset, nil
}
