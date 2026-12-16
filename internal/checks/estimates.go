package checks

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

var estimateAmount = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,12})?$`)
var estimateCell = regexp.MustCompile(`^[A-Z]{1,3}[1-9][0-9]{0,6}$`)

type estimateArea struct {
	Sheet     string `json:"sheet"`
	Range     string `json:"range"`
	Confirmed bool   `json:"confirmed"`
}

// Only accept a single source cell inside a confirmed range. Sources are
// worksheet references, never the text of a formula or a user-supplied URL.
func withinEstimateAreas(source string, areas []estimateArea) bool {
	sep := strings.LastIndexByte(source, '!')
	if sep <= 0 || !estimateCell.MatchString(source[sep+1:]) {
		return false
	}
	col, row, err := excelize.CellNameToCoordinates(source[sep+1:])
	if err != nil {
		return false
	}
	for _, a := range areas {
		if !a.Confirmed || a.Sheet != source[:sep] {
			continue
		}
		start, end, ok := strings.Cut(a.Range, ":")
		if !ok {
			end = start
		}
		left, top, e1 := excelize.CellNameToCoordinates(start)
		right, bottom, e2 := excelize.CellNameToCoordinates(end)
		if e1 == nil && e2 == nil && left <= col && col <= right && top <= row && row <= bottom {
			return true
		}
	}
	return false
}

func validateEstimates(raw, resolved json.RawMessage) error {
	var rows []map[string]string
	var areas []estimateArea
	if json.Unmarshal(raw, &rows) != nil || len(rows) == 0 || len(rows) > 80 || json.Unmarshal(resolved, &areas) != nil {
		return fmt.Errorf("invalid estimates")
	}
	limits := map[string]int{"kind": 16, "amount": 29, "unit": 64, "period": 100, "source": 160, "label": 300, "warning": 600}
	seen := map[string]bool{}
	for _, row := range rows {
		if len(row) != len(limits) {
			return fmt.Errorf("invalid estimate field set")
		}
		for key, limit := range limits {
			v := row[key]
			if strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) || utf8.RuneCountInString(v) > limit {
				return fmt.Errorf("invalid estimate %s", key)
			}
		}
		switch row["kind"] {
		case "resource", "potential_income", "risk_limit":
		default:
			return fmt.Errorf("unknown estimate kind")
		}
		source := row["source"]
		if !estimateAmount.MatchString(row["amount"]) || seen[source] || !withinEstimateAreas(source, areas) {
			return fmt.Errorf("invalid estimate amount or source")
		}
		seen[source] = true
	}
	return nil
}
