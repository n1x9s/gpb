package postgres

import (
	"context"
	"github.com/n1x9s/gpb/internal/domain"
	"regexp"
	"strconv"
)

var yearText = regexp.MustCompile(`(?:^|[^0-9])((?:19|20|21)[0-9]{2}|2200)(?:$|[^0-9])`)
var annualText = regexp.MustCompile(`(?i)(?:за|на|период|прогноз|эффект)[: ]+([0-9]{4}) +год`)

func suggestPeriod(p *domain.EffectPeriod) {
	if p == nil {
		return
	}
	defer func() { p.Excel = ""; p.Model = "" }()
	for _, src := range []struct{ name, text string }{{"Расчёт!F3", p.Excel}, {"Qwen · проверка периода", p.Model}} {
		matches := yearText.FindAllStringSubmatch(src.text, -1)
		if len(matches) == 0 {
			continue
		}
		m := annualText.FindStringSubmatch(src.text)
		if len(m) == 0 || len(matches) != 1 {
			p.Suggested = 0
			p.Source = ""
			return
		}
		year, _ := strconv.Atoi(m[1])
		if p.Suggested != 0 && p.Suggested != year {
			p.Suggested = 0
			p.Source = ""
			return
		}
		if p.Suggested == 0 {
			p.Suggested = year
			p.Source = src.name
		}
	}
}
func (q *transaction) SavePeriod(ctx context.Context, u domain.User, c domain.Initiative, in domain.PeriodInput) error {
	if in.Kind == "actual" {
		var matches bool
		err := q.tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pending_effect_year WHERE id=$1 AND run_id=$2 AND net_kopecks=$3::bigint)`, c.ID, c.Run, *in.Measurement.Kopecks).Scan(&matches)
		if err != nil {
			return err
		}
		if !matches {
			return domain.NewError(domain.Unprocessable, "measurement_mismatch", "Сумма замера не совпадает с чистым эффектом Excel в рублях. Сверьте данные или загрузите исправленный расчёт.")
		}
	}

	tag, err := q.tx.Exec(ctx, `INSERT INTO effect_periods(run_id,revision,actor,effect_year,effect_kind,measurement)
 SELECT run_id,$3,$4,$5,$6,$7 FROM pending_effect_year y WHERE id=$1 AND y.run_id=$2
 AND ((SELECT decision FROM reviews WHERE run_id=y.run_id ORDER BY revision DESC LIMIT 1) IS DISTINCT FROM 'approved')`, c.ID, c.Run, c.Revision+1, u.ID, in.Year, in.Kind, in.Measurement)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrRevision
	}
	_, err = q.tx.Exec(ctx, `UPDATE initiatives SET revision=revision+1,updated_at=now() WHERE id=$1`, c.ID)
	return err
}
