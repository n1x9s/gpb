package checks

import (
	"github.com/n1x9s/gpb/internal/domain"
	"testing"
)

func TestVersionScope(t *testing.T) {
	old := [3]string{"Эффект предыдущей версии", "млн руб.", "10"}
	next := [3]string{"Эффект новой версии", "млн руб.", "12"}
	inc := [3]string{"Добавочный эффект", "млн руб.", "2"}
	full := [3]string{"Полный эффект", "млн руб.", "12"}
	good := matrixFixture(old, next, inc, full)
	scope := func(b Book) bool { return metricScope(domain.Card{}, b, matrixMath(b)) != "" }
	if !scope(good) {
		t.Fatal("complete series not recognised")
	}
	if metricScope(domain.Card{ExpectedOutcome: "Прирост прибыли"}, good, matrixMath(good)) != "" {
		t.Fatal("independent claim")
	}
	for _, b := range []Book{matrixFixture(old, next, inc, full, [3]string{"Other", "руб.", "1"}), matrixFixture(old, next, inc, [3]string{}, old, next, full), matrixFixture(old, next, inc, [3]string{"Полный эффект", "млн руб.", "22"})} {
		if scope(b) {
			t.Fatal("mixed or inconsistent scope")
		}
	}
}
func TestReserveScope(t *testing.T) {
	b := matrixFixture([3]string{"Эффект резервов за первый год", "руб.", "12"}, [3]string{"Эффект резервов за второй год", "руб.", "-5"}, [3]string{"Эффект резервов за третий год", "руб.", "-7"}, [3]string{"Эффект за срок жизни", "руб.", "0"})
	if metricScope(domain.Card{}, b, matrixMath(b)) == "" {
		t.Fatal("complete series")
	}
	b.Cells = b.Cells[3:]
	if len(matrixMath(b)) != 0 {
		t.Fatal("absent first year")
	}
}

func TestUnmeasuredClaimVersusContradiction(t *testing.T) {
	b := matrixFixture([3]string{"Фактический эффект", "руб.", "5"})
	note := Ref{"Отчёт", "K19"}
	b.Cells = append(b.Cells, Cell{Ref: note, Value: "Итог взят по прогнозу без замера"})
	gaps := unmeasuredActual(b)
	if len(gaps) != 1 || gaps[0].MethodRule != "F03" || gaps[0].Outcome != "missing" {
		t.Fatal(gaps)
	}
	fs := []Finding{{Rule: "presentation", Evidence: []Ref{note, b.Cells[0].Ref}, Outcome: "error"}, {Rule: "attribution", Evidence: []Ref{note, {"Отчёт", "B9"}}, Outcome: "error"}, {Rule: "arithmetic", Evidence: []Ref{note}, Outcome: "error"}}
	classifyMeasurementGaps(fs, gaps)
	if fs[0].Outcome != "missing" || fs[1].Outcome != "error" || fs[2].Outcome != "error" {
		t.Fatal(fs)
	}
	b.Cells[3].Value = "Сопоставление прогноза и факта по результатам измерения"
	if len(unmeasuredActual(b)) > 0 {
		t.Fatal("actual observation")
	}
}

func TestAllocatedCostsNeverBecomeProfit(t *testing.T) {
	b := matrixFixture([3]string{"Консолидированные расходы", "млн руб.", "6"})
	ref := b.Cells[2].Ref
	f, err := Assess(domain.Card{}, b, rulesOK(ref), &AmountSource{Ref: ref, Unit: "million_rub", Kind: "actual", Period: "annual"})
	if err != nil || f.Amount != nil || f.Status != "verified" {
		t.Fatal(f, err)
	}
}
