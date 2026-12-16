package checks

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/xuri/excelize/v2"
)

// Only the fields in this projection can leave the registry. In particular,
// no raw extraction, discovery, file hash, run ids or discarded candidates.
type financeArea struct {
	Sheet      string `json:"sheet"`
	Range      string `json:"range"`
	Confirmed  bool   `json:"confirmed"`
	Provenance string `json:"provenance"`
}
type financeSource struct {
	ID         string `json:"id"`
	Value      any    `json:"value"`
	Unit       string `json:"unit,omitempty"`
	Period     string `json:"period,omitempty"`
	Provenance string `json:"provenance"`
	Confirmed  bool   `json:"confirmed"`
	Resolves   *struct {
		Sheet      string `json:"sheet"`
		Coordinate string `json:"coordinate"`
	} `json:"resolves,omitempty"`
}
type financeChoice struct {
	Selected   string   `json:"selected_id,omitempty"`
	Composite  []string `json:"selected_ids,omitempty"`
	Rejected   []string `json:"-"`
	Reason     string   `json:"reason,omitempty"`
	Provenance string   `json:"provenance,omitempty"`
}
type financeContext struct {
	Conditional bool `json:"conditional_units"`
	Initiative  struct {
		Name       string `json:"name"`
		Confirmed  bool   `json:"confirmed"`
		Provenance string `json:"provenance"`
	} `json:"initiative"`
	Areas       []financeArea              `json:"areas"`
	Profile     string                     `json:"profile,omitempty"`
	Methodology map[string]any             `json:"methodology,omitempty"`
	Sources     map[string][]financeSource `json:"context_sources,omitempty"`
	Selection   map[string]financeChoice   `json:"selection,omitempty"`
	Imported    []domain.ImportedAmounts   `json:"imported,omitempty"`
	Estimates   []domain.Estimate          `json:"estimates,omitempty"`
}

var conditionalUnits = regexp.MustCompile(`(?i)(?:условн[а-яё]*[\s\x{00a0}]+(?:ден[а-яё]*\.?|единиц[а-яё]*)|(?:^|[^а-яё])у\.\s*е\.)`)

// ConditionalUnits checks the original workbook before scoping. A disclosure
// on a cover sheet still applies to a selected table marked in rubles.
func (book Book) ConditionalUnits() bool {
	for _, cell := range book.Cells {
		if conditionalUnits.MatchString(cell.Value) {
			return true
		}
	}
	return false
}

