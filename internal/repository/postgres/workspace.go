package postgres

import (
	"context"
	"github.com/n1x9s/gpb/internal/domain"
)

func (s *Store) Directions(ctx context.Context, u domain.User) (domain.Directory, error) {
	var d domain.Directory
	err := s.pool.QueryRow(ctx, `WITH rights AS (SELECT $1::boolean OR gpb_manages($2,'') AS full_access)
 SELECT jsonb_build_object('can_create',full_access,'items',coalesce((
 SELECT jsonb_agg(to_jsonb(d)||jsonb_build_object('can_edit',full_access OR gpb_manages($2,name),'can_assign',full_access) ORDER BY name)
 FROM directions d),'[]'::jsonb)) FROM rights`, u.WorkspaceAdmin, u.ID).Scan(&d)
	return d, err
}

func (q *transaction) SaveDirection(ctx context.Context, u domain.User, in domain.DirectionInput, create bool) (domain.Direction, error) {
	var d domain.Direction
	var admin bool
	if err := q.tx.QueryRow(ctx, `SELECT $1::boolean OR gpb_manages($2,'')`, u.WorkspaceAdmin, u.ID).Scan(&admin); err != nil {
		return d, err
	}
	d.CanAssign = admin
	d.CanEdit = true
	if create {
		if !admin {
			return d, domain.ErrForbidden
		}
		err := q.tx.QueryRow(ctx, `INSERT INTO directions (name,code,lead,active) VALUES ($1,$2,$3,$4)
   ON CONFLICT DO NOTHING RETURNING name,code,lead,active,revision`, in.Name, in.Code, in.Lead, *in.Active).Scan(&d.Name, &d.Code, &d.Lead, &d.Active, &d.Revision)
		if translate(err) == domain.ErrNotFound {
			return d, domain.NewError(domain.Conflict, "direction_exists", "Название или код уже заняты.")
		}
		return d, err
	}
	if err := q.tx.QueryRow(ctx, `SELECT name,code,lead,active,revision FROM directions WHERE code=$1 FOR UPDATE`, in.Code).Scan(&d.Name, &d.Code, &d.Lead, &d.Active, &d.Revision); err != nil {
		return d, translate(err)
	}
	if !admin {
		var manages bool
		if err := q.tx.QueryRow(ctx, "SELECT gpb_manages($1,$2)", u.ID, d.Name).Scan(&manages); err != nil {
			return d, err
		}
		if !manages || in.Lead != d.Lead {
			return d, domain.ErrForbidden
		}
	}
	if d.Revision != *in.Revision {
		return d, domain.ErrRevision
	}
	d.Lead = in.Lead
	d.Active = *in.Active
	err := q.tx.QueryRow(ctx, `UPDATE directions SET lead=$2,active=$3,revision=revision+1 WHERE code=$1 RETURNING revision`, d.Code, d.Lead, d.Active).Scan(&d.Revision)
	return d, err
}

func (s *Store) FinancialPlan(ctx context.Context, id string, u domain.User) (domain.PlanView, error) {
	var v domain.PlanView
	err := s.pool.QueryRow(ctx, `
 SELECT jsonb_build_object(
 'can_edit',coalesce(a.status='manual_reviewed',false) AND i.created_by<>$2 AND $3 AND gpb_can_review($2,i.reviewer_id,i.department) AND a.imported->0 IS NULL AND a.estimates->0 IS NULL,
 'plan',p.payload,
 'period',(SELECT jsonb_build_object('measurement',y.measurement,'confirmed',y.effect_year,'kind',y.effect_kind,
 'suggested_kind',CASE WHEN r.finance#>>'{amount,period}'='annual' THEN r.finance#>>'{amount,kind}' END,
 'can_edit',i.created_by=$2 AND (
 (SELECT decision FROM reviews WHERE run_id=y.run_id ORDER BY revision DESC LIMIT 1) IS DISTINCT FROM 'approved'),
 'excel',(SELECT cell->>'value' FROM jsonb_array_elements(v.workbook->'cells') cell WHERE cell->>'sheet'='Расчёт' AND cell->>'cell'='F3' LIMIT 1),
 'model',(SELECT string_agg(ch->>'explanation',' ') FROM jsonb_array_elements(nullif(r.finance->'checks','null')) ch WHERE ch->>'rule'='period_units' AND ch->>'verified_by'='model'))
 FROM pending_effect_year y JOIN runs r ON r.id=y.run_id JOIN file_versions v ON v.id=r.version_id WHERE y.id=i.id),
 'estimates',CASE WHEN jsonb_typeof(a.estimates)='array' THEN a.estimates ELSE '[]'::jsonb END,
 'imported',CASE WHEN jsonb_typeof(a.imported)='array' THEN a.imported ELSE '[]'::jsonb END,
 'history',coalesce((SELECT jsonb_agg(f.payload || jsonb_build_object('actor',f.actor,'revision',f.revision,'version_no',v.version_no) ORDER BY f.revision DESC)
 FROM financial_plans f JOIN runs r ON r.id=f.run_id JOIN file_versions v ON v.id=r.version_id WHERE r.initiative_id=i.id),'[]'::jsonb))
 FROM initiatives i LEFT JOIN workbook_financial_rows a ON a.id=i.id LEFT JOIN current_financial_plans p ON p.id=i.id
 WHERE i.id=$1 AND ($4 OR i.created_by=$2 OR ($3 AND gpb_can_review($2,i.reviewer_id,i.department)))`, id, u.ID, u.CanReview(), u.CanViewAll()).Scan(&v)
	suggestPeriod(v.Period)
	return v, translate(err)
}

func (q *transaction) SavePlan(ctx context.Context, u domain.User, c domain.Initiative, p domain.Plan) error {
	var allowed, approved, imported bool
	if err := q.tx.QueryRow(ctx, `SELECT gpb_can_review($1,$2,$3),EXISTS(SELECT 1 FROM approved_manual_runs WHERE id=$4 AND run_id=$5),EXISTS(SELECT 1 FROM runs WHERE id=$5 AND (precheck->'imported'->0 IS NOT NULL OR precheck->'estimates'->0 IS NOT NULL))`, u.ID, c.ReviewerID, c.Department, c.ID, p.Task).Scan(&allowed, &approved, &imported); err != nil {
		return err
	}
	if !allowed {
		return domain.ErrForbidden
	}
	if !approved {
		return domain.NewError(domain.Conflict, "approval_required", "Требуется ручное одобрение актуальной версии.")
	}
	if imported {
		return domain.NewError(domain.Conflict, "imported_financials_present", "Данные уже извлечены из расчёта; ручной план недоступен.")
	}
	if _, err := q.tx.Exec(ctx, `INSERT INTO financial_plans(run_id,revision,actor,payload) VALUES ($1,$2,$3,$4)`, p.Task, c.Revision+1, u.ID, p); err != nil {
		return err
	}
	_, err := q.tx.Exec(ctx, `UPDATE initiatives SET revision=revision+1,updated_at=now() WHERE id=$1`, c.ID)
	return err
}
