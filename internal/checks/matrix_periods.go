package checks

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

var calendarMonths = strings.Fields("январь февраль март апрель май июнь июль август сентябрь октябрь ноябрь декабрь")
var ordinalYears = strings.Fields("первый второй третий четвертый пятый шестой седьмой восьмой девятый десятый")

func periodKey(name string) string {
	switch name {
	case "фактический эффект за год", "годовой фактический эффект":
		return "annualActual"
	case "эффект за срок жизни", "эффект резервов за срок жизни":
		return "lifeTotal"
	}
	if month, ok := strings.CutPrefix(name, "эффект за "); ok {
		for i, s := range calendarMonths {
			if s == month {
				return fmt.Sprintf("month.%d", i+1)
			}
		}
	}
	if year, ok := strings.CutPrefix(name, "эффект резервов за "); ok && strings.HasSuffix(year, " год") {
		word := strings.TrimSuffix(year, " год")
		for i, s := range ordinalYears {
			if word == s {
				return fmt.Sprintf("year.%d", i+1)
			}
		}
		if n, err := strconv.Atoi(strings.TrimSuffix(word, "-й")); err == nil && n > 0 && n <= 100 {
			return fmt.Sprintf("year.%d", n)
		}
	}
	return ""
}

// Only sum contiguous, like-for-like observations. An incomplete annual
// series cannot establish whether the unobserved months had zero impact.
func (s matrixSeries) periodChecks() []Finding {
	var out []Finding
	for _, spec := range []struct {
		total, prefix, caption string
		limit                  int
	}{
		{"annualActual", "month.", "Сумма представленных месяцев без экстраполяции на год", 12},
		{"lifeTotal", "year.", "Недисконтированная сумма изменений резервов за представленные годы", 100},
	} {
		target := s[spec.total]
		if target.dimension != "money" {
			continue
		}
		refs := []Ref{target.value, target.label, target.unit}
		sum := new(big.Rat)
		first, count, last := 0, 0, 0
		for i := 1; i <= spec.limit; i++ {
			p, ok := s[spec.prefix+strconv.Itoa(i)]
			if !ok {
				continue
			}
			if p.dimension != "money" {
				count = 0
				break
			}
			if first == 0 {
				first = i
			}
			last = i
			count++
			sum.Add(sum, p.n)
			refs = append(refs, p.value, p.label, p.unit)
		}
		if spec.total == "lifeTotal" && first != 1 || count < 2 || last-first+1 != count {
			continue
		}
		f := Finding{metric: spec.total, Rule: "presentation", MethodRule: "F08", Outcome: "ok", Evidence: refs, Explanation: fmt.Sprintf("%s составляет %s ₽. В %s указано %s ₽.", spec.caption, matrixNumber(sum), target.value, matrixNumber(target.n))}
		if sum.FloatString(2) != target.n.FloatString(2) {
			f.Outcome = "missing"
			f.Severity = "clarification"
			f.Action = "Уточните полноту периода и состав итога. Отделите прогноз от фактических сумм."
			if spec.total == "annualActual" && count == 12 && !possibleRounding(target, sum) {
				f.Outcome = "error"
				f.Severity = "blocker"
				f.Action = "Сверьте годовой факт с суммой двенадцати месяцев."
			}
		}
		out = append(out, f)
	}
	return out
}
