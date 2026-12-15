package checks

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/xuri/excelize/v2"
)

// A calculation is eligible for automatic reconciliation only if it can be
// reconstructed independently from a single contiguous, unambiguous series.
// Sheet names, addresses, model output and scenario IDs are not inputs.
type matrixPoint struct {
	label, unit, value Ref
	n                  *big.Rat
	scale              int64
	basis              Ref
	dimension          string
}
type matrixSeries map[string]matrixPoint
type matrixAxis struct {
	sheet        string
	across       bool
	label, value int
}
type matrixLine struct {
	pos   int
	key   string
	point matrixPoint
}

func matrixText(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("ё", "е", "\u00a0", " ", "–", "-", "—", "-").Replace(strings.ToLower(s))), " ")
}

// Unit conversions are independent of labels. Do not equate conditional
// units, missing currency or amounts per month with a RUB total.
func matrixUnit(s string) (string, int64) {
	u := strings.NewReplacer(".", "", " ", "", "рублей", "₽", "руб", "₽", "rub", "₽").Replace(matrixText(s))
	switch u {
	case "₽":
		return "money", 1
	case "млн₽":
		return "money", 1000000
	case "тыс₽":
		return "money", 1000
	case "₽/ч", "₽/час":
		return "hourly", 1
	case "мин", "минут", "минуты", "мин/док", "мин/шт", "мин/операцию", "мин/документ":
		return "minutes", 1
	case "ч", "час", "часов":
		return "hours", 1
	case "шт", "ед", "операций", "документов", "контактов", "клиентов", "заявок", "сделок":
		return "count", 1
	case "%", "доля", "коэффициент", "коэф", "доли":
		return "ratio", 1
	case "₽/сделку", "₽/сделка", "₽/шт":
		return "perDeal", 1
	case "мес", "месяцев", "месяцы":
		return "months", 1
	case "баллы", "балл", "баллов":
		return "points", 1
	case "пше", "чел", "fte":
		return "fte", 1
	}
	return "", 0
}