// FinanceBook scopes both the model request and the evidence index used to
// check the reply. A failed binding must never return the original book.
func FinanceBook(book Book, in PrecheckInput, public, packet json.RawMessage) (Book, error) {
	invalid := Invalid("invalid_finance_input", "Не удалось сопоставить расчёт с подтверждёнными областями. Повторите предварительную проверку.")
	if !isSHA256(in.SourceSHA256) || book.SHA256 != in.SourceSHA256 || in.TaskID == "" || in.InitiativeID == "" || in.VersionID == "" || in.ContextVersion == "" {
		return Book{}, invalid
	}
	top, ok := decodeObject(public)
	if !ok || !isJSONNull(top["error"]) || !isJSONArray(top["questions"]) {
		return Book{}, invalid
	}
	var questions []json.RawMessage
	if json.Unmarshal(top["questions"], &questions) != nil || len(questions) != 0 {
		return Book{}, invalid
	}
	for k, expected := range map[string]string{"schema_version": "precheck-1.0", "adapter_schema_version": "adapter-1.0", "status": "ready_for_ai", "initiative_id": in.InitiativeID, "version_id": in.VersionID, "source_sha256": in.SourceSHA256, "task_id": in.TaskID, "context_version": in.ContextVersion} {
		var got string
		if !decodeString(top[k], &got) || got != expected {
			return Book{}, invalid
		}
	}
	var rules string
	if !decodeString(top["rules_version"], &rules) || rules == "" || validateAIInput(packet, in, rules) != nil {
		return Book{}, invalid
	}

	var data struct {
		financeContext
		Schema     string        `json:"schema_version"`
		Resolved   []financeArea `json:"resolved_areas"`
		Extraction struct {
			Sheets []struct {
				Name       string `json:"name"`
				Visibility string `json:"visibility"`
				Cells      []struct {
					Coordinate   string `json:"coordinate"`
					HiddenRow    bool   `json:"hidden_row"`
					HiddenColumn bool   `json:"hidden_column"`
				} `json:"cells"`
			} `json:"sheets"`
		} `json:"extraction"`
		SelectedFields map[string]struct {
			Source struct {
				ID string `json:"id"`
			} `json:"source"`
		} `json:"selected_fields"`
	}
	dec := json.NewDecoder(bytes.NewReader(packet))
	dec.UseNumber()
	if dec.Decode(&data) != nil || !data.Initiative.Confirmed || strings.TrimSpace(data.Initiative.Name) == "" || strings.TrimSpace(data.Initiative.Provenance) == "" {
		return Book{}, invalid
	}
	var req struct {
		Initiative struct {
			Scope struct {
				Mode       string `json:"mode"`
				Confirmed  bool   `json:"confirmed"`
				Provenance string `json:"provenance"`
			} `json:"scope"`
		} `json:"initiative"`
		Selection map[string]struct {
			Rejected []string `json:"rejected_ids"`
		} `json:"selection"`
	}
	if json.Unmarshal(in.Context, &req) != nil {
		return Book{}, invalid
	}
	if data.Schema == "ai-input-2.0" {
		scope := req.Initiative.Scope
		if len(data.Areas) == 0 && !(scope.Confirmed && scope.Mode == "whole_workbook" && strings.TrimSpace(scope.Provenance) != "") {
			return Book{}, invalid
		}
		data.Areas = data.Resolved
	} else {
		data.Selection = make(map[string]financeChoice)
		for key, field := range data.SelectedFields {
			data.Selection[key] = financeChoice{Selected: field.Source.ID}
		}
	}
	if len(data.Areas) == 0 || len(data.Areas) > 256 {
		return Book{}, invalid
	}
	// Intersect the original Go workbook with visible Python cells and the
	// authorized ranges. The parser packet itself is not a source of cell text.
	visible := make(map[Ref]bool)
	for _, sheet := range data.Extraction.Sheets {
		if sheet.Visibility != "visible" {
			continue
		}
		for _, c := range sheet.Cells {
			if !c.HiddenRow && !c.HiddenColumn {
				visible[Ref{sheet.Name, c.Coordinate}] = true
			}
		}
	}
	for k, choice := range req.Selection {
		c := data.Selection[k]
		c.Rejected = choice.Rejected
		if data.Selection == nil {
			return Book{}, invalid
		}
		data.Selection[k] = c
	}
	selected, ok := data.restrictSources(visible)
	if !ok {
		return Book{}, invalid
	}
	// Existing versions may have been stored before the SUM calculation fix.
	book.Cells = append([]Cell(nil), book.Cells...)
	if len(reconcileRanges(book.Cells)) != 0 {
		return Book{}, Invalid("stale_range_values", "Итоги диапазонов изменились после обновления расчёта. Загрузите файл заново для пересчёта зависимых формул.")
	}
	data.Conditional = book.ConditionalUnits()
	for i := range data.Imported {
		data.Imported[i].ConditionalUnits = data.Conditional
	}
	var scoped Book
	index := map[string]bool{}
	type bounds struct {
		left, top, right, bottom int
		found                    bool
	}
	limits := make([]bounds, len(data.Areas))
	for i, a := range data.Areas {
		if !a.Confirmed || strings.TrimSpace(a.Provenance) == "" {
			return Book{}, invalid
		}
		start, end, hasEnd := strings.Cut(a.Range, ":")
		if !hasEnd {
			end = start
		}
		left, top, e1 := excelize.CellNameToCoordinates(start)
		right, bottom, e2 := excelize.CellNameToCoordinates(end)
		if e1 != nil || e2 != nil || left > right || top > bottom {
			return Book{}, invalid
		}
		limits[i] = bounds{left, top, right, bottom, false}
	}

	used := map[string]bool{}
	for _, cell := range book.Cells {
		if !visible[cell.Ref] {
			continue
		}
		col, row, err := excelize.CellNameToCoordinates(cell.Cell)
		if err != nil {
			return Book{}, invalid
		}
		include := false
		for i, a := range data.Areas {
			b := &limits[i]
			if a.Sheet == cell.Sheet && b.left <= col && col <= b.right && b.top <= row && row <= b.bottom {
				b.found = true
				include = true
			}
		}
		if !include {
			continue
		}
		if !used[cell.Sheet] {
			scoped.Sheets = append(scoped.Sheets, cell.Sheet)
			used[cell.Sheet] = true
		}
		if strings.ContainsAny(strings.ReplaceAll(cell.Formula, "#REF!", ""), "![") {
			// Cross-sheet and external references can disclose names or cached
			// values outside the selected calculation.
			cell = Cell{Ref: cell.Ref, FormulaUnreadable: true}
		} else {
			index[cell.Ref.String()] = true
		}
		scoped.Cells = append(scoped.Cells, cell)
	}
	for _, b := range limits {
		if !b.found {
			return Book{}, invalid
		}
	}
	for _, src := range selected {
		if !index[src] {
			return Book{}, invalid
		}
	}
	for _, e := range data.Estimates {
		if !index[e.Source] {
			return Book{}, invalid
		}
	}
	if !boundMoney(data.Imported, index, in.Context) {
		return Book{}, invalid
	}
	data.Methodology = financeMethodology(data.Methodology)
	compact, err := json.Marshal(data.financeContext)
	if err != nil || len(compact) > 64<<10 {
		return Book{}, invalid
	}
	scoped.PrecheckContext = compact
	return scoped, nil
}

