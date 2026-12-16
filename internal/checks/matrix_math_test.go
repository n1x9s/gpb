package checks

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/xuri/excelize/v2"
)

func matrixFixture(rows ...[3]string) Book {
	var b Book
	for i, row := range rows {
		for j, value := range row {
			if value == "" {
				continue
			}
			axis, _ := excelize.CoordinatesToCellName(7+j, 19+i)
			c := Cell{Ref: Ref{"Отчёт", axis}, Value: value}
			if j == 2 {
				c.Number = value
			}
			b.Cells = append(b.Cells, c)
		}
	}
	return b
}

func TestMatrixMathScope(t *testing.T) {
	b := matrixFixture([3]string{"дополнительные затраты", "₽", "3000"}, [3]string{"Дополнительный доход", "млн ₽", "0.01"}, [3]string{"Сокращение сопоставимых расходов", "тыс. руб.", "1"}, [3]string{"Чистый эффект", "руб.", "8000"})
	if f := matrixMath(b); len(f) != 1 || f[0].Outcome != "ok" {
		t.Fatal(f)
	}
	b.Cells[11].Number = "14000"
	if f := matrixMath(b); len(f) != 1 || f[0].Severity != "blocker" || f[0].MethodRule != "F06" {
		t.Fatal(f)
	}
	for _, change := range []func([]Cell){
		func(c []Cell) { c[4].Value = "доллары" },
		func(c []Cell) { c[3].Value = "Доход за другой период" },
		func(c []Cell) { c[5].FormulaUnreadable = true },
		func(c []Cell) { c[11].Sheet = "Соседний лист" },
		func(c []Cell) { c[11].Cell = "J22" },
		func(c []Cell) { c[5].Number = "" },
		func(c []Cell) { c[3].Value = "Дополнительные затраты" },
	} {
		other := Book{Cells: append([]Cell(nil), b.Cells...)}
		change(other.Cells)
		if f := matrixMath(other); len(f) != 0 {
			t.Fatal(f)
		}
	}
	for i, c := range b.Cells {
		x, y, _ := excelize.CellNameToCoordinates(c.Cell)
		b.Cells[i].Cell, _ = excelize.CoordinatesToCellName(y, x)
	}
	if f := matrixMath(b); len(f) != 1 || f[0].Severity != "blocker" {
		t.Fatal(f)
	}
}

func TestMatrixMathProfiles(t *testing.T) {
	for _, tc := range []struct {
		rows          [][3]string
		rule, outcome string
	}{
		{[][3]string{{"Время обработки", "мин", "90"}, {"Часовая ставка", "руб./ч", "400"}, {"Стоимость обработки", "руб.", "36000"}}, "F02", "error"},
		{[][3]string{{"Число подходящих контактов", "шт.", "2000"}, {"Прирост конверсии", "%", "0.02"}, {"Маржа сделки", "₽/сделку", "300"}, {"Дополнительный маржинальный доход", "тыс. руб.", "12"}}, "F04", "ok"},
		{[][3]string{{"Ожидаемые потери без ИИ", "руб.", "2000"}, {"Ожидаемые потери с ИИ", "руб.", "300"}, {"Снижение ожидаемых потерь", "руб.", "2000"}}, "F06", "error"},
		{[][3]string{{"Результат с ИИ", "руб.", "10"}, {"Результат без ИИ", "руб.", "3"}, {"Эффект ИИ", "руб.", "10"}}, "F03", "missing"},
		{[][3]string{{"Годовой Impact", "руб.", "10"}, {"Стоимость затрат", "руб.", "5"}, {"ROI_RICES", "коэф.", "1"}}, "F06", "missing"},
	} {
		got := matrixMath(matrixFixture(tc.rows...))
		if len(got) != 1 || got[0].MethodRule != tc.rule || got[0].Outcome != tc.outcome {
			t.Fatal(got)
		}
	}
}

