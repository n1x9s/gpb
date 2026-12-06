package registry

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/n1x9s/gpb/internal/checks"
)

func (s *Server) create(w http.ResponseWriter, r *http.Request, u User) error {
	var c checks.Card
	if err := body(w, r, &c); err != nil {
		return err
	}
	if c.ID != "" {
		return fail(400, "invalid_card", "ID присваивает сервис.")
	}
	if c.Stage == "" {
		c.Stage = "idea"
	}
	if err := c.Validate(); err != nil {
		return fail(422, "invalid_card", err.Error())
	}
	if u.Role == "manager" {
		return denied()
	}
	ctx := r.Context()
	return s.mutate(w, r, u, c, func(tx pgx.Tx) (int, any, error) {
		err := tx.QueryRow(ctx, `INSERT INTO initiatives(title,description,department,stage,process,expected_outcome,created_by) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`, c.Title, c.Description, c.Department, c.Stage, c.Process, c.ExpectedOutcome, u.ID).Scan(&c.ID)
		if err != nil {
			return 0, nil, err
		}
		err = event(ctx, tx, c.ID, "", "", u.ID, r.Header.Get("X-Request-ID"), "initiative_created", "Карточка инициативы создана.", nil)
		return 201, map[string]any{"id": c.ID, "revision": 0}, err
	})
}
func (s *Server) edit(w http.ResponseWriter, r *http.Request, u User) error {
	var in struct {
		Title, Description, Department, Stage, Process *string
		ExpectedOutcome                                *string `json:"expected_outcome"`
		Revision                                       *int64  `json:"expected_revision"`
	}
	if err := body(w, r, &in); err != nil {
		return err
	}
	if in.Revision == nil {
		return fail(400, "missing_revision", "Укажите expected_revision из карточки.")
	}
	ctx := r.Context()
	return s.mutate(w, r, u, in, func(tx pgx.Tx) (int, any, error) {
		c, err := lockCard(ctx, tx, r.PathValue("id"))
		if err != nil {
			return 0, nil, err
		}
		if !u.canWrite(c.Owner) {
			return 0, nil, denied()
		}
		if c.Revision != *in.Revision {
			return 0, nil, conflict()
		}
		for _, p := range []struct{ dst, src *string }{{&c.Title, in.Title}, {&c.Description, in.Description}, {&c.Department, in.Department}, {&c.Stage, in.Stage}, {&c.Process, in.Process}, {&c.ExpectedOutcome, in.ExpectedOutcome}} {
			if p.src != nil {
				*p.dst = *p.src
			}
		}
		if err = c.Validate(); err != nil {
			return 0, nil, fail(422, "invalid_card", err.Error())
		}
		_, err = tx.Exec(ctx, `UPDATE initiatives SET title=$2,description=$3,department=$4,stage=$5,process=$6,expected_outcome=$7,revision=revision+1,updated_at=now() WHERE id=$1`, c.ID, c.Title, c.Description, c.Department, c.Stage, c.Process, c.ExpectedOutcome)
		if err != nil {
			return 0, nil, err
		}
		err = event(ctx, tx, c.ID, "", "", u.ID, r.Header.Get("X-Request-ID"), "initiative_updated", "Обновлены поля карточки.", nil)
		return 200, map[string]any{"id": c.ID, "revision": c.Revision + 1}, err
	})
}

const filterSQL = ` WHERE ($1='' OR strpos(lower(title||' '||description||' '||process||' '||expected_outcome),lower($1))>0)
 AND ($2='' OR department=$2) AND ($3='' OR stage=$3) AND ($4='' OR coalesce(validation_status,'not_validated')=$4)
 AND ($5='' OR coalesce(novelty_status,'not_checked')=$5)
 AND ($6::timestamptz IS NULL OR created_at >= $6) AND ($7::timestamptz IS NULL OR created_at < $7)`

