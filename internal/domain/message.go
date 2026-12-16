package domain

import "time"

type Message struct {
	ID           string    `json:"id"`
	InitiativeID string    `json:"initiative_id"`
	VersionID    string    `json:"version_id"`
	VersionNo    *int      `json:"version_no"`
	AuthorID     string    `json:"author_id"`
	Text         string    `json:"text"`
	CreatedAt    time.Time `json:"created_at"`
}

type NewMessage struct {
	VersionID string `json:"version_id"`
	Text      string `json:"text"`
}