// The adapter normalizes explicit cell overrides and missing money answers
// into the imported rows. Reject a detached/changed row without forwarding
// unselected or superseded answers from the original form.
func boundMoney(rows []domain.ImportedAmounts, index map[string]bool, raw json.RawMessage) bool {
	var req struct {
		Cells *struct {
			Sheet     string `json:"sheet"`
			Income    string `json:"income"`
			Expense   string `json:"expense"`
			Confirmed bool   `json:"confirmed"`
		} `json:"money_cells"`
		Answers map[string]struct {
			Source string          `json:"source"`
			Value  json.RawMessage `json:"value"`
		} `json:"money_answers"`
	}
	if json.Unmarshal(raw, &req) != nil {
		return false
	}
	if req.Cells != nil && (!req.Cells.Confirmed || len(rows) != 1 || req.Cells.Income == "" && req.Cells.Expense == "") {
		return false
	}
	for _, row := range rows {
		check := func(key, source, coord string, amount int64) bool {
			if strings.HasPrefix(source, "Инициатор: ") {
				if coord != "" {
					return false
				}
				name := key
				if row.Period != "Период не указан" {
					name += ":" + row.Period
				}
				answer, ok := req.Answers[name]
				if !ok || strings.TrimSpace(answer.Source) == "" || source != "Инициатор: "+strings.TrimSpace(answer.Source) {
					return false
				}
				value := string(answer.Value)
				if strings.HasPrefix(value, "\"") {
					if !decodeString(answer.Value, &value) {
						return false
					}
					value = strings.NewReplacer(",", ".", " ", "", "\u00a0", "").Replace(strings.TrimSpace(value))
				}
				n, valid := kopecks(value, 100)
				if key == "expense" && n < 0 {
					n = -n
				}
				return valid && n == amount
			}
			for _, suffix := range []string{" (кеш формулы)", " (выбор инициатора)", " (выбор инициатора, кеш формулы)"} {
				source = strings.TrimSuffix(source, suffix)
			}
			return index[source] && (coord == "" || source == req.Cells.Sheet+"!"+strings.ToUpper(strings.ReplaceAll(coord, "$", "")))
		}
		income, expense := "", ""
		if req.Cells != nil {
			income, expense = req.Cells.Income, req.Cells.Expense
		}
		if row.Savings != nil && (strings.HasPrefix(row.SavingsSource, "Инициатор: ") || !check("savings", row.SavingsSource, "", *row.Savings)) {
			return false
		}
		if !check("income", row.IncomeSource, income, row.Income) || !check("expense", row.ExpenseSource, expense, row.Expense) {
			return false
		}
	}
	return true
}

