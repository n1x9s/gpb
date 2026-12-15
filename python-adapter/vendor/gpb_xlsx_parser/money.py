"""Direct monetary amounts only. Never infer money from efficiency."""

import re
from decimal import Decimal, ROUND_HALF_UP
from collections import defaultdict
from .parser import unit_from, unknown_currency_scale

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
    # Savings may accompany a pair of explicit deltas. They are never a
    # substitute for income and must not be added to absolute costs.
    deltas = defaultdict(dict)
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
                if match[1] in ("дополнительный доход", "дополнительные доходы", "дополнительные расходы"):
                    deltas[sheet, period][key] = (r, c, j, header)

        for identity, points in deltas.items():
            if identity[0] != sheet or points.keys() != {"income", "expense"}:
                continue
            start, col, j, income_header = points["income"]
            end, other_col, other_j, expense_header = points["expense"]
            if col != other_col or j != other_j or abs(end - start) > 2:
                continue
            candidates = []
            for row in range(max(start, end)-2, min(start, end)+3):
                label = text(row, col)
                m = re.fullmatch(r"(?:сокращение сопоставимых расходов|экономия сопоставимых расходов)(?:[, (]+([^)]*)\)?)?", label)
                if m:
                    candidates.append((row, m))
            if not candidates:
                continue
            if len(candidates) != 1:
                ambiguous = True
                continue
            row, m = candidates[0]
            if income_header != expense_header:
                ambiguous = True
                continue
            if income_header is None:
                trailing = text(row, j + 1).upper()
                period = trailing if PERIOD.fullmatch(trailing) else UNKNOWN
                if period != identity[1]:
                    ambiguous = True
                    continue
            unit = scale((m[1] or "").strip())
            adjacent = scale(text(row, col + 1)) if col + 1 < j else None
            fact = grid.get((row, j), {})
            addr = fact.get("coordinate")
            if (m[1] and not unit) or not (unit or adjacent) or (unit and adjacent and unit != adjacent):
                missing_unit = True
                continue
            value = kopecks(fact.get("cached_value") if fact.get("formula") else fact.get("value"), unit or adjacent)
            if value is None or value < 0 or fact.get("references", {}).get("external") or (sheet, addr) in rejected:
                ambiguous = True
                continue
            source = f"{sheet}!{addr}" + (" (кеш формулы)" if fact.get("formula") else "")
            rows[identity]["savings"] = (value, source)

    if "money_cells" in request:
        try:
            explicit = _confirmed_cells(request["money_cells"], sheets, inside, rejected)
            # A correction to one metric must not discard the known counterpart.
            for identity, pair in explicit.items():
                if "savings" in rows.get(identity, {}):
                    if ambiguous or missing_unit:
                        raise ValueError("Уточните область и единицы экономии.")
                    saved = rows[identity]["savings"]
                    if any(f[1].split(" (")[0] == saved[1].split(" (")[0] for f in pair.values()):
                        raise ValueError("Источник экономии уже выбран для другого показателя.")
                    pair["savings"] = saved
                if len(set(pair) & set(NAMES)) == 1 and not ambiguous and not missing_unit:
                    for key, fact in rows.get(identity, {}).items():
                        if key not in pair:
                            if fact[1].split(" (")[0] == next(iter(pair.values()))[1].split(" (")[0]:
                                raise ValueError("Укажите разные источники для дохода и расхода.")
                            pair[key] = fact
            rows = explicit
        except ValueError as exc:
            ask("money_scope", str(exc))
            return []
        return _finish(rows, request, questions, ask, placeholders, set())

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
    return _finish(rows, request, questions, ask, placeholders, absent)


