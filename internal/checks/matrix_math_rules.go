package checks

import "math/big"

// Exact aliases deliberately exclude vague headings such as "доход" or
// "расход". Those can describe absolute values instead of deltas.
var matrixLabels = map[string]string{
	"фот без ии": "budgetBefore", "фот с ии": "budgetAfter", "бюджет на персонал без ии": "budgetBefore", "бюджет на персонал с ии": "budgetAfter",
	"экономия расходов": "payroll", "экономия на персонале": "payroll", "снижение расходов на персонал": "payroll", "экономия фот": "payroll",
	"фактический эффект": "actual", "прогнозный эффект": "forecast",
	"дополнительный денежный поток": "incrementalCF", "денежный поток с ии": "cfWith", "денежный поток без ии": "cfWithout",
	"высвобожденные средства": "principal", "годовая ставка размещения": "annualRate", "срок размещения": "term", "валовой доход от размещения": "grossInterest",
	"объем высвобожденного капитала": "capital", "годовая стоимость капитала": "capitalRate", "годовая экономия стоимости капитала": "capitalSaving",
	"стоимость одного дефекта": "unitLoss", "число предотвращенных дефектов": "defects", "стоимость предотвращенных дефектов": "avoided",

	"дополнительный доход": "income", "прирост доходов": "income", "дополнительные доходы": "income",
	"сокращение сопоставимых расходов": "saving", "снижение сопоставимых расходов": "saving",
	"дополнительные расходы": "costs", "дополнительные затраты": "costs",
	"чистый эффект": "net", "чистый финансовый эффект": "net", "эффект pnl": "net",
	"расходы на поддержку":  "support",
	"количество документов": "volume", "число операций": "volume", "объем операций": "volume",
	"время до внедрения": "before", "время as is": "before", "время после внедрения": "after", "время to be": "after",
	"высвобожденные часы": "hours", "высвобождение времени": "hours",
	"время обработки": "duration", "суммарное время обработки": "duration", "стоимость часа": "rate", "часовая ставка": "rate",
	"стоимость обработки": "charge", "расчетная стоимость обработки": "charge",
	"стоимость высвобожденного времени": "resource", "стоимость высвобожденного ресурса": "resource",
	"число подходящих контактов": "contacts", "целевые контакты": "contacts",
	"конверсия контроля": "control", "конверсия теста": "test", "прирост конверсии": "lift",
	"маржа дополнительной сделки": "margin", "маржа сделки": "margin",
	"дополнительный маржинальный доход": "sales", "прирост маржинального дохода": "sales",
	"ожидаемые потери до внедрения": "lossBefore", "ожидаемые потери после внедрения": "lossAfter",
	"ожидаемые потери без ии": "lossBefore", "ожидаемые потери с ии": "lossAfter",
	"снижение ожидаемых потерь": "lossDelta", "предотвращенные потери до затрат": "lossDelta",
	"результат с ии": "with", "результат без ии": "without", "эффект ии": "delta", "вклад ии": "delta",
	"совместный эффект": "joint", "консолидированный эффект": "combined",
	"полный эффект": "fullVersion", "эффект предыдущей версии": "old", "эффект новой версии": "new", "добавочный эффект": "increment",
	"численность без улучшений": "staffBase", "численность после внедрения": "staffAfter", "высвобождение": "freed",
	"общие расходы на инфраструктуру": "infra", "консолидированные расходы": "allocated",
	"горизонт расчета": "horizon", "порог roi_rices": "roiLimit", "порог изменения": "changeLimit",
	"сокращено": "reduction", "ненайм": "nonHiring", "p-значение": "p",
	"требуемый объем выборки": "sample", "мощность теста": "power",
	"расходы на успешный запуск": "success", "расходы на неудачный запуск": "failed", "накопительные расходы": "rd",
	"консервативный поток в месяц": "lowCash", "накопленный поток за горизонт": "balance", "первоначальная выплата": "initial", "чистый денежный поток в месяц": "cash", "срок окупаемости": "payback",
	"годовой impact": "impact", "годовой impact i": "impact", "стоимость затрат": "expense", "roi_rices": "roi",
	"охват r": "r", "уверенность c": "c", "стратегическая значимость s": "s", "трудоемкость e": "effort", "rices": "score",
	"эффект до корректировки": "orig", "эффект после корректировки": "adjusted", "относительное изменение": "change",
}

func matrixDifference(a []*big.Rat) *big.Rat { return matrixSub(a[0], a[1]) }
func matrixProduct(a []*big.Rat) *big.Rat    { return matrixMul(a[0], a[1]) }
func matrixFraction(n *big.Rat) bool         { return n.Sign() >= 0 && n.Cmp(big.NewRat(1, 1)) <= 0 }

