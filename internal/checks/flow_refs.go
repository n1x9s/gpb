package checks

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/n1x9s/gpb/internal/domain"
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

// Compare an explicitly stated population with the population actually
// multiplied in a risk estimate. Never infer the correct side of the conflict.
var statedClients = regexp.MustCompile(`(?i)(?:^|[(])\s*([0-9]{1,9})\s*тыс\.?\s+(?:условных\s+)?клиентов\s*(?:$|[)])`)
var productOnly = regexp.MustCompile(`^=?[A-Z]{1,3}[1-9][0-9]*(?:\*[A-Z]{1,3}[1-9][0-9]*)+$`)

func populationConflict(book Book, estimates []domain.Estimate) *Finding {
	index := book.Index()
	adjacent := func(ref Ref) Cell {
		x, y, _ := excelize.CellNameToCoordinates(ref.Cell)
		name, _ := excelize.CoordinatesToCellName(x+1, y)
		return index[Ref{ref.Sheet, name}]
	}
	for _, estimate := range estimates {
		if estimate.Kind != "risk_limit" {
			continue
		}
		i := strings.LastIndexByte(estimate.Source, '!')
		if i <= 0 {
			continue
		}
		total := index[Ref{estimate.Source[:i], estimate.Source[i+1:]}]
		expr := strings.ToUpper(strings.NewReplacer("$", "", " ", "").Replace(total.Formula))
		if !productOnly.MatchString(expr) {
			continue
		}
		note := adjacent(total.Ref)
		match := statedClients.FindStringSubmatch(note.Value)
		if match == nil {
			continue
		}
		stated, _ := strconv.ParseInt(match[1], 10, 64)
		for _, addr := range formulaAddress.FindAllString(expr, -1) {
			ref := Ref{total.Sheet, addr}
			label := adjacent(ref)
			if !strings.Contains(strings.ToLower(label.Value), "клиентская база") {
				continue
			}
			raw := index[ref].Number
			if len(raw) > 64 {
				continue
			}
			n, ok := new(big.Rat).SetString(raw)
			if !ok || !n.IsInt() || !n.Num().IsInt64() {
				continue
			}
			actual := n.Num().Int64()
			if actual < 0 || (actual >= stated*1000-500 && actual <= stated*1000+500) {
				continue
			}
			return &Finding{Rule: "arithmetic", Outcome: "error", Explanation: fmt.Sprintf("В %s указано %d тыс. клиентов. Формула %s использует %s (%d клиентов). Расходятся исходные данные.", note.Cell, stated, total.Cell, addr, actual), Evidence: []Ref{note.Ref, total.Ref, ref, label.Ref}, Action: "Уточните численность клиентской базы и приведите к одному значению описание и расчёт."}
		}
	}
	return nil
}

func sameConflict(f, issue Finding) bool {
	seen := map[Ref]bool{}
	for _, v := range f.Evidence {
		seen[v] = true
	}
	return seen[issue.Evidence[0]] && seen[issue.Evidence[2]]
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
