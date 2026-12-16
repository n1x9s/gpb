package domain

import (
	"fmt"
	"strings"
)

type Card struct {
	ID              string `json:"id,omitempty"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	Department      string `json:"department"`
	Stage           string `json:"stage"`
	Process         string `json:"process,omitempty"`
	ExpectedOutcome string `json:"expected_outcome,omitempty"`
	ReviewerID      string `json:"reviewer_id,omitempty"`
	ExecutorID      string `json:"executor_id,omitempty"`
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
