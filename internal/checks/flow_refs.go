package checks

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

var formulaAddress = regexp.MustCompile(`\b[A-Z]{1,3}[1-9][0-9]*\b`)

// A shared formula is a reason to check attribution, not proof of overlap.
// Only reference cells in the already scoped workbook.
func mixedFlows(b Book) []Ref {
	type row struct {
		sheet string
		n     int
	}
	labels := map[row]Cell{}
	for _, c := range b.Cells {
		if c.Formula != "" || c.Number != "" || len([]rune(c.Value)) > 160 {
			continue
		}
		_, n, err := excelize.CellNameToCoordinates(c.Cell)
		if err != nil {
			continue
		}
		label := strings.ToLower(c.Value)
		if strings.Contains(label, "ручн") || strings.Contains(label, "автоматич") {
			labels[row{c.Sheet, n}] = c
		}
	}
	if len(labels) < 2 {
		return nil
	}
	index := b.Index()
	for _, c := range b.Cells {
		if !strings.Contains(c.Formula, "*") || !strings.Contains(c.Formula, "+") || strings.ContainsAny(c.Formula, "!:[]\"") {
			continue
		}
		var manual, automatic Ref
		for _, addr := range formulaAddress.FindAllString(strings.ToUpper(strings.ReplaceAll(c.Formula, "$", "")), -1) {
			ref := Ref{c.Sheet, addr}
			if index[ref].Number == "" {
				continue
			}
			_, n, _ := excelize.CellNameToCoordinates(addr)
			label := labels[row{c.Sheet, n}]
			text := strings.ToLower(label.Value)
			if strings.Contains(text, "автоматич") {
				automatic = label.Ref
			} else if strings.Contains(text, "ручн") {
				manual = label.Ref
			}
			if manual.Cell != "" && automatic.Cell != "" {
				return []Ref{c.Ref, manual, automatic}
			}
		}
	}
	return nil
}

// Bind an explicit parenthesized quantity to a unique, directly multiplied
// operand of the same kind. A number in arbitrary prose is not proof.
var statedVolume = regexp.MustCompile(`(?i)(?:^|[(])\s*([0-9]{1,12}|[0-9]{1,3}(?: [0-9]{3})+)\s*(тыс\.?|млн\.?)?\s+(?:условных\s+)?(клиентов|операций|сделок|документов|заявок|контактов|обращений|платежей|договоров)\s*(?:$|[)])`)
var productOnly = regexp.MustCompile(`^=?[A-Z]{1,3}[1-9][0-9]*(?:\*[A-Z]{1,3}[1-9][0-9]*)+$`)
var clientBaseLabel = regexp.MustCompile(`^(?:текущая |действующая )?клиентская база(?: \([^()]*\))?$`)
var countLabel = regexp.MustCompile(`^(?:число|количество|объем|база|поток) (?:подходящих |целевых )?(клиентов|операций|сделок|документов|заявок|контактов|обращений|платежей|договоров)$`)

func quantityConflicts(book Book) []Finding {
	index := book.Index()
	adjacent := func(ref Ref, dx int) Cell {
		x, y, _ := excelize.CellNameToCoordinates(ref.Cell)
		name, _ := excelize.CoordinatesToCellName(x+dx, y)
		return index[Ref{ref.Sheet, name}]
	}
	var out []Finding
	for _, total := range book.Cells {
		if total.Formula == "" || total.Fault != "" || total.FormulaUnreadable {
			continue
		}
		expr := strings.ToUpper(strings.NewReplacer("$", "", " ", "").Replace(total.Formula))
		if !productOnly.MatchString(expr) {
			continue
		}
		for _, side := range []int{-1, 1} {
			note := adjacent(total.Ref, side)
			if note.Formula != "" {
				continue
			}
			text := matrixText(note.Value)
			matches := statedVolume.FindAllStringSubmatch(text, 2)
			if len(matches) != 1 {
				continue
			}
			match := matches[0]
			unit := match[3]
			scale := int64(1)
			switch strings.TrimSuffix(match[2], ".") {
			case "тыс":
				scale = 1000
			case "млн":
				scale = 1000000
			}
			stated, _ := strconv.ParseInt(strings.ReplaceAll(match[1], " ", ""), 10, 64)
			stated *= scale
			var operand, label Cell
			hits := 0
			for _, addr := range formulaAddress.FindAllString(expr, -1) {
				v := index[Ref{total.Sheet, addr}]
				if v.Cell == "" {
					continue
				}
				for _, direction := range []int{-1, 1} {
					l := adjacent(v.Ref, direction)
					if l.Formula != "" || l.Ref == note.Ref {
						continue
					}
					name := matrixText(l.Value)
					parts := countLabel.FindStringSubmatch(name)
					if (len(parts) > 1 && parts[1] == unit) || (unit == "клиентов" && clientBaseLabel.MatchString(strings.TrimSuffix(name, ", клиентов"))) {
						hits++
						operand, label = v, l
					}
				}
			}
			if hits != 1 || operand.Fault != "" || operand.FormulaUnreadable || len(operand.Number) > 64 {
				continue
			}
			n, ok := new(big.Rat).SetString(operand.Number)
			if !ok || !n.IsInt() || !n.Num().IsInt64() {
				continue
			}
			actual := n.Num().Int64()
			if actual < 0 || actual >= stated-scale/2 && actual <= stated+scale/2 {
				continue
			}
			// Automatic return requires a clear link between the note and this
			// calculation. A possible alternative scenario goes to the reviewer.
			severity, outcome := "clarification", "missing"
			prefix, _, _ := strings.Cut(text, "(")
			if prefix == "" || strings.TrimSpace(prefix) == "база расчета" || strings.HasSuffix(strings.TrimSpace(prefix), "действующую базу клиентов") || strings.TrimSpace(prefix) == "проверка базы" {
				severity, outcome = "blocker", "error"
			}
			out = append(out, Finding{Rule: "arithmetic", MethodRule: "F01", Outcome: outcome, Severity: severity,
				Explanation: fmt.Sprintf("В %s указано %d %s. Формула %s использует %s (%d %s).", note.Cell, stated, unit, total.Cell, operand.Cell, actual, unit),
				Evidence:    []Ref{note.Ref, total.Ref, operand.Ref, label.Ref}, Action: "Сверьте объём в описании и формуле. Если это разные сценарии, укажите, к какому относится каждый объём."})
		}
	}
	return out
}

// A claim about residual work needs an actual quotation from a cited note.
func hasSourceQuote(book Book, f Finding) bool {
	index := book.Index()
	_, tail, found := strings.Cut(f.Explanation, "«")
	for found {
		quote, rest, end := strings.Cut(tail, "»")
		if !end {
			return false
		}
		if len(strings.Fields(quote)) >= 3 {
			for _, r := range f.Evidence {
				c := index[r]
				if c.Formula == "" && strings.Contains(c.Value, quote) {
					return true
				}
			}
		}
		_, tail, found = strings.Cut(rest, "«")
	}
	return false
}
