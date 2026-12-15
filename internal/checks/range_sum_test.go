package checks

import (
	"testing"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/xuri/excelize/v2"
)

func TestNumericRangeReconciliation(t *testing.T) {
	cells := []Cell{
		{Ref: Ref{"T", "M33"}, Formula: "SUM($J$33:L33)", Number: "1734.53"},
		{Ref: Ref{"T", "J33"}, Formula: "J16+J24", Number: "-872.2897612"},
		{Ref: Ref{"T", "K33"}, Number: "801.6292677"},
		{Ref: Ref{"T", "L33"}, Number: "932.9014125"},
		{Ref: Ref{"T", "A1"}, Formula: "-SUM(M33:M34)", Number: "0"},
		{Ref: Ref{"T", "A2"}, Formula: "SUM(A2:A3)", Number: "7"},
		{Ref: Ref{"T", "A3"}, Formula: "SUM(A1:XFD1048576)", Number: "8"},
		{Ref: Ref{"T", "A4"}, Formula: "SUM(B1:B2)", Number: "19"},
		{Ref: Ref{"T", "B1"}, Number: "2"},
		{Ref: Ref{"T", "B2"}, Fault: "#VALUE!"},
		{Ref: Ref{"Other", "M34"}, Number: "1000"},
	}
	reconcileRanges(cells)
	for i, want := range map[int]string{0: "862.240919", 4: "-862.240919", 5: "7", 6: "8", 7: "19"} {
		if cells[i].Number != want {
			t.Errorf("%s: %s, expected %s", cells[i].Cell, cells[i].Number, want)
		}
	}
}

func TestMixedFlowReviewUsesDirectReferences(t *testing.T) {
	b := Book{Cells: []Cell{
		{Ref: Ref{"Труд", "B3"}, Value: "Ручное заведение"},
		{Ref: Ref{"Труд", "C3"}, Number: "216"},
		{Ref: Ref{"Труд", "B4"}, Value: "Автоматическое заведение"},
		{Ref: Ref{"Труд", "C4"}, Number: "57"},
		{Ref: Ref{"Труд", "C5"}, Formula: "C3*2+$C$4*0.5"},
	}}
	refs := mixedFlows(b)
	if len(refs) != 3 || refs[0].Cell != "C5" || refs[1].Cell != "B3" || refs[2].Cell != "B4" {
		t.Fatal(refs)
	}
	b.Cells[4].Formula = "C3*2"
	if len(mixedFlows(b)) != 0 {
		t.Fatal("unreferenced automated flow")
	}
}

func TestRiskPopulationDisagreement(t *testing.T) {
	b := Book{Cells: []Cell{
		{Ref: Ref{"Риски", "A3"}, Number: "80240.0"},
		{Ref: Ref{"Риски", "B3"}, Value: "Текущая клиентская база"},
		{Ref: Ref{"Риски", "C8"}, Formula: "$A$3*A2*A1"},
		{Ref: Ref{"Риски", "D8"}, Value: "Проверка базы (68 тыс. условных клиентов)"},
	}}
	es := []domain.Estimate{{Kind: "risk_limit", Source: "Риски!C8"}}
	got := populationConflict(b, es)
	if got == nil || got.Outcome != "error" || got.Evidence[0].Cell != "D8" {
		t.Fatal(got)
	}
	b.Cells[0].Number = "68240"
	if populationConflict(b, es) != nil {
		t.Fatal("matching population")
	}
	b.Cells[0].Number = "80240"
	b.Cells[3].Value = "Проверка базы (68 тыс. рублей)"
	if populationConflict(b, es) != nil {
		t.Fatal("unit mismatch")
	}
}

func TestCorrectedSumPropagates(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	cells := []Cell{
		{Ref: Ref{"Sheet1", "A1"}, Number: "8"},
		{Ref: Ref{"Sheet1", "A2"}, Number: "3"},
		{Ref: Ref{"Sheet1", "A3"}, Formula: "SUM(A1:A2)", Number: "3"},
		{Ref: Ref{"Sheet1", "B1"}, Formula: "A3*2", Number: "6"},
		{Ref: Ref{"Sheet1", "C1"}, Formula: "SUM(B1:B2)", Number: "6"},
		{Ref: Ref{"Sheet1", "D1"}, Formula: "C1", Number: "6"},
	}
	for _, c := range cells {
		if c.Formula != "" {
			if err := f.SetCellFormula(c.Sheet, c.Cell, c.Formula); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !refreshRanges(f, cells) || cells[5].Number != "22" {
		t.Fatal(cells)
	}
}

func TestMixedFlowNeedsCitedSource(t *testing.T) {
	ref := Ref{"Труд", "B7"}
	b := Book{Cells: []Cell{{Ref: ref, Value: "В автоматическом потоке остаётся сверка реквизитов вручную."}}}
	f := Finding{Evidence: []Ref{ref}, Explanation: "Есть «сверка реквизитов вручную»."}
	if !hasSourceQuote(b, f) {
		t.Fatal("cited explanation")
	}
	f.Explanation = "Есть «проверка всех документов»."
	if hasSourceQuote(b, f) {
		t.Fatal("fabricated quote")
	}
}
