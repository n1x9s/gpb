"""Direct monetary pairs only. Never infer money from efficiency or savings."""

import re
from decimal import Decimal, ROUND_HALF_UP
from collections import defaultdict

LABEL = re.compile(
    r"^(доходная часть|доходы?|дополнительны[ей] доходы?|расходы?|затраты|дополнительные расходы|бюджет инициативы)(?:\s*[,(:]\s*|\s+)?(.*?)\)?$"
)
UNIT = re.compile(r"(?:(тыс|млн|млрд)\.?\s*)?(?:руб(?:лей|ля|ль)?\.?|₽|rub)")
PERIOD = re.compile(r"(?:[1-4]\s*(?:Q|КВ\.?)\s*)?(?:[TТ](?:\+\d+)?|(?:19|20|21)\d\d)|ИТОГО")
OTHER_UNIT = re.compile(r"(?:у\.?\s?е\.?|usd|eur|[$€]|тыс\.?|млн\.?|млрд\.?|%)")
UNKNOWN = "Период не указан"
NAMES = {"income": "Доход", "expense": "Расходы"}


def scale(text):
    match = UNIT.fullmatch(text.lower())
    if match:
        return {None: 1, "тыс": 1000, "млн": 1000000, "млрд": 1000000000}[match[1]]


def kopecks(value, factor):
    if isinstance(value, str):
        value = value.strip().replace("\xa0", " ")
        if not re.fullmatch(r"[+-]?(?:\d{1,16}|\d{1,3}(?: \d{3}){1,5})(?:[.,]\d{1,15})?", value):
            return None
        value = value.replace(" ", "").replace(",", ".")
    elif type(value) not in (int, float):
        return None
    n = Decimal(str(value)) * factor * 100
    if n.is_finite() and abs(n) <= 9007199254740991:
        return int(n.to_integral_value(rounding=ROUND_HALF_UP))


