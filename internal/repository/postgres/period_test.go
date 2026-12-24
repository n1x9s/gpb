package postgres

import (
	"github.com/n1x9s/gpb/internal/domain"
	"testing"
)

func TestEffectYearSuggestion(t *testing.T) {
	for _, tc := range []struct {
		excel, model string
		want         int
	}{
		{"Прогноз на 2027 год. Учебные данные.", "Период (год) указан.", 2027},
		{"Сопоставление за 2026 год.", "", 2026},
		{"", "Расчёт за 2025 год.", 2025},
		{"Прогноз на 2027 год.", "Период: 2026 год", 0},
		{"За 2026 год и за 2027 год.", "", 0},
		{"", "", 0},
	} {
		p := &domain.EffectPeriod{Excel: tc.excel, Model: tc.model}
		suggestPeriod(p)
		if p.Suggested != tc.want || p.Excel != "" || p.Model != "" {
			t.Errorf("%+v: %+v", tc, p)
		}
	}
}
