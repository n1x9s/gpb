package checks

import (
	"github.com/n1x9s/gpb/internal/domain"
	"testing"
)

func TestFindingPriority(t *testing.T) {
	ref := Ref{"Лист", "A1"}
	book := Book{Cells: []Cell{{Ref: ref, Number: "1"}}}
	for _, tc := range []struct{ stage, rule, outcome, severity, status string }{
		{"idea", "uncertainty", "missing", "recommendation", "verified"},
		{"pilot", "uncertainty", "missing", "recommendation", "verified"},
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
