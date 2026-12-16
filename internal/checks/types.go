package checks

import "encoding/json"

const MethodVersion = "alliance-2025/registry-5"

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
	PrecheckContext json.RawMessage `json:"precheck_context,omitempty"`
	SHA256          string          `json:"sha256,omitempty"`
	Sheets          []string        `json:"sheets"`
	Cells           []Cell          `json:"cells"`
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
	series      Ref
	metric      string
	MethodRule  string `json:"method_rule,omitempty"`
	VerifiedBy  string `json:"verified_by,omitempty"`
	Severity    string `json:"severity,omitempty"`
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
	AutoReturned   bool            `json:"auto_returned,omitempty"`
	Source         string          `json:"source"`
	Reconciliation *Reconciliation `json:"reconciliation,omitempty"`
	Status         string          `json:"status"`
	Label          string          `json:"label"`
	Method         string          `json:"method"`
	Checks         []Finding       `json:"checks"`
	Amount         *Amount         `json:"amount"`
}