def project(sheets, inside, request, questions, rejected, indirect):
    """Project only the confirmed rectangle(s), with source and period retained."""
    rows = defaultdict(dict)
    placeholders = set()
    absent = set()

    def numeric(cell):
        return kopecks(cell.get("cached_value") if cell.get("formula") else cell.get("value"), 1) is not None

    missing_unit = ambiguous = False

    def ask(code, action, field=None):
        questions.append(
            dict(
                code=code,
                parameter=field,
                name=NAMES.get(field, "Доходы и расходы"),
                status="not_found" if field else "ambiguous",
                action=action,
                candidates=[],
            )
        )

    income_label = False
    for sheet, cells in sheets.items():
        grid = {(c["row"], c["column"]): c for c in cells.values() if inside(sheet, c["coordinate"])}

        def text(r, c):
            return str(grid.get((r, c), {}).get("value") or "").strip().lower()

        headers = defaultdict(dict)
        for (r, c), cell in grid.items():
            token = text(r, c).upper()
            if PERIOD.fullmatch(token) and (
                isinstance(cell.get("value"), str)
                or not any(LABEL.fullmatch(text(r, j)) for j in range(max(1, c - 5), c))
            ):
                headers[r][c] = "Итого" if token == "ИТОГО" else token.replace("Т", "T")
        for (r, c), label in grid.items():
            match = LABEL.fullmatch(text(r, c))
            if not match:
                continue
            key = "income" if "доход" in match[1] else "expense"
            suffix = match[2].strip()
            factor = scale(suffix)
            if suffix and not factor:
                # A subcategory, foreign currency or rate is not a RUB total.
                if re.fullmatch(r"(?:у\.?\s?е\.?|usd|eur|[$€]|тыс\.?|млн\.?)", suffix):
                    ambiguous = True
                continue
            income_label |= key == "income"
            if OTHER_UNIT.fullmatch(text(r, c + 1)):
                ambiguous = True
                continue
            adjacent = scale(text(r, c + 1))
            if adjacent and factor and factor != adjacent:
                ambiguous = True
                continue
            factor = factor or adjacent
            first = c + 2 if adjacent else c + 1
            header = next(
                (
                    h
                    for h in range(r - 1, max(0, r - 65), -1)
                    if first in headers.get(h, {})
                    or (text(h, first) == "значение" and first + 1 in headers.get(h, {}))
                ),
                None,
            )
            if header and text(header, first) == "значение" and text(r, first) in ("-", "—", "–"):
                # Non-period placeholder in a table with actual period columns.
                periods = headers[header]
                if len(periods) >= 2 and list(periods) == list(range(first + 1, first + 1 + len(periods))):
                    for i in range(header + 1, header + 65):
                        if not text(i, c):
                            break
                        if not (scale(text(i, c + 1)) or text(i, c + 1) == "%"):
                            continue
                        if text(i, first) not in ("-", "—", "–"):
                            continue
                        period_cells = [
                            grid.get((i, k), {})
                            for k in periods
                            if not (
                                periods[k] == "Итого"
                                and text(i, c + 1) == "%"
                                and text(i, k) in ("-", "—", "–")
                            )
                        ]
                        if all(
                            kopecks(v.get("cached_value") if v.get("formula") else v.get("value"), 1)
                            is not None
                            for v in period_cells
                        ):
                            placeholders.add((sheet, grid[i, first]["coordinate"]))
            if header:
                positions = [(r, j, p) for j, p in headers[header].items() if j >= first]
            else:
                right = grid.get((r, first), {})
                below = grid.get((r + 1, c), {})
                if numeric(right) and numeric(below) and not adjacent:
                    ambiguous = True
                    continue
                if numeric(right) or adjacent or text(r, first) in ("-", "—", "–"):
                    trailing = text(r, first + 1)
                    if OTHER_UNIT.fullmatch(trailing) or (factor and scale(trailing) not in (None, factor)):
                        ambiguous = True
                        continue
                    if numeric(grid.get((r, first + 1), {})):
                        ambiguous = True
                        continue
                    factor = factor or scale(trailing)
                    period = trailing.upper() if PERIOD.fullmatch(trailing.upper()) else UNKNOWN
                    positions = [(r, first, period)]
                else:
                    positions = [(r + 1, c, UNKNOWN)]
                    if numeric(below) and numeric(grid.get((r + 2, c), {})):
                        ambiguous = True
            for i, j, period in positions:
                cell = grid.get((i, j), {})
                coord = cell.get("coordinate")
                if (sheet, coord) in rejected:
                    continue
                value = cell.get("cached_value") if cell.get("formula") else cell.get("value")
                if value is None or value in ("-", "—", "–"):
                    if coord and not cell.get("formula"):
                        absent.add((sheet, coord))
                    if header:
                        rows.setdefault((sheet, period), {})
                    continue
                if not factor and request.get("money_unit") != "RUB":
                    if kopecks(value, 1) is not None:
                        missing_unit = True
                    continue
                amount = kopecks(value, factor or 1)
                if amount is None:
                    continue
                if cell.get("references", {}).get("external") or key in rows[sheet, period]:
                    ambiguous = True
                    continue
                source = f"{sheet}!{coord}" + (" (кеш формулы)" if cell.get("formula") else "")
                rows[sheet, period][key] = (abs(amount) if key == "expense" else amount, source)

    if indirect and not income_label:
        return []
    if len({s for s, p in rows}) > 1:
        ambiguous = True
    if ambiguous:
        ask("money_scope", "Уточните область одной инициативы с однозначными суммами в рублях и периодами.")
        return []
    if missing_unit and (request.get("import_money") or rows):
        ask(
            "money_unit",
            "Уточните валюту и масштаб неподписанных сумм. Для других единиц укажите область с единицами измерения.",
        )
        return []
    if not rows or not any(rows.values()):
        return []
    sheet = next(iter(rows))[0]
    if (sheet, UNKNOWN) in rows and (sheet, "Итого") in rows:
        summary = rows[sheet, UNKNOWN]
        total = rows[sheet, "Итого"]
        if all(k in total and v[0] == total[k][0] for k, v in summary.items()):
            del rows[sheet, UNKNOWN]
        else:
            ask("money_scope", "Сводные суммы расходятся с итогом. Уточните область расчёта.")
            return []
    if len(rows) > 1 and (sheet, UNKNOWN) in rows:
        ask(
            "money_scope",
            "Доходы и расходы относятся к разным периодам. Выберите сопоставимые строки или отдельный период.",
        )
        return []
    answers = request.get("money_answers", {})
    result = []
    for (_, period), pair in rows.items():
        for key in NAMES:
            if key in pair:
                continue
            answer_key = key if period == UNKNOWN else key + ":" + period
            answer = answers.get(answer_key) if isinstance(answers, dict) else None
            if (
                isinstance(answer, dict)
                and isinstance(answer.get("source"), str)
                and 0 < len(answer["source"].strip()) <= 300
            ):
                amount = kopecks(answer.get("value"), 1)
                if amount is not None:
                    pair[key] = (
                        abs(amount) if key == "expense" else amount,
                        "Инициатор: " + answer["source"].strip(),
                    )
                    continue
            ask(
                "money_missing",
                f"{NAMES[key]} за период «{period}». Укажите недостающую сумму в рублях и её источник. Ноль допустим только явно.",
                key,
            )
            if period != UNKNOWN:
                questions[-1]["period"] = period
        if len(pair) == 2:
            result.append(
                dict(
                    period=period,
                    income=pair["income"][0],
                    expense=pair["expense"][0],
                    income_source=pair["income"][1],
                    expense_source=pair["expense"][1],
                )
            )
    for q in questions[:]:
        if q["code"] in ("effect_basis", "calculation_relevance") and (
            result or any(x["code"] == "money_missing" for x in questions)
        ):
            questions.remove(q)
        if q["code"] == "value_type" and (result or any(x["code"] == "money_missing" for x in questions)):
            q["candidates"] = [
                x for x in q["candidates"] if (x["sheet"], x["value_coordinate"]) not in placeholders | absent
            ]
            if not q["candidates"]:
                questions.remove(q)
    return result