func TestMatrixMathControlCases(t *testing.T) {
	dir := os.Getenv("GPB_MATRIX_DIR")
	if dir == "" {
		t.Skip("Set GPB_MATRIX_DIR to the §12 acceptance books")
	}
	for i := 1; i <= 22; i++ {
		name := fmt.Sprintf("T%02d.xlsx", i)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseWorkbook(name, data)
		if err != nil {
			t.Fatal(err)
		}
		f := matrixMath(b)
		if (metricScope(domain.Card{}, b, f) != "") != (i == 10 || i == 16 || i == 18) {
			t.Errorf("unexpected scope: %s", name)
		}
		block := ""
		for _, v := range f {
			if v.Severity == "blocker" {
				block = v.MethodRule
			}
		}
		t.Log(name, len(f), block)
		if block != map[int]string{2: "F06", 4: "F02", 5: "F06", 15: "F03"}[i] {
			t.Errorf("%s unexpected findings %+v", name, f)
		}
		if i == 5 && (len(f) < 2 || f[0].Outcome != "missing") {
			t.Errorf("missing support: %+v", f)
		}
	}
}

func TestMatrixMathAllocationScope(t *testing.T) {
	b := matrixFixture([3]string{"Общие расходы на инфраструктуру", "₽", "3000"}, [3]string{"Доля потребления команды Операционные модели", "%", "0.1"}, [3]string{"Доля потребления команды Сопровождение", "%", "0.9"}, [3]string{"Расходы команды Сопровождение", "руб.", "2700"}, [3]string{"Расходы команды Операционные модели", "руб.", "300"}, [3]string{"Консолидированные расходы", "руб.", "3000"})
	f := matrixMath(b)
	if len(f) != 3 {
		t.Fatal(f)
	}
	for _, item := range f {
		if item.Outcome != "ok" {
			t.Fatal(item)
		}
	}
	b.Cells[5].Number = "0.05"
	f = matrixMath(b)
	if len(f) != 2 || f[0].Severity != "clarification" {
		t.Fatal(f)
	}
}

func TestMatrixMathRounding(t *testing.T) {
	b := matrixFixture([3]string{"Дополнительный доход", "млн ₽", "2.555"}, [3]string{"Сокращение сопоставимых расходов", "млн ₽", "0"}, [3]string{"Дополнительные расходы", "млн ₽", "1"}, [3]string{"Чистый эффект", "млн ₽", "1.56"})
	f := matrixMath(b)
	if len(f) != 1 || f[0].Severity != "clarification" {
		t.Fatal(f)
	}
}

func TestResourceAndSeparatePayrollEvidence(t *testing.T) {
	b := matrixFixture([3]string{"Высвобожденные часы", "ч", "10"}, [3]string{"Стоимость часа", "₽/ч", "500"}, [3]string{"Экономия ФОТ", "₽", "5000"}, [3]string{"ФОТ без ИИ", "тыс. руб.", "50"}, [3]string{"ФОТ с ИИ", "₽", "45000"})
	b.Cells[8].Formula = "I19*I20"
	for _, tc := range []struct {
		n       int
		outcome string
	}{{9, "missing"}, {15, "ok"}} {
		f := matrixMath(Book{Cells: b.Cells[:tc.n]})
		if len(f) != 1 || f[0].MethodRule != "F04" || f[0].Outcome != tc.outcome || f[0].Severity == "blocker" {
			t.Fatal(tc, f)
		}
	}
}

func TestPriorityThresholdIsStrictAndSeparate(t *testing.T) {
	b := matrixFixture([3]string{"Годовой Impact", "млн руб.", "7"}, [3]string{"Стоимость затрат", "млн руб.", "5"}, [3]string{"Порог ROI_RICES", "коэф.", "1.4"}, [3]string{"ROI_RICES", "коэф.", "1.4"})
	f := matrixMath(b)
	if len(f) != 1 || f[0].Outcome != "ok" || !strings.Contains(f[0].Explanation, "Порог не пройден") {
		t.Fatal(f)
	}
}
