package domain

type Direction struct {
	Name      string `json:"name"`
	Code      string `json:"code"`
	Lead      string `json:"lead"`
	Active    bool   `json:"active"`
	Revision  int64  `json:"revision"`
	CanEdit   bool   `json:"can_edit"`
	CanAssign bool   `json:"can_assign"`
}
type Directory struct {
	Items     []Direction `json:"items"`
	CanCreate bool        `json:"can_create"`
}
type DirectionInput struct {
	Name     string `json:"name"`
	Code     string `json:"code"`
	Lead     string `json:"lead"`
	Active   *bool  `json:"active"`
	Revision *int64 `json:"expected_revision"`
}
type Quarter struct {
	Quarter        int    `json:"quarter"`
	Income         *int64 `json:"income"`
	Payroll        *int64 `json:"payroll"`
	Infrastructure *int64 `json:"infrastructure"`
	Equipment      *int64 `json:"equipment"`
	Hiring         *int64 `json:"hiring"`
}
type Plan struct {
	Task       string    `json:"task_id"`
	Team       string    `json:"team"`
	Source     string    `json:"source"`
	LaunchYear int       `json:"launch_year"`
	EffectYear int       `json:"effect_year"`
	Quarters   []Quarter `json:"quarters"`
}
type PlanInput struct {
	Plan
	Revision *int64 `json:"expected_revision"`
}
type PlanView struct {
	Period    *EffectPeriod     `json:"period,omitempty"`
	CanEdit   bool              `json:"can_edit"`
	Plan      *Plan             `json:"plan"`
	History   []PlanRevision    `json:"history"`
	Estimates []Estimate        `json:"estimates"`
	Imported  []ImportedAmounts `json:"imported"`
}

// Estimate preserves the workbook's decimal precision and native unit.
// It never participates in kopeck totals or the quarterly financial plan.
type Estimate struct {
	Kind    string `json:"kind"`
	Amount  string `json:"amount"`
	Unit    string `json:"unit"`
	Period  string `json:"period"`
	Source  string `json:"source"`
	Label   string `json:"label"`
	Warning string `json:"warning"`
}

type ImportedAmounts struct {
	ConditionalUnits bool   `json:"conditional_units"`
	Period           string `json:"period"`
	Income           int64  `json:"income"`
	Expense          int64  `json:"expense"`
	IncomeSource     string `json:"income_source"`
	Savings          *int64 `json:"savings,omitempty"`
	SavingsSource    string `json:"savings_source,omitempty"`
	ExpenseSource    string `json:"expense_source"`
}
type PlanRevision struct {
	Plan
	Actor    string `json:"actor"`
	Revision int64  `json:"revision"`
	Version  int    `json:"version_no"`
}

type Measurement struct {
	Source  string `json:"source"`
	Details string `json:"details"`
	Kopecks *int64 `json:"kopecks"`
}
type EffectPeriod struct {
	Measurement   *Measurement `json:"measurement,omitempty"`
	Kind          string       `json:"kind,omitempty"`
	SuggestedKind string       `json:"suggested_kind,omitempty"`
	CanEdit       bool         `json:"can_edit"`
	Confirmed     int          `json:"confirmed,omitempty"`
	Suggested     int          `json:"suggested,omitempty"`
	Source        string       `json:"source,omitempty"`
	Excel         string       `json:"excel,omitempty"`
	Model         string       `json:"model,omitempty"`
}
type PeriodInput struct {
	Measurement *Measurement `json:"measurement,omitempty"`
	Kind        string       `json:"kind"`
	Task        string       `json:"task_id"`
	Revision    *int64       `json:"expected_revision"`
	Year        int          `json:"effect_year"`
}
