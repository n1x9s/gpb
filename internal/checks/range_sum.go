package checks

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

var simpleSum = regexp.MustCompile(`(?i)^=?([+-]?)SUM\(\$?([A-Z]{1,3})\$?([0-9]+):\$?([A-Z]{1,3})\$?([0-9]+)\)$`)

// Excelize can silently omit a formula cell when evaluating it inside SUM,
// even when evaluating the same cell on its own succeeds. For local numeric
// ranges use the individual values. Do this before projecting the selection:
// omitted/hidden inputs must never be treated as zero by a partial sum.
func reconcileRanges(cells []Cell) []int {
	var changed []int
	index := make(map[Ref]int, len(cells))
	for i, c := range cells {
		index[c.Ref] = i
	}
	state := make([]byte, len(cells))
	budget := maxCells * 20
	var number func(int, int) (float64, bool)
	number = func(i, depth int) (float64, bool) {
		c := &cells[i]
		if depth > 64 || c.Fault != "" || c.FormulaUnreadable || state[i] == 1 || state[i] == 3 {
			return 0, false
		}
		if state[i] == 0 && c.Formula != "" {
			m := simpleSum.FindStringSubmatch(strings.TrimSpace(c.Formula))
			if m != nil {
				state[i] = 1
				x, y, a := excelize.CellNameToCoordinates(m[2] + m[3])
				u, v, b := excelize.CellNameToCoordinates(m[4] + m[5])
				if a != nil || b != nil || x > u || y > v || (u-x+1)*(v-y+1) > budget {
					state[i] = 3
					return 0, false
				}
				budget -= (u - x + 1) * (v - y + 1)
				var total float64
				for row := y; row <= v; row++ {
					for col := x; col <= u; col++ {
						name, _ := excelize.CoordinatesToCellName(col, row)
						k, exists := index[Ref{c.Sheet, name}]
						if !exists {
							continue
						}
						n, valid := number(k, depth+1)
						if !valid {
							state[i] = 3
							return 0, false
						}
						total += n
					}
				}
				if m[1] == "-" {
					total = -total
				}
				if math.IsInf(total, 0) || math.IsNaN(total) {
					state[i] = 3
					return 0, false
				}
				next := strconv.FormatFloat(total, 'g', 15, 64)
				old, err := strconv.ParseFloat(c.Number, 64)
				if err != nil || math.Abs(old-total) > 1e-13*math.Max(1, math.Abs(total)) {
					changed = append(changed, i)
					c.Value = next
				}
				c.Number = next
			}
			state[i] = 2
		}
		n, e := strconv.ParseFloat(c.Number, 64)
		return n, e == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	for i := range cells {
		if cells[i].Formula != "" {
			number(i, 0)
		}
	}
	return changed
}

// Only recalculate dependants of a corrected total. In particular, keep the
// cached results of unrelated Excel functions the library cannot evaluate.
var dependency = regexp.MustCompile(`\b([A-Z]{1,3}[1-9][0-9]*)(?::([A-Z]{1,3}[1-9][0-9]*))?\b`)

func refreshRanges(f *excelize.File, cells []Cell) bool {
	budget := maxCells * 20
	dependants := map[Ref][]int{}
	for pass := 0; pass < 6; pass++ {
		changed := reconcileRanges(cells)
		if len(changed) == 0 {
			return true
		}
		if pass == 0 {
			for i, c := range cells {
				if c.Formula == "" || simpleSum.MatchString(strings.TrimSpace(c.Formula)) {
					continue
				}
				if strings.Contains(c.Formula, "!") {
					dependants[Ref{}] = append(dependants[Ref{}], i)
					continue
				}
				expr := strings.ToUpper(strings.NewReplacer("$", "", " ", "").Replace(c.Formula))
				for _, m := range dependency.FindAllStringSubmatch(expr, -1) {
					if m[2] == "" {
						r := Ref{c.Sheet, m[1]}
						dependants[r] = append(dependants[r], i)
						continue
					}
					x, y, a := excelize.CellNameToCoordinates(m[1])
					u, v, b := excelize.CellNameToCoordinates(m[2])
					if a != nil || b != nil || x > u || y > v || (u-x+1)*(v-y+1) > budget {
						dependants[Ref{}] = append(dependants[Ref{}], i)
						continue
					}
					budget -= (u - x + 1) * (v - y + 1)
					for col := x; col <= u; col++ {
						for row := y; row <= v; row++ {
							axis, _ := excelize.CoordinatesToCellName(col, row)
							r := Ref{c.Sheet, axis}
							dependants[r] = append(dependants[r], i)
						}
					}
				}
			}
		}
		queue := append([]int(nil), dependants[Ref{}]...)
		for _, i := range changed {
			c := cells[i]
			n, err := strconv.ParseFloat(c.Number, 64)
			if err != nil || f.SetCellFloat(c.Sheet, c.Cell, n, -1, 64) != nil {
				return false
			}
			queue = append(queue, dependants[c.Ref]...)
		}
		seen := map[int]bool{}
		for len(queue) > 0 {
			i := queue[0]
			queue = queue[1:]
			if seen[i] {
				continue
			}
			seen[i] = true
			c := &cells[i]
			queue = append(queue, dependants[c.Ref]...)
			if c.Fault != "" {
				continue
			}
			if canRecalculate(c.Formula) {
				raw, err := f.CalcCellValue(c.Sheet, c.Cell, excelize.Options{RawCellValue: true})
				if _, parseErr := strconv.ParseFloat(raw, 64); err == nil && parseErr == nil {
					c.Number = raw
					c.Value = raw
					continue
				}
			}
			c.Number = ""
			c.FormulaUnreadable = true
		}
	}
	return false
}
