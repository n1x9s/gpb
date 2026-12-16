"""Non-additive evidence for §§2–5. Never book a scenario as realised PnL."""
import re
from decimal import Decimal
from .discovery import label, value, PERIOD

RESOURCE = "Проверьте фактическое сокращение затрат или ненайм. Высвобождение времени само по себе не подтверждает прибыль."
SALES = "Проверьте прирост за счёт ИИ, маржу и связанные затраты. Потенциальный операционный доход не равен прибыли."
RISK = "Верхняя граница. Нужны потери после внедрения, затраты на предотвращение и проверка пересечения событий. Не складывайте сценарии."
UNITS = re.compile(r"у\.\s*е\.|условн\w* (?:ден\w*\.? )?единиц", re.I)
OTHER = re.compile(
    r"руб|₽|млн|миллион|млрд|usd|eur|rub|доллар|евро|[$€£¥]|"
    r"(?:тыс(?:яч\w*)?\.?|1\s?000)\s*(?:у\.|условн\w* (?:ден|единиц))", re.I)
REFERENCE = re.compile(r"[A-Z]{1,3}[1-9]\d{0,6}(?!\d)")
BASIC = re.compile(r"=(?:[A-Z]{1,3}[1-9]\d{0,6}(?!\d)|SUM\([A-Z]{1,3}\d+:[A-Z]{1,3}\d+\)|[0-9.%+*/()\-])+")


def dependencies(root, cells, inside, unavailable):
    """Bounded traversal of local dependencies. Never evaluate spreadsheet code."""
    active, visited, blanks = set(), set(), set()

    def visit(coord):
        if coord in active or len(active) >= 32 or len(visited) + len(blanks) >= 2000:
            return False
        if coord in visited:
            return True
        c = cells.get(coord)
        if c is None:
            # Empty references deeper in a resource model can be intentional.
            # Report them, never manufacture a zero or accept a hidden value.
            if len(active) < 2 or coord in unavailable or not inside(coord):
                return False
            blanks.add(coord)
            return True
        if type(value(c)) not in (int, float) or OTHER.search(c.get("number_format") or ""):
            return False
        formula = (c.get("formula") or "").upper().replace("$", "").replace(" ", "")
        if formula:
            if len(formula) > 4096 or not BASIC.fullmatch(formula):
                return False
            refs = set(REFERENCE.findall(formula))
            for a, b in re.findall(r"SUM\((\w+):(\w+)\)", formula):
                if a not in cells or b not in cells:
                    return False
                start, end = cells[a], cells[b]
                if start["column"] != end["column"] or not 0 <= end["row"] - start["row"] <= 2000:
                    return False
                column = re.match("[A-Z]+", a)[0]
                for i in range(start["row"], end["row"] + 1):
                    ref = column + str(i)
                    if ref not in cells:
                        return False
                    refs.add(ref)
            active.add(coord)
            if not all(visit(ref) for ref in refs):
                return False
            active.remove(coord)
        visited.add(coord)
        return True

    return sorted(blanks) if visit(root) else None


def project_estimates(extraction, inside, rejected):
    rows = []
    for sheet in extraction["sheets"]:
        name = sheet["name"]
        if sheet.get("visibility", "visible") != "visible":
            continue
        cells = {c["coordinate"]: c for c in sheet["cells"]
                 if not c.get("hidden_row") and not c.get("hidden_column")
                 and (name, c["coordinate"]) not in rejected and inside(name, c["coordinate"])}
        unavailable = {c["coordinate"] for c in sheet["cells"] if c["coordinate"] not in cells}
        unavailable.update(coord for tab, coord in rejected if tab == name)
        grid = {(c["row"], c["column"]): c for c in cells.values()}
        texts = [label(c).lower() for c in cells.values()]
        # Only a well-defined monetary basis in the confirmed scope is supported.
        if not any(UNITS.search(t) for t in texts) or any(OTHER.search(t) for t in texts):
            continue
        labor = any(re.search(r"пше|экономия труда|стоимость ч/ч", t) for t in texts)
        sales = any("привлечение нового бизнеса" in t for t in texts)
        seen = set()

        def at(r, col):
            return grid.get((r, col), {})

        def add(cell, kind, title, period, warning):
            raw = value(cell)
            if type(raw) not in (int, float) or "%" in (cell.get("number_format") or ""):
                return
            amount = format(Decimal(str(raw)), "f")
            if not re.fullmatch(r"\d{1,16}(?:\.\d{1,12})?", amount):
                return
            coord = cell["coordinate"]
            formula = (cell.get("formula") or "").upper().replace("$", "").replace(" ", "")
            blanks = dependencies(coord, cells, lambda ref: inside(name, ref), unavailable)
            if blanks is None:
                return
            if formula:
                warning += " Использовано сохранённое значение формулы."
            if blanks:
                warning += " Проверьте пустые ссылки в формулах: " + ", ".join(blanks[:8]) + "."
            if kind == "risk_limit" and formula:
                stated = re.search(r"(\d{1,9})\s*тыс", label(at(cell["row"], cell["column"] + 1)), re.I)
                for ref in REFERENCE.findall(formula):
                    base = cells[ref]
                    if stated and "клиентская база" in label(at(base["row"], base["column"] + 1)).lower():
                        count = value(base)
                        if count != int(stated[1]) * 1000:
                            warning = f"В описании {stated[1]} тыс. клиентов, в формуле {ref} = {count:g}. " + warning
            if coord in seen:
                return
            seen.add(coord)
            rows.append(dict(kind=kind, label=title, amount=amount, period=period,
                             unit="у.е.", source=f"{name}!{coord}", warning=warning))

        for (r, col), c in grid.items():
            text = label(c).lower()
            if labor and text == "сокращение расходов":
                for j in range(col + 1, col + 81):
                    period = label(at(r - 1, j)).upper()
                    if PERIOD.fullmatch(period) and period != "ИТОГО":
                        add(at(r, j), "resource", "Оценка высвобождённого ресурса", period, RESOURCE)
            elif labor and text == "общая экономия в год":
                add(at(r, col + 1), "resource", "Расчётная экономия труда", "За год",
                    "Проверьте остаточные ошибки ИИ и затраты на исправление. " + RESOURCE)
            elif sales and re.fullmatch(r"общий возможный эффект,? новый ор", text):
                annual = any("клиент" in t and "в год" in t for t in texts)
                add(at(r, col + 1), "potential_income", "Возможный операционный доход",
                    "За год" if annual else "Период не указан", SALES)
            elif "оценка предотвращаемых издержек" in text and "верхняя граница" in text:
                add(at(r, col - 1), "risk_limit", "Предотвращаемые издержки", "Период не указан", RISK)
                for i in range(r + 1, r + 11):
                    scenario = label(at(i, col)).lower()
                    if not re.match(r"если (дополнительно )?проверить", scenario):
                        break
                    warning = RISK
                    if "плановый прирост" in scenario:
                        title = "Плановый прирост клиентской базы"
                    elif "действующую базу" in scenario:
                        title = "Действующая клиентская база"
                        warning = "Сверьте число клиентов в описании со значением в формуле. " + RISK
                    else:
                        continue
                    add(at(i, col - 1), "risk_limit", title, "Период не указан", warning)
            if len(rows) > 80:
                return []
    return rows
