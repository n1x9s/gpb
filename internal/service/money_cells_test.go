package service

import (
	"encoding/json"
	"testing"
)

func TestMoneyCellsContextRequiresConfirmedSheetAndNonemptyAddresses(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		ok    bool
	}{
		{"income only", map[string]any{"sheet": "Расчёт ₽", "income": "E4", "confirmed": true}, true},
		{"absolute income", map[string]any{"sheet": "Расчёт ₽", "income": "$E$4", "confirmed": true}, true},
		{"both", map[string]any{"sheet": "Лист", "income": "E4", "expense": "F4", "confirmed": true}, true},
		{"expense only", map[string]any{"sheet": "Лист", "expense": "F4", "confirmed": true}, true},
		{"blank address", map[string]any{"sheet": "Лист", "income": "", "expense": "F4", "confirmed": true}, false},
		{"missing address", map[string]any{"sheet": "Лист", "confirmed": true}, false},
		{"not confirmed", map[string]any{"sheet": "Лист", "income": "E4", "confirmed": false}, false},
		{"blank sheet", map[string]any{"sheet": "  ", "income": "E4", "confirmed": true}, false},
		{"unknown field", map[string]any{"sheet": "Лист", "income": "E4", "confirmed": true, "extra": true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"money_cells": tc.value})
			out, err := normalizePrecheckContext(raw, "initiative", "version", "hash")
			if (err == nil) != tc.ok {
				t.Fatalf("output=%s error=%v", out, err)
			}
		})
	}
}