var matrixEquations = []matrixEquation{
	{"F08", "presentation", "Дополнительный CF равен разнице денежных потоков с ИИ и без ИИ", "incrementalCF:money cfWith:money cfWithout:money", matrixDifference},
	{"F04", "realization", "Валовой доход при простой годовой ставке рассчитывается пропорционально сроку в месяцах", "grossInterest:money principal:money annualRate:ratio term:months", func(a []*big.Rat) *big.Rat {
		if !matrixFraction(a[1]) || a[2].Sign() <= 0 {
			return nil
		}
		return matrixDiv(matrixMul(matrixProduct(a), a[2]), big.NewRat(12, 1))
	}},
	{"F04", "realization", "При постоянном объёме экономия стоимости капитала за год равна объёму, умноженному на годовую ставку", "capitalSaving:money capital:money capitalRate:ratio", func(a []*big.Rat) *big.Rat {
		if !matrixFraction(a[1]) {
			return nil
		}
		return matrixProduct(a)
	}},
	{"F04", "realization", "Стоимость предотвращённых дефектов равна их числу, умноженному на стоимость одного дефекта", "avoided:money defects:count unitLoss:money", matrixProduct},

	{"F06", "arithmetic", "Чистый эффект равен дополнительному доходу и экономии за вычетом дополнительных расходов", "net:money income:money saving:money costs:money", func(a []*big.Rat) *big.Rat {
		if a[2].Sign() < 0 {
			return nil
		} // a negative amount may already include its sign
		return matrixSub(matrixAdd(a[0], a[1]), a[2])
	}},
	{"F02", "period_units", "Стоимость обработки равна времени в минутах, делённому на 60 и умноженному на ставку за час", "charge:money duration:minutes rate:hourly", func(a []*big.Rat) *big.Rat { return matrixDiv(matrixProduct(a), big.NewRat(60, 1)) }},
	{"F02", "period_units", "При неизменном потоке объём умножается на разницу в минутах и делится на 60", "hours:hours volume:count before:minutes after:minutes", func(a []*big.Rat) *big.Rat {
		return matrixDiv(matrixMul(a[0], matrixSub(a[1], a[2])), big.NewRat(60, 1))
	}},
	{"F04", "realization", "Стоимость ресурса равна высвобождённым часам, умноженным на ставку", "resource:money hours:hours rate:hourly", matrixProduct},
	{"F06", "arithmetic", "Абсолютный прирост конверсии равен разнице долей в тесте и контроле", "lift:ratio test:ratio control:ratio", func(a []*big.Rat) *big.Rat {
		if !matrixFraction(a[0]) || !matrixFraction(a[1]) {
			return nil
		}
		return matrixDifference(a)
	}},
	{"F04", "realization", "Маржинальный доход равен числу контактов, умноженному на прирост конверсии и маржу сделки", "sales:money contacts:count lift:ratio margin:perDeal", func(a []*big.Rat) *big.Rat {
		if !matrixFraction(new(big.Rat).Abs(a[1])) {
			return nil
		}
		return matrixMul(matrixProduct(a), a[2])
	}},
	{"F06", "arithmetic", "Снижение потерь до затрат равно разнице ожидаемых потерь без ИИ и с ИИ", "lossDelta:money lossBefore:money lossAfter:money", matrixDifference},
	{"F03", "baseline", "Вклад ИИ равен разнице сопоставимых результатов с ИИ и без него", "delta:money with:money without:money", matrixDifference},
	{"F07", "double_count", "При общем периметре консолидированный эффект равен совместному", "combined:money joint:money", func(a []*big.Rat) *big.Rat { return a[0] }},
	{"F07", "double_count", "Полный эффект новой версии при общей базе равен её эффекту без повторного включения предыдущей версии", "fullVersion:money new:money old:money", func(a []*big.Rat) *big.Rat { return a[0] }},
	{"F07", "double_count", "Прирост новой версии равен разнице её эффекта и эффекта предыдущей версии", "increment:money new:money old:money", matrixDifference},
	{"F06", "arithmetic", "Высвобождение равно разнице сопоставимой и новой численности", "freed:fte staffBase:fte staffAfter:fte", matrixDifference},
	{"F05", "net_costs", "Накопительные затраты включают успешный и неудачный запуски", "rd:money success:money failed:money", func(a []*big.Rat) *big.Rat {
		if a[0].Sign() < 0 || a[1].Sign() < 0 {
			return nil
		}
		return matrixAdd(a[0], a[1])
	}},
	{"F06", "arithmetic", "При постоянном положительном потоке окупаемость наступает в конце первого месяца с неотрицательным накопленным потоком", "payback:months initial:money cash:money", func(a []*big.Rat) *big.Rat {
		if a[1].Sign() <= 0 || a[0].Sign() <= 0 {
			return nil
		}
		n := matrixDiv(a[0], a[1])
		q := new(big.Int).Quo(n.Num(), n.Denom())
		if !n.IsInt() {
			q.Add(q, big.NewInt(1))
		}
		return new(big.Rat).SetInt(q)
	}},
	{"F06", "arithmetic", "ROI_RICES равен отношению годового Impact к затратам", "roi:ratio impact:money expense:money", func(a []*big.Rat) *big.Rat {
		if a[1].Sign() <= 0 {
			return nil
		}
		return matrixDiv(a[0], a[1])
	}},
	{"F02", "period_units", "RICES использует годовой Impact в миллионах рублей и уверенность в долях", "score:points r:points impact:money c:ratio s:points effort:points", func(a []*big.Rat) *big.Rat {
		if a[1].Sign() < 0 || !matrixFraction(a[2]) || a[4].Sign() <= 0 {
			return nil
		}
		root := new(big.Float).SetPrec(128).SetRat(matrixDiv(a[1], big.NewRat(1000000, 1)))
		sqrt, _ := root.Sqrt(root).Rat(nil)
		return matrixDiv(matrixMul(matrixMul(matrixMul(a[0], sqrt), a[2]), a[3]), a[4])
	}},
	{"F09", "monitoring", "Сверено абсолютное относительное изменение эффекта без применения порога к другим проектам", "change:ratio adjusted:money orig:money", func(a []*big.Rat) *big.Rat {
		if a[1].Sign() == 0 {
			return nil
		}
		return new(big.Rat).Abs(matrixDiv(matrixDifference(a), a[1]))
	}},
}

func matrixAllocation(a []*big.Rat) *big.Rat {
	if !matrixFraction(a[1]) {
		return nil
	}
	return matrixProduct(a)
}