func (c *financeContext) restrictSources(visible map[Ref]bool) ([]string, bool) {
	var refs []string
	external := make(map[string]map[string]bool)
	for key, choice := range c.Selection {
		ids := choice.Composite
		if choice.Selected != "" {
			ids = []string{choice.Selected}
		}
		if len(ids) == 0 {
			return nil, false
		}
		external[key] = make(map[string]bool)
		for i, id := range append(ids, choice.Rejected...) {
			chosen := i < len(ids)
			if strings.HasPrefix(id, "context:") {
				if chosen {
					external[key][strings.TrimPrefix(id, "context:")] = true
				}
				continue
			}
			var parts []string
			if !strings.HasPrefix(id, "file:") || json.Unmarshal([]byte(strings.TrimPrefix(id, "file:")), &parts) != nil || len(parts) != 3 {
				return nil, false
			}
			ref := Ref{parts[0], parts[2]}
			if chosen {
				refs = append(refs, ref.String(), Ref{parts[0], parts[1]}.String())
			} else {
				delete(visible, ref)
			}
		}
	}
	for key, sources := range c.Sources {
		var keep []financeSource
		for _, src := range sources {
			if allowed, restricted := external[key]; restricted && !allowed[src.ID] {
				continue
			}
			if len(sources) > 1 && external[key] == nil {
				return nil, false
			}
			if !src.Confirmed || strings.TrimSpace(src.Provenance) == "" {
				return nil, false
			}
			switch src.Value.(type) {
			case string, json.Number:
			default:
				return nil, false
			}
			if src.Resolves != nil {
				// A user substitution deliberately supersedes a rejected cell.
				// Keep its address but never restore the rejected value.
				areas := make([]estimateArea, len(c.Areas))
				for i, a := range c.Areas {
					areas[i] = estimateArea{Sheet: a.Sheet, Range: a.Range, Confirmed: a.Confirmed}
				}
				if !withinEstimateAreas(Ref{src.Resolves.Sheet, src.Resolves.Coordinate}.String(), areas) {
					return nil, false
				}
			}
			keep = append(keep, src)
			delete(external[key], src.ID)
		}
		if len(keep) == 0 {
			delete(c.Sources, key)
		} else {
			c.Sources[key] = keep
		}
	}
	for _, pending := range external {
		if len(pending) > 0 {
			return nil, false
		}
	}
	return refs, true
}

func financeMethodology(m map[string]any) map[string]any {
	pick := func(src map[string]any, fields string) map[string]any {
		out := map[string]any{}
		for _, k := range strings.Fields(fields) {
			switch src[k].(type) {
			case string, bool:
				out[k] = src[k]
			}
		}
		return out
	}
	out := pick(m, "confirmed version provenance method baseline process_scope attribution_source period currency financial_basis assessment_type evidence formula_source financial_realization_source")
	if coverage, ok := m["coverage"].(map[string]any); ok {
		out["coverage"] = pick(coverage, "confirmed provenance mode")
	}
	if components, ok := m["components"].(map[string]any); ok {
		clean := map[string]any{}
		for _, k := range []string{"income_delta", "expense_reduction", "incremental_cost"} {
			if v, ok := components[k].(map[string]any); ok {
				clean[k] = pick(v, "confirmed status provenance reason")
			}
		}
		if len(clean) > 0 {
			out["components"] = clean
		}
	}
	return out
}
