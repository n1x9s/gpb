package service

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

var directionCode = regexp.MustCompile("^[A-Za-z0-9_-]{1,48}$")

func (s Initiatives) SaveDirection(ctx context.Context, r domain.Request, in domain.DirectionInput, create bool) (domain.Direction, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Active == nil || !directionCode.MatchString(in.Code) || in.Lead == "" ||
		(create && (in.Name == "" || strings.EqualFold(in.Name, "workspace") || utf8.RuneCountInString(in.Name) > 160 || in.Revision != nil)) ||
		(!create && (in.Name != "" || in.Revision == nil)) {
		return domain.Direction{}, domain.NewError(domain.Unprocessable, "invalid_direction", "Проверьте название, код, руководителя, статус и ревизию направления.")
	}
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.Direction, error) {
		d, err := tx.SaveDirection(ctx, r.User, in, create)
		if err != nil {
			return d, err
		}
		return d, audit(ctx, tx, r, "", "", "", "direction_saved", "Сохранено направление.", d)
	})
}

func validPlan(in domain.PlanInput) bool {
	if in.Revision == nil || !domain.ValidID(in.Task) || in.Team == "" || in.Source == "" || utf8.RuneCountInString(in.Team) > 160 || utf8.RuneCountInString(in.Source) > 1000 ||
		in.LaunchYear < 1900 || in.LaunchYear > 2200 || in.EffectYear < 1900 || in.EffectYear > 2200 || len(in.Quarters) < 1 || len(in.Quarters) > 4 {
		return false
	}
	seen := [5]bool{}
	for _, q := range in.Quarters {
		if q.Quarter < 1 || q.Quarter > 4 || seen[q.Quarter] {
			return false
		}
		seen[q.Quarter] = true
		for _, n := range []*int64{q.Income, q.Payroll, q.Infrastructure, q.Equipment, q.Hiring} {
			if n == nil || *n < 0 || *n > 9007199254740991 {
				return false
			}
		}
	}
	return true
}
func (s Initiatives) SavePlan(ctx context.Context, r domain.Request, id string, in domain.PlanInput) (domain.EditResult, error) {
	var empty domain.EditResult
	in.Team = strings.TrimSpace(in.Team)
	in.Source = strings.TrimSpace(in.Source)
	if !validPlan(in) {
		return empty, domain.NewError(domain.Unprocessable, "invalid_plan", "Укажите источник, команду, годы, неповторяющиеся кварталы и все суммы в целых копейках.")
	}
	if !r.User.CanReview() {
		return empty, domain.ErrForbidden
	}
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.EditResult, error) {
		c, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		access, err := tx.Access(ctx, id, r.User)
		if err != nil {
			return empty, err
		}
		if c.Owner == r.User.ID || !access.CanReview {
			return empty, domain.ErrForbidden
		}
		if c.Revision != *in.Revision || c.Run != in.Task {
			return empty, domain.ErrRevision
		}
		if err = tx.SavePlan(ctx, r.User, c, in.Plan); err != nil {
			return empty, err
		}
		return domain.EditResult{ID: id, Revision: c.Revision + 1}, audit(ctx, tx, r, id, c.Version, c.Run, "financial_plan_saved", "Валидатор сохранил показатели для аналитики.", map[string]int64{"revision": c.Revision + 1})
	})
}

func (s Initiatives) SavePeriod(ctx context.Context, r domain.Request, id string, in domain.PeriodInput) (domain.EditResult, error) {
	var empty domain.EditResult
	if in.Kind != "forecast" && in.Kind != "actual" {
		return empty, domain.NewError(domain.Unprocessable, "invalid_effect_kind", "Выберите прогноз или факт.")
	}
	if in.Kind == "actual" {
		m := in.Measurement
		if m == nil || m.Kopecks == nil || *m.Kopecks > 9007199254740991 || *m.Kopecks < -9007199254740991 {
			return empty, domain.NewError(domain.Unprocessable, "measurement_required", "Для факта нужны источник, сумма и описание замера.")
		}
		m.Source = strings.TrimSpace(m.Source)
		m.Details = strings.TrimSpace(m.Details)
		if m.Source == "" || m.Details == "" || utf8.RuneCountInString(m.Source) > 500 || utf8.RuneCountInString(m.Details) > 2000 || strings.ContainsRune(m.Source+m.Details, 0) {
			return empty, domain.NewError(domain.Unprocessable, "invalid_measurement", "Укажите источник и описание замера.")
		}
	} else if in.Measurement != nil {
		return empty, domain.NewError(domain.Unprocessable, "unexpected_measurement", "Замер можно указать только для факта.")
	}
	if in.Revision == nil || !domain.ValidID(in.Task) || in.Year < 1900 || in.Year > 2200 {
		return empty, domain.NewError(domain.Unprocessable, "invalid_period", "Укажите год эффекта от 1900 до 2200.")
	}
	return command(ctx, s.Repo, r, in, func(tx postgres.Tx) (domain.EditResult, error) {
		c, err := tx.LockCard(ctx, id)
		if err != nil {
			return empty, err
		}
		if c.Owner != r.User.ID {
			return empty, domain.ErrForbidden
		}
		if c.Revision != *in.Revision || c.Run != in.Task {
			return empty, domain.ErrRevision
		}
		if err = tx.SavePeriod(ctx, r.User, c, in); err != nil {
			return empty, err
		}
		return domain.EditResult{ID: id, Revision: c.Revision + 1}, audit(ctx, tx, r, id, c.Version, c.Run, "effect_period_confirmed", "Автор подтвердил год и тип эффекта.", map[string]any{"kind": in.Kind, "revision": c.Revision + 1, "effect_year": int64(in.Year)})
	})
}
