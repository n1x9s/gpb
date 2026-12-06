package checks

import (
	"fmt"
	"math/big"
)

type Component struct {
	Ref
	Unit      string `json:"unit"`
	Operation string `json:"operation"`
}
type Reconciliation struct {
	Components []Component `json:"components"`
	Expected   int64       `json:"expected_kopecks"`
	Reported   int64       `json:"reported_kopecks"`
}

const reconciliationPrompt = ` Если в книге есть явная полная разбивка именно этого чистого итога за тот же период на денежные компоненты с точностью до копейки, передай "components":[{"sheet":"...","cell":"B3","unit":"rub|thousand_rub|million_rub","operation":"add|subtract"}]. Например, валовая экономия минус отдельно названные затраты. Отражай знак числа: уже отрицательный расход нужно прибавить. Используй все нужные слагаемые ровно один раз. Не включай тотал, подытоги одновременно с их деталями, ставки, объёмы, стресс-сценарий или суммы другого периода. Для округлённых оценок или неполной разбивки передай пустой массив. Сверку выполнит backend по исходным значениям ячеек.`

func unitScale(unit string) int64 {
	switch unit {
	case "rub":
		return 100
	case "thousand_rub":
		return 100000
	case "million_rub":
		return 100000000
	}
	return 0
}
func reconcile(index map[Ref]Cell, total *Amount, parts []Component) (*Reconciliation, *Finding, error) {
	if len(parts) == 0 {
		return nil, nil, nil
	}
	if total == nil || len(parts) < 2 {
		return nil, nil, badReply()
	}
	seen := map[Ref]bool{total.Ref: true}
	sum := new(big.Int)
	refs := []Ref{total.Ref}
	for _, part := range parts {
		c, ok := index[part.Ref]
		scale := unitScale(part.Unit)
		if !ok || seen[part.Ref] || scale == 0 || c.Fault != "" {
			return nil, nil, badReply()
		}
		n, ok := kopecks(c.Number, scale)
		if !ok {
			return nil, nil, badReply()
		}
		switch part.Operation {
		case "add":
			sum.Add(sum, big.NewInt(n))
		case "subtract":
			sum.Sub(sum, big.NewInt(n))
		default:
			return nil, nil, badReply()
		}
		seen[part.Ref] = true
		refs = append(refs, part.Ref)
	}
	if !sum.IsInt64() {
		return nil, nil, badReply()
	}
	expected := sum.Int64()
	out := &Reconciliation{parts, expected, total.Kopecks}
	if expected == total.Kopecks {
		return out, nil, nil
	}
	issue := Finding{Rule: "net_reconciliation", Outcome: "error", Evidence: refs, Pages: "10–11, 34–35", Explanation: fmt.Sprintf("По денежным компонентам чистый эффект равен %s руб., в %s указан %s руб.", rubles(expected), total.Ref.String(), rubles(total.Kopecks)), Action: "Сверьте перечисленные ячейки, знаки доходов и затрат и формулу итога."}
	return out, &issue, nil
}
func rubles(k int64) string { return big.NewRat(k, 100).FloatString(2) }
