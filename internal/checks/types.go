package checks

import (
	"fmt"
	"strings"
)

const MethodVersion = "alliance-2025/registry-1"

type Card struct {
	ID              string `json:"id,omitempty"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	Department      string `json:"department"`
	Stage           string `json:"stage"`
	Process         string `json:"process,omitempty"`
	ExpectedOutcome string `json:"expected_outcome,omitempty"`
}

func (c *Card) Validate() error {
	c.Title = strings.TrimSpace(c.Title)
	c.Description = strings.TrimSpace(c.Description)
	c.Department = strings.TrimSpace(c.Department)
	if c.Title == "" || c.Description == "" || c.Department == "" {
		return fmt.Errorf("заполните название, описание задачи и подразделение")
	}
	if len([]rune(c.Title)) > 250 || len([]rune(c.Department)) > 160 || len([]rune(c.Description)) > 4000 || len([]rune(c.Process)) > 1000 || len([]rune(c.ExpectedOutcome)) > 1000 {
		return fmt.Errorf("слишком длинное поле карточки")
	}
	switch c.Stage {
	case "idea", "pilot", "implemented":
	default:
		return fmt.Errorf("stage должен быть idea, pilot или implemented")
	}
	return nil
}

type Problem struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Temporary bool   `json:"-"`
}

func (p *Problem) Error() string            { return p.Message }
func Invalid(code, message string) *Problem { return &Problem{Code: code, Message: message} }

type Ref struct {
	Sheet string `json:"sheet"`
	Cell  string `json:"cell"`
}
type Cell struct {
	Ref
	Value             string `json:"value,omitempty"`
	Formula           string `json:"formula,omitempty"`
	Number            string `json:"number,omitempty"`
	Fault             string `json:"excel_error,omitempty"`
	FormulaUnreadable bool   `json:"formula_unreadable,omitempty"`
}
type Book struct {
	SHA256 string   `json:"sha256,omitempty"`
	Sheets []string `json:"sheets"`
	Cells  []Cell   `json:"cells"`
}

type Match struct {
	ID     string `json:"initiative_id"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	URL    string `json:"url"`
}
type Novelty struct {
	Source      string       `json:"source"`
	Comparisons []Comparison `json:"comparisons,omitempty"`
	Status      string       `json:"status"`
	Compared    int          `json:"compared"`
	Matches     []Match      `json:"matches"`
}
type Comparison struct {
	ID      string `json:"initiative_id"`
	Similar bool   `json:"similar"`
	Reason  string `json:"reason"`
}
type Finding struct {
	ID          string `json:"finding_id,omitempty"`
	Pages       string `json:"pdf_pages,omitempty"`
	Rule        string `json:"rule"`
	Outcome     string `json:"outcome"`
	Explanation string `json:"explanation"`
	Evidence    []Ref  `json:"evidence"`
	Action      string `json:"next_action,omitempty"`
}
type AmountSource struct {
	Ref
	Unit   string `json:"unit"`
	Period string `json:"period"`
	Kind   string `json:"kind"`
}
type Amount struct {
	AmountSource
	Kopecks int64 `json:"kopecks"`
}
type Finance struct {
	Source         string          `json:"source"`
	Reconciliation *Reconciliation `json:"reconciliation,omitempty"`
	Status         string          `json:"status"`
	Label          string          `json:"label"`
	Method         string          `json:"method"`
	Checks         []Finding       `json:"checks"`
	Amount         *Amount         `json:"amount"`
}