func matrixMath(book Book) []Finding {
	index := book.Index()
	axes := map[matrixAxis][]matrixLine{}
	var keys []matrixAxis
	for _, c := range book.Cells {
		if c.Number == "" || len(c.Number) > 64 || c.FormulaUnreadable || c.Fault != "" {
			continue
		}
		x, y, err := excelize.CellNameToCoordinates(c.Cell)
		if err != nil {
			continue
		}
		for _, across := range []bool{false, true} {
			column, pos := x, y
			if across {
				column, pos = y, x
			}
			// Stop at the first non-value pair. This admits multiple period
			// columns but never borrows a unit across an intervening label.
			prior := func(j int) Cell {
				a, b := j, pos
				if across {
					a, b = b, a
				}
				addr, _ := excelize.CoordinatesToCellName(a, b)
				return index[Ref{c.Sheet, addr}]
			}
			j := column - 1
			for j > 1 && column-j <= 64 && prior(j).Number != "" {
				j--
			}
			if j <= 1 {
				continue
			}
			unit, label := prior(j), prior(j-1)
			if unit.Formula != "" || label.Formula != "" || label.Number != "" || unit.Fault != "" || label.Fault != "" {
				continue
			}
			dim, scale := matrixUnit(unit.Value)
			name := matrixText(label.Value)
			key := matrixLabels[name]
			if key == "" {
				key = periodKey(name)
			}
			if key == "" {
				for _, pair := range [][2]string{{"доля потребления команды ", "part."}, {"расходы команды ", "expense."}} {
					if suffix, ok := strings.CutPrefix(name, pair[0]); ok && suffix != "" && len(suffix) < 160 {
						key = pair[1] + strings.ReplaceAll(suffix, " ", "_")
					}
				}
			}
			if dim == "" || key == "" {
				continue
			}
			n, ok := new(big.Rat).SetString(c.Number)
			if !ok {
				continue
			}
			n.Mul(n, big.NewRat(scale, 1))
			axis := matrixAxis{c.Sheet, across, j - 1, column}
			if len(axes[axis]) == 0 {
				keys = append(keys, axis)
			}
			p := matrixPoint{label.Ref, unit.Ref, c.Ref, n, scale, Ref{}, dim}
			// An amount alone does not establish a like-for-like comparison.
			if key == "delta" {
				for j := column + 1; j <= column+2; j++ {
					note := prior(j)
					if note.Formula != "" || note.Number != "" {
						break
					}
					text := matrixText(note.Value)
					if strings.Contains(text, "при равном объеме") || strings.Contains(text, "при одинаковом объеме") || strings.Contains(text, "при сопоставимом объеме") {
						p.basis = note.Ref
						break
					}
				}
			}
			axes[axis] = append(axes[axis], matrixLine{pos, key, p})
		}
	}
	var findings []Finding
	for _, k := range keys {
		rows := axes[k]
		sort.Slice(rows, func(i, j int) bool { return rows[i].pos < rows[j].pos })
		for len(rows) > 0 {
			s := matrixSeries{}
			duplicate := false
			end := 0
			for end < len(rows) {
				if end > 0 && rows[end].pos != rows[end-1].pos+1 {
					// Preserve explicit missing rows, but never treat blanks as zero.
					if k.across || rows[end].pos-rows[end-1].pos > 4 {
						break
					}
					skip := true
					for row := rows[end-1].pos + 1; row < rows[end].pos; row++ {
						at := func(col int) Cell {
							axis, _ := excelize.CoordinatesToCellName(col, row)
							return index[Ref{k.sheet, axis}]
						}
						label := at(k.label)
						key := matrixLabels[matrixText(label.Value)]
						if (key != "support" && key != "sample" && key != "power") || at(k.value).Cell != "" {
							skip = false
							break
						}
					}
					if !skip {
						break
					}
					for row := rows[end-1].pos + 1; row < rows[end].pos; row++ {
						axis, _ := excelize.CoordinatesToCellName(k.label, row)
						label := index[Ref{k.sheet, axis}]
						s["missing."+matrixLabels[matrixText(label.Value)]] = matrixPoint{label: label.Ref}
					}
				}
				r := rows[end]
				if _, ok := s[r.key]; ok {
					duplicate = true
				}
				s[r.key] = r.point
				end++
			}
			if !duplicate {
				start := len(findings)
				findings = append(findings, s.evaluate()...)
				findings = append(findings, s.evidenceGaps(index)...)
				findings = append(findings, s.cashScenario(index)...)
				for i := start; i < len(findings); i++ {
					findings[i].series = rows[0].point.label
				}
			}
			rows = rows[end:]
		}
	}
	return findings
}

func matrixNumber(n *big.Rat) string {
	return strings.ReplaceAll(strings.TrimSuffix(strings.TrimRight(n.FloatString(6), "0"), "."), ".", ",")
}

