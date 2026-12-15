package domain

import "time"

type RoleTransferInput struct {
	Role     string `json:"role"`
	TargetID string `json:"target_id"`
	Reason   string `json:"reason"`
	Revision *int64 `json:"expected_revision"`
}

type RoleTransfer struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"`
	FromID    string    `json:"from_id"`
	ToID      string    `json:"to_id"`
	Reason    string    `json:"reason"`
	Actor     string    `json:"actor"`
	VersionID *string   `json:"version_id"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
}