func filters(r *http.Request) ([]any, error) {
	q := r.URL.Query()
	params := []any{strings.TrimSpace(q.Get("q")), q.Get("department"), q.Get("stage"), q.Get("validation_status"), q.Get("novelty_status")}
	for _, k := range []string{"from", "to"} {
		var date *time.Time
		if raw := q.Get(k); raw != "" {
			v, e := time.Parse("2006-01-02", raw)
			if e != nil {
				return nil, fail(400, "invalid_date", "Ожидается дата в формате YYYY-MM-DD.")
			}
			if k == "to" {
				v = v.AddDate(0, 0, 1)
			}
			date = &v
		}
		params = append(params, date)
	}
	return params, nil
}
func (s *Server) list(w http.ResponseWriter, r *http.Request, u User) error {
	args, err := filters(r)
	if err != nil {
		return err
	}
	limit, offset, err := pagination(r)
	if err != nil {
		return err
	}
	var result json.RawMessage
	err = s.DB.QueryRow(r.Context(), `WITH selection AS (SELECT * FROM registry_cards`+filterSQL+`), page AS (SELECT * FROM selection ORDER BY created_at DESC,id LIMIT $8 OFFSET $9)
 SELECT jsonb_build_object('total',(SELECT count(*) FROM selection),'items',coalesce((SELECT jsonb_agg(to_jsonb(page) ORDER BY created_at DESC,id) FROM page),'[]'::jsonb))`, append(args, limit, offset)...).Scan(&result)
	if err == nil {
		respond(w, 200, result)
	}
	return err
}
func (s *Server) detail(w http.ResponseWriter, r *http.Request, u User) error {
	var result json.RawMessage
	err := s.DB.QueryRow(r.Context(), `SELECT to_jsonb(c)||jsonb_build_object('novelty',t.novelty,'finance',t.finance,'history_url','/api/v1/initiatives/'||c.id||'/history','versions',coalesce((SELECT jsonb_agg(jsonb_build_object('id',v.id,'version_no',v.version_no,'created_at',v.created_at,'publication_status',v.publication_status) ORDER BY v.created_at DESC) FROM file_versions v WHERE v.initiative_id=c.id AND (v.version_no IS NOT NULL OR c.created_by=$2 OR $3)),'[]'::jsonb))
 FROM registry_cards c LEFT JOIN runs t ON t.id=c.current_task_id WHERE c.id=$1`, r.PathValue("id"), u.ID, u.Role == "admin" || u.Role == "reviewer").Scan(&result)
	if err == nil {
		respond(w, 200, result)
	}
	return err
}
func (s *Server) history(w http.ResponseWriter, r *http.Request, u User) error {
	limit, offset, err := pagination(r)
	if err != nil {
		return err
	}
	var out json.RawMessage
	err = s.DB.QueryRow(r.Context(), `SELECT coalesce((SELECT jsonb_agg(x.entry ORDER BY x.at DESC,x.id) FROM
 (SELECT v.created_at AS at,v.id, jsonb_build_object('version_id',v.id,'version_no',v.version_no,'filename',v.filename,'sha256',v.sha256,'publication_status',v.publication_status,'uploaded_at',v.created_at,
 'tasks',coalesce((SELECT jsonb_agg(jsonb_build_object('task_id',t.id,'status',t.status,'step',t.step,'novelty',t.novelty,'finance',t.finance,'block_reason',t.block_reason,'error_code',t.error_code,'created_at',t.created_at) ORDER BY t.created_at DESC) FROM runs t WHERE t.version_id=v.id),'[]'::jsonb),
 'reviews',coalesce((SELECT jsonb_agg(to_jsonb(rev) ORDER BY rev.revision) FROM reviews rev WHERE rev.version_id=v.id),'[]'::jsonb)) AS entry
 FROM file_versions v WHERE v.initiative_id=i.id AND (v.version_no IS NOT NULL OR i.created_by=$2 OR $3) ORDER BY v.created_at DESC,v.id LIMIT $4 OFFSET $5) x),'[]'::jsonb) FROM initiatives i WHERE i.id=$1`, r.PathValue("id"), u.ID, u.Role == "reviewer" || u.Role == "admin", limit, offset).Scan(&out)
	if err == nil {
		respond(w, 200, map[string]any{"versions": out})
	}
	return err
}
func (s *Server) analytics(w http.ResponseWriter, r *http.Request, u User) error {
	args, err := filters(r)
	if err != nil {
		return err
	}
	var out json.RawMessage
	err = s.DB.QueryRow(r.Context(), `WITH registry AS (SELECT * FROM registry_cards`+filterSQL+`),
 facets AS (SELECT coalesce(validation_status,'not_validated') AS status,department,stage,count(*) AS initiatives FROM registry GROUP BY 1,2,3),
 amounts AS (SELECT coalesce(validation_status,'not_validated') AS status,department,amount->>'kind' AS kind,amount->>'period' AS period,count(*) AS initiatives,sum((amount->>'kopecks')::numeric) AS total_kopecks FROM registry WHERE amount->>'kopecks' IS NOT NULL GROUP BY 1,2,3,4),
 months AS (SELECT to_char(created_at AT TIME ZONE 'UTC','YYYY-MM') AS month,count(*) AS initiatives FROM registry GROUP BY 1)
 SELECT jsonb_build_object('total',(SELECT count(*) FROM registry),'counts',coalesce((SELECT jsonb_agg(to_jsonb(f) ORDER BY status,department,stage) FROM facets f),'[]'::jsonb),'effects',coalesce((SELECT jsonb_agg(to_jsonb(a) ORDER BY status,department,kind,period) FROM amounts a),'[]'::jsonb),'without_amount',(SELECT count(*) FROM registry WHERE amount->>'kopecks' IS NULL),'monthly',coalesce((SELECT jsonb_agg(to_jsonb(m) ORDER BY month) FROM months m),'[]'::jsonb))`, args...).Scan(&out)
	if err == nil {
		respond(w, 200, out)
	}
	return err
}
