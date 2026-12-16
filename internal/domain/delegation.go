package domain

import "time"

type Delegation struct {
	ID        string     `json:"id"`
	From      string     `json:"from"`
	To        string     `json:"to"`
	Role      string     `json:"role"`
	Scope     string     `json:"scope"`
	Start     time.Time  `json:"start"`
	End       time.Time  `json:"end"`
	Timezone  string     `json:"timezone"`
	Reason    string     `json:"reason"`
	RevokedAt *time.Time `json:"revoked_at"`
}
type NewDelegation struct {
	To       string    `json:"to"`
	Role     string    `json:"role"`
	Scope    string    `json:"scope"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Timezone string    `json:"timezone"`
	Reason   string    `json:"reason"`
}
type ObserverUpdate struct {
	Items    []string `json:"items"`
	Revision *int64   `json:"expected_revision"`
}
type InitiativeAccess struct {
	Owner     bool
	CanReview bool
	Observer  bool
}

func (a InitiativeAccess) Sensitive(u User) bool { return a.Owner || a.CanReview || u.Role == Admin }
func (a InitiativeAccess) Visible(u User) bool {
	return a.Sensitive(u) || a.Observer || u.Role == Manager
}
func (a InitiativeAccess) ObserverOnly(u User) bool {
	return a.Observer && !a.Sensitive(u) && u.Role != Manager
}
