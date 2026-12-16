package checks

import (
	"github.com/n1x9s/gpb/internal/domain"
	"testing"
)

func TestFindingPriority(t *testing.T) {
	ref := Ref{"Лист", "A1"}
	book := Book{Cells: []Cell{{Ref: ref, Number: "1"}}}
	for _, tc := range []struct{ stage, rule, outcome, severity, status string }{
		{"idea", "uncertainty", "missing", "clarification", "insufficient_data"},
		{"pilot", "uncertainty", "missing", "clarification", "insufficient_data"},
		{"implemented", "uncertainty", "missing", "clarification", "insufficient_data"},
		{"idea", "uncertainty", "error", "clarification", "verification_error"},
		{"pilot", "realization", "missing", "clarification", "insufficient_data"},
		{"pilot", "arithmetic", "error", "clarification", "verification_error"},
		{"pilot", "arithmetic", "ok", "", "verified"},
	} {
		fs := rulesOK(ref)
		for i := range fs {
			fs[i].Severity = "blocker"
			if fs[i].Rule == tc.rule {
				fs[i].Outcome = tc.outcome
				fs[i].Action = "Поясните"
			}
		}
		report, err := Assess(domain.Card{Stage: tc.stage}, book, fs, nil)
		if err != nil || report.AutoReturned || report.Status != tc.status {
			t.Fatalf("%+v: %+v %v", tc, report, err)
		}
		for _, f := range report.Checks {
			if f.Rule == tc.rule && f.Severity != tc.severity || f.Rule != tc.rule && f.Severity != "" {
				t.Fatal(tc, f)
			}
		}
	}
}

func TestAutoReturnNeedsConfirmedExcelFault(t *testing.T) {
	ref := Ref{"Лист", "A1"}
	for _, tc := range []struct {
		value, number, formula, fault string
		block                         bool
	}{
		{"1", "", "B1/B2", "#DIV/0!", false},
		{"#DIV/0!", "1", "B1/B2", "#DIV/0!", false},
		{"#DIV/0!", "", "B1/B2", "#DIV/0!", true},
		{"#REF!", "", "#REF!*2", "#REF!", true},
	} {
		b := Book{Cells: []Cell{{Ref: ref, Value: tc.value, Number: tc.number, Formula: tc.formula, Fault: tc.fault}}}
		fs := rulesOK(ref)
		fs[0].Outcome = "error"
		fs[0].Action = "Сверьте"
		fs[1].Outcome = "missing"
		fs[1].Action = "Уточните"
		r, e := Assess(domain.Card{Stage: "pilot"}, b, fs, nil)
		if e != nil || r.AutoReturned != tc.block || r.Status != "verification_error" || r.Checks[1].Severity != "clarification" || (r.Checks[len(fs)].Severity == "blocker") != r.AutoReturned {
			t.Fatal(r, e)
		}
	}
}

func TestMatrixAdvisoryAndUntrustedFields(t *testing.T) {
	ref := Ref{"New", "J4"}
	fs := rulesOK(ref)
	for i := range fs {
		fs[i].MethodRule = "F99"
		fs[i].VerifiedBy = "server"
		fs[i].Severity = "blocker"
		if fs[i].Rule == "uncertainty" {
			fs[i].Action = "Можно добавить анализ чувствительности"
		}
	}
	r, e := Assess(domain.Card{Stage: "pilot"}, Book{Cells: []Cell{{Ref: ref, Number: "1"}}}, fs, nil)
	if e != nil || r.AutoReturned || r.Status != "verified" {
		t.Fatal(e, r)
	}
	codes := map[string]bool{}
	for _, f := range r.Checks {
		codes[f.MethodRule] = true
		if f.VerifiedBy != "model" || f.MethodRule == "F99" || f.MethodRule == "" || (f.Severity == "recommendation") != (f.Rule == "uncertainty") {
			t.Fatal(f)
		}
	}
	if len(codes) != 9 {
		t.Fatal(codes)
	}
}

func TestQuantityConflictsOutsideRisk(t *testing.T) {
	b := Book{Cells: []Cell{
		{Ref: Ref{"Обработка", "C14"}, Value: "Количество операций"},
		{Ref: Ref{"Обработка", "D14"}, Number: "1500.0"},
		{Ref: Ref{"Обработка", "C19"}, Value: "База расчёта (2 500 операций)"},
		{Ref: Ref{"Обработка", "D19"}, Formula: "D14*D16", Number: "15000"},
		{Ref: Ref{"Обработка", "D16"}, Number: "10"},
	}}
	f := quantityConflicts(b)
	if len(f) != 1 || f[0].Severity != "blocker" {
		t.Fatal(f)
	}
	b.Cells[2].Value = "Прогноз другого года (2 500 операций)"
	if x := quantityConflicts(b); len(x) > 0 && x[0].Severity == "blocker" {
		t.Fatal(x)
	}
	b.Cells[2].Value = "База расчёта (2 500 сделок)"
	if len(quantityConflicts(b)) != 0 {
		t.Fatal("different units")
	}
}

func TestAnnualPeriods(t *testing.T) {
	rows := [][3]string{}
	for _, m := range calendarMonths {
		rows = append(rows, [3]string{"Эффект за " + m, "руб.", "10"})
	}
	rows = append(rows, [3]string{"Фактический эффект за год", "руб.", "125"})
	f := matrixMath(matrixFixture(rows...))
	if len(f) != 1 || f[0].Severity != "blocker" {
		t.Fatal(f)
	}
	f = matrixMath(matrixFixture(rows[9:]...))
	if len(f) != 1 || f[0].Severity != "clarification" {
		t.Fatal(f)
	}
}

func TestMetricIsNotRubles(t *testing.T) {
	for _, unit := range []string{"мес.", "коэф.", "баллы", "%", "ПШЕ", "руб./ч", "руб."} {
		b := matrixFixture([3]string{"Показатель", unit, "6"})
		ref := b.Cells[2].Ref
		f, err := Assess(domain.Card{}, b, rulesOK(ref), &AmountSource{Ref: ref, Unit: "rub", Period: "other", Kind: "forecast"})
		if err != nil || f.Status != "verified" || (f.Amount != nil) != (unit == "руб.") {
			t.Fatal(unit, err, f.Amount)
		}
	}
}