func matrixAdd(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func matrixSub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func matrixMul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func matrixDiv(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }

type matrixEquation struct {
	code, rule, description string
	fields                  string // result first; each field must declare its dimension
	calc                    func([]*big.Rat) *big.Rat
}

func (s matrixSeries) evaluate() []Finding {
	out := s.periodChecks()
	if gap, ok := s["missing.support"]; ok && s["net"].dimension == "money" {
		out = append(out, Finding{Rule: "net_costs", MethodRule: "F05", Severity: "clarification", Outcome: "missing", Explanation: "В строке расходов на поддержку отсутствует сумма.", Evidence: []Ref{gap.label, s["net"].value}, Action: "Уточните, сколько стоит поддержка и включена ли она в дополнительные расходы."})
	}
	eqs := matrixEquations
	if s["infra"].n != nil {
		eqs = append(eqs[:len(eqs):len(eqs)], s.allocations()...)
	}
	for _, eq := range eqs {
		var nums []*big.Rat
		var refs []Ref
		var target matrixPoint
		fields := strings.Fields(eq.fields)
		for i, spec := range fields {
			key, dim, _ := strings.Cut(spec, ":")
			p, ok := s[key]
			if !ok || dim != p.dimension {
				break
			}
			if dim == "count" && (!p.n.IsInt() || p.n.Sign() < 0) {
				break
			}
			if i == 0 {
				target = p
			}
			nums = append(nums, p.n)
			refs = append(refs, p.value, p.label, p.unit)
		}
		if len(nums) != len(fields) {
			continue
		}
		want := eq.calc(nums[1:])
		if want == nil {
			continue
		}
		unit := map[string]string{"money": " ₽", "hours": " ч", "fte": " ПШЕ", "count": " шт.", "months": " мес", "points": " балла"}[target.dimension]
		metric, _, _ := strings.Cut(fields[0], ":")
		f := Finding{metric: metric, Rule: eq.rule, MethodRule: eq.code, Evidence: refs, Outcome: "ok", Explanation: fmt.Sprintf("%s. Пересчёт для %s даёт %s%s.", eq.description, target.value, matrixNumber(want), unit)}
		if limit := s["roiLimit"]; metric == "roi" && limit.dimension == "ratio" {
			f.Evidence = append(f.Evidence, limit.value)
			f.Explanation += " Порог приоритизации требует значения строго выше " + matrixNumber(limit.n) + "."
			if want.Cmp(limit.n) > 0 {
				f.Explanation += " Порог пройден."
			} else {
				f.Explanation += " Порог не пройден. Это не меняет финансовый статус."
			}
		}
		digits := 6
		if target.dimension == "money" {
			digits = 2
		}
		if want.FloatString(digits) != target.n.FloatString(digits) {
			f.Outcome = "error"
			f.Severity = "blocker"
			// Display precision and project-specific assumptions need a reviewer.
			// Prioritisation and monitoring alone never invalidate a financial total.
			key, _, _ := strings.Cut(fields[0], ":")
			switch key {
			case "fullVersion", "grossInterest", "capitalSaving", "score", "roi", "change", "payback", "combined", "increment", "hours", "sales", "freed", "lift", "allocated":
				f.Outcome = "missing"
				f.Severity = "clarification"
			}
			if key == "rd" {
				f.Severity = "clarification"
			}
			if key == "delta" && target.basis.Cell != "" {
				f.Evidence = append(f.Evidence, target.basis)
			}
			if strings.HasPrefix(key, "expense.") || key == "delta" && target.basis.Cell == "" || s["support"].n != nil && key == "net" || possibleRounding(target, want) {
				f.Severity = "clarification"
				f.Outcome = "missing"
			}
			f.Explanation = fmt.Sprintf("%s. В %s указано %s%s. Пересчёт по исходным значениям даёт %s%s.", eq.description, target.value, matrixNumber(target.n), unit, matrixNumber(want), unit)
			f.Action = "Сверьте единицы, исходные значения и формулу результата в " + target.value.String() + "."
			if key == "rd" {
				f.Action = "Подтвердите, что запуски относятся к одной технологии, и сверьте накопительные расходы."
			}
		}
		out = append(out, f)
	}
	return out
}

// A rounded presentation can differ materially after rescaling. If the
// unrounded total could produce the displayed value, ask about precision.
func possibleRounding(point matrixPoint, want *big.Rat) bool {
	if point.dimension != "money" {
		return false
	}
	scale := big.NewRat(point.scale, 1)
	stated := matrixDiv(point.n, scale)
	calculated := matrixDiv(want, scale)
	for digits := 0; digits <= 8; digits++ {
		v := stated.FloatString(digits)
		exact, _ := new(big.Rat).SetString(v)
		if stated.Cmp(exact) == 0 {
			return v == calculated.FloatString(digits)
		}
	}
	return false
}

func (s matrixSeries) allocations() []matrixEquation {
	var teams []string
	for k := range s {
		if team, ok := strings.CutPrefix(k, "part."); ok {
			teams = append(teams, team)
		}
	}
	if len(teams) == 0 || len(teams) > 128 {
		return nil
	}
	sort.Strings(teams)
	var out []matrixEquation
	total := "allocated:money infra:money"
	for _, team := range teams {
		share := " part." + team + ":ratio"
		total += share
		out = append(out, matrixEquation{"F05", "net_costs", "Доля общих расходов равна расходам на инфраструктуру, умноженным на долю потребления", "expense." + team + ":money infra:money" + share, matrixAllocation})
	}
	out = append(out, matrixEquation{"F07", "double_count", "При полном распределении общая сумма учитывается один раз", total, func(a []*big.Rat) *big.Rat {
		sum := new(big.Rat)
		for _, part := range a[1:] {
			if !matrixFraction(part) {
				return nil
			}
			sum.Add(sum, part)
		}
		if sum.FloatString(10) != "1.0000000000" {
			return nil
		}
		return a[0]
	}})
	return out
}

// A rate times saved hours measures freed capacity. An explicit reduction
// of expenses needs its own financial basis. Never auto-return on this inference.
func (s matrixSeries) evidenceGaps(index map[Ref]Cell) []Finding {
	var out []Finding
	if h, r, p := s["hours"], s["rate"], s["payroll"]; h.dimension == "hours" && r.dimension == "hourly" && p.dimension == "money" {
		expr := strings.ToUpper(strings.NewReplacer("$", "", " ", "", "=", "").Replace(index[p.value].Formula))
		if expr == h.value.Cell+"*"+r.value.Cell || expr == r.value.Cell+"*"+h.value.Cell {
			before, after := s["budgetBefore"], s["budgetAfter"]
			if before.dimension == "money" && after.dimension == "money" && new(big.Rat).Sub(before.n, after.n).Cmp(p.n) == 0 {
				out = append(out, Finding{Rule: "realization", MethodRule: "F04", Outcome: "ok", Evidence: []Ref{p.value, before.value, after.value}, Explanation: "Заявленная экономия совпадает с разницей бюджетов на персонал с ИИ и без ИИ. Основание изменения проверяется отдельно."})
			} else {
				out = append(out, Finding{Rule: "realization", MethodRule: "F04", Severity: "clarification", Outcome: "missing", Evidence: []Ref{p.value, h.value, r.value},
					Explanation: "Формула оценивает высвобождённое время по ставке. Сама по себе она не подтверждает снижение расходов.", Action: "Подтвердите изменение бюджета ссылкой на план численности, ФОТ или договор. Если это только стоимость ресурса, отразите её отдельно от PnL."})
			}
		}
	}
	if s["control"].dimension == "ratio" && s["test"].dimension == "ratio" {
		var refs []Ref
		for _, key := range []string{"missing.sample", "missing.power"} {
			if gap, ok := s[key]; ok {
				refs = append(refs, gap.label)
			}
		}
		if len(refs) > 0 {
			out = append(out, Finding{Rule: "attribution", MethodRule: "F03", Outcome: "missing", Severity: "clarification", Evidence: refs, Explanation: "В плане сравнения групп есть незаполненные параметры дизайна эксперимента.", Action: "Укажите расчёт достаточной выборки и мощности либо источник этих параметров. Для нескольких гипотез поясните поправку."})
		}
	}
	return out
}

// A generic balance label does not identify a scenario. Check only a
// direct reference to the conservative flow, horizon and initial payment.
func (s matrixSeries) cashScenario(index map[Ref]Cell) []Finding {
	b, c, h, i := s["balance"], s["lowCash"], s["horizon"], s["initial"]
	if b.dimension != "money" || c.dimension != "money" || h.dimension != "months" || i.dimension != "money" || !h.n.IsInt() || h.n.Sign() <= 0 || i.n.Sign() <= 0 || c.n.Sign() < 0 {
		return nil
	}
	expr := strings.ToUpper(strings.NewReplacer("$", "", " ", "", "=", "").Replace(index[b.value].Formula))
	if expr != c.value.Cell+"*"+h.value.Cell+"-"+i.value.Cell && expr != h.value.Cell+"*"+c.value.Cell+"-"+i.value.Cell {
		return nil
	}
	want := matrixSub(matrixMul(c.n, h.n), i.n)
	desc := "За заданный горизонт консервативный поток покрывает выплату."
	if want.Sign() < 0 {
		desc = "В консервативном сценарии за заданный горизонт окупаемость не достигнута."
	}
	f := Finding{metric: "balance", Rule: "arithmetic", MethodRule: "F06", Outcome: "ok", Explanation: desc + " Накопленный поток составляет " + matrixNumber(want) + " ₽.", Evidence: []Ref{b.value, c.value, h.value, i.value}}
	if want.FloatString(2) != b.n.FloatString(2) {
		f.Outcome = "missing"
		f.Severity = "clarification"
		f.Action = "Проверьте период и начальную выплату в формуле накопленного потока."
	}
	return []Finding{f}
}

// A model-supplied currency must never turn a period, score, rate or
// headcount into a monetary total. Check both table orientations.
func nonMonetaryValue(index map[Ref]Cell, ref Ref) bool {
	x, y, err := excelize.CellNameToCoordinates(ref.Cell)
	if err != nil {
		return false
	}
	for _, step := range [][2]int{{1, 0}, {0, 1}} {
		for j := 1; j <= 64; j++ {
			addr, err := excelize.CoordinatesToCellName(x-j*step[0], y-j*step[1])
			if err != nil {
				break
			}
			c := index[Ref{ref.Sheet, addr}]
			if c.Number != "" {
				continue
			}
			if c.Formula == "" && c.Fault == "" {
				if dim, _ := matrixUnit(c.Value); dim != "" && dim != "money" {
					return true
				}
			}
			break
		}
	}
	return false
}

// A forecast copied into an actual column without a measurement is a
// missing observation, not proof that the numeric value is wrong (§12).
func unmeasuredActual(book Book) []Finding {
	index := book.Index()
	var gaps []Finding
	for _, c := range book.Cells {
		if matrixLabels[matrixText(c.Value)] != "actual" {
			continue
		}
		x, y, err := excelize.CellNameToCoordinates(c.Cell)
		if err != nil {
			continue
		}
		for _, step := range [][2]int{{1, 0}, {0, 1}} {
			at := func(j int) Cell {
				a, _ := excelize.CoordinatesToCellName(x+j*step[0], y+j*step[1])
				return index[Ref{c.Sheet, a}]
			}
			if dim, _ := matrixUnit(at(1).Value); dim != "money" || at(2).Number == "" {
				continue
			}
			for _, j := range []int{3, 4} {
				note := at(j)
				if note.Number != "" || note.Formula != "" {
					break
				}
				text := matrixText(note.Value)
				if (strings.Contains(text, "прогноз") || strings.Contains(text, "по плану")) && (strings.Contains(text, "без замер") || strings.Contains(text, "без измерен") || strings.Contains(text, "замеров нет") || strings.Contains(text, "замеры не проводил")) {
					gaps = append(gaps, Finding{Rule: "attribution", MethodRule: "F03", Outcome: "missing", Severity: "clarification", Evidence: []Ref{c.Ref, at(2).Ref, note.Ref}, Explanation: "Вместо измеренного результата указан прогноз. Числовая ошибка этим не доказана.", Action: "Приложите замер фактического эффекта и укажите метод сравнения или оставьте сумму только в прогнозе."})
					break
				}
			}
		}
	}
	return gaps
}

// Allocation totals are costs. Never publish them as positive financial impact.
func costOnlyValue(index map[Ref]Cell, ref Ref) bool {
	x, y, err := excelize.CellNameToCoordinates(ref.Cell)
	if err != nil {
		return false
	}
	for _, step := range [][2]int{{1, 0}, {0, 1}} {
		at := func(j int) Cell {
			a, _ := excelize.CoordinatesToCellName(x-j*step[0], y-j*step[1])
			return index[Ref{ref.Sheet, a}]
		}
		if dim, _ := matrixUnit(at(1).Value); dim != "money" {
			continue
		}
		label := matrixText(at(2).Value)
		switch matrixLabels[label] {
		case "infra", "allocated", "rd", "success", "failed", "expense", "costs", "support":
			return true
		}
		if strings.HasPrefix(label, "расходы команды ") {
			return true
		}
	}
	return false
}