def _finish(rows, request, questions, ask, placeholders, absent):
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
        if "income" in pair and "expense" in pair:
            result.append(
                dict(
                    period=period,
                    income=pair["income"][0],
                    expense=pair["expense"][0],
                    income_source=pair["income"][1],
                    expense_source=pair["expense"][1],
                    **({"savings": pair["savings"][0], "savings_source": pair["savings"][1]} if "savings" in pair else {}),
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


def _confirmed_cells(selection, sheets, inside, rejected):
    """Use only the server snapshot and reject ambiguous or incompatible units."""
    if (
        not isinstance(selection, dict)
        or selection.get("confirmed") is not True
        or set(selection) - {"sheet", "income", "expense", "confirmed"}
        or not isinstance(selection.get("sheet"), str)
        or selection["sheet"] not in sheets
    ):
        raise ValueError("Подтвердите лист и адреса денежных ячеек.")
    sheet = selection["sheet"]
    cells = sheets[sheet]
    grid = {(c["row"], c["column"]): c for c in cells.values() if inside(sheet, c["coordinate"])}

    def text(r, c):
        v = grid.get((r, c), {}).get("value")
        return v.strip().lower() if isinstance(v, str) else ""

    pair = {}
    used = set()
    periods = set()
    for key in NAMES:
        if key not in selection:
            continue
        raw = selection[key]
        if not isinstance(raw, str) or not re.fullmatch(r"\$?[a-zA-Z]{1,3}\$?[1-9]\d{0,6}", raw):
            raise ValueError("Укажите адрес ячейки в формате A1.")
        coord = raw.upper().replace("$", "")
        cell = cells.get(coord)
        if not cell or not inside(sheet, coord) or (sheet, coord) in rejected:
            raise ValueError(f"{coord}: ячейка отсутствует или находится вне подтверждённой области.")
        if coord in used:
            raise ValueError("Доход и расход должны ссылаться на разные ячейки.")
        used.add(coord)
        if cell.get("hidden_row") or cell.get("hidden_column") or cell.get("references", {}).get("external"):
            raise ValueError(f"{coord}: скрытый или внешний источник недоступен.")
        n = kopecks(cell.get("cached_value") if cell.get("formula") else cell.get("value"), 1)
        if n is None:
            raise ValueError(f"{coord}: нет сохранённого числа.")
        r, c = cell["row"], cell["column"]
        period = UNKNOWN
        labels = [text(r - 1, c), text(r, c - 1), text(r, c + 1)]
        for i in range(r - 1, max(0, r - 65), -1):
            heading = text(i, c).upper()
            if PERIOD.fullmatch(heading):
                period = "Итого" if heading == "ИТОГО" else heading.replace("Т", "T")
                break
        for j in range(c - 1, max(0, c - 30), -1):
            unit = text(r, j)
            if scale(unit) or OTHER_UNIT.fullmatch(unit):
                labels.append(unit)
                break
            if unit and not PERIOD.fullmatch(unit.upper()):
                labels.append(unit)
                break
        if cell.get("type") in ("b", "e", "d") or cell.get("cached_type") in ("b", "e", "d"):
            raise ValueError(f"{coord}: требуется денежная сумма.")
        if "%" in cell.get("number_format", "") or any(
            OTHER_UNIT.fullmatch(t)
            or unknown_currency_scale(t)
            or ((detected := unit_from(t)) is not None and scale(detected) != 1)
            or re.search(r"(?<!\w)(?:тысяч|миллион|миллиард|триллион|трлн)\w*|\d\s*(?:₽|rub\b)", t)
            or re.search(
                r"(?:%|[$€]|(?<!\w)(?:у\.\s?е\.?|usd|eur|cny|gbp|тыс|млн|млрд|пше|шт|мин|час|чел)(?!\w))", t
            )
            for t in labels
        ):
            raise ValueError(f"{coord}: проверьте единицы. Нужна сумма в рублях без масштабирования.")
        periods.add(period)
        pair[key] = (
            abs(n) if key == "expense" else n,
            f"{sheet}!{coord} (выбор инициатора" + (", кеш формулы)" if cell.get("formula") else ")"),
        )
    if len(periods) != 1:
        raise ValueError("Укажите значения за один период.")
    return {(sheet, periods.pop()): pair}
