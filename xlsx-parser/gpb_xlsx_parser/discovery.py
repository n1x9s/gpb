"""Bounded previews from the immutable extraction. Never execute workbook formulas."""

from decimal import Decimal
import json
import re
from collections import defaultdict
from openpyxl.utils import get_column_letter
from .money import project, PERIOD, kopecks, scale

LINK = re.compile(r"^=\s*(?:'((?:[^']|'')+)'|([\w.]+))!\$?([A-Z]+)\$?(\d+)(?:\s*/\s*\d+)?\s*$", re.I)
TASK = re.compile(r"^(?:задача|проект|инициатива|сценарий|вариант)\s*(?:№|#)?\s*\d+\b", re.I)
RESULT = re.compile(
    r"доход|расход|бюджет|выручк|затрат|эффект|экономи|предотвращ|итого|если (?:дополнительно )?проверить|ROI|NPV",
    re.I,
)
REF = re.compile(r"(?<![\w!])\$?([A-Z]{1,3})\$?(\d+)\b")


def value(c):
    return c.get("cached_value") if c.get("formula") else c.get("value")


def label(c):
    v = c.get("value")
    return " ".join(v.split())[:150] if isinstance(v, str) else ""


def bounds(cells):
    cols = [c["column"] for c in cells]
    rows = [c["row"] for c in cells]
    return f"{get_column_letter(min(cols))}{min(rows)}:{get_column_letter(max(cols))}{max(rows)}"


def preview(name, cells, candidates, notes):
    by_coord = {c["coordinate"]: c for c in cells}
    grid = {(c["row"], c["column"]): c for c in cells}
    result = []
    used = set()

    def add(c, title, unit="", period="", amount=None):
        if not c or c["coordinate"] in used or len(result) >= 24:
            return
        raw = value(c)
        if kopecks(raw, 1) is None:
            if not c.get("formula"):
                return
            raw = "Нет сохранённого числа"
        if amount is not None:
            cents = kopecks(raw, 1)
            raw = format(Decimal(-amount if cents is not None and cents < 0 else amount) / 100, ".2f")
        used.add(c["coordinate"])
        result.append(
            dict(label=title[:110], cell=c["coordinate"], value=str(raw)[:60], period=period, unit=unit)
        )

    problems = []
    direct = project({name: by_coord}, lambda *_: True, {"import_money": True}, problems, set(), False)
    for row in direct:
        for key, title in [("income", "Доход"), ("expense", "Расход")]:
            coord = row[key + "_source"].rsplit("!", 1)[-1].split()[0]
            add(by_coord.get(coord), title, "руб.", row["period"], abs(row[key]))
    if direct:
        notes.append(
            "Расходы в книге показаны с исходным знаком. В аналитике используется модуль суммы. Итоги не суммируются с периодами."
        )
    for problem in problems:
        notes.append(problem["action"])
    # Horizontal, vertical and value-before-label layouts. Retain the raw
    # value and its local label, never derive totals by adding candidates.
    for c in cells:
        title = label(c)
        if not title or not RESULT.search(title) or len(title) > 135:
            continue
        r, j = c["row"], c["column"]
        at = lambda i, k: grid.get((i, k), {})
        unit = next(
            (
                x
                for x in [label(at(r, j + 1)), label(at(r, j + 2)), title.split(",")[-1].strip()]
                if scale(x) or x.lower() in ("у.е.", "%", "₽", "руб.")
            ),
            "",
        )
        periods = []
        for k in range(j + 1, j + 25):
            p = label(at(r - 1, k)).upper()
            if PERIOD.fullmatch(p):
                periods.append((k, p))
        if periods:
            for k, p in periods:
                add(at(r, k), title, unit, p)
        else:
            for v in (at(r, j + 1), at(r, j - 1), at(r + 1, j)):
                if kopecks(value(v), 1) is not None or v.get("formula"):
                    add(v, title, unit)
                    break
    if not direct:
        # Prefer the column header over neighbouring prose on a table row.
        columns = {
            (x["parameter"], by_coord[x["value_coordinate"]]["row"])
            for x in candidates
            if x.get("usable")
            and x["label_coordinate"] in by_coord
            and x["value_coordinate"] in by_coord
            and by_coord[x["label_coordinate"]]["row"] < by_coord[x["value_coordinate"]]["row"]
        }
        for cand in candidates:
            left = by_coord.get(cand["label_coordinate"])
            right = by_coord.get(cand["value_coordinate"])
            if left and right and cand.get("usable"):
                if left["row"] == right["row"] and (cand["parameter"], right["row"]) in columns:
                    continue
                add(
                    by_coord.get(cand["value_coordinate"]),
                    str(cand["label"]),
                    str(cand.get("unit") or ""),
                    str(cand.get("period") or ""),
                )
        if not problems:
            notes.append(
                "Не найдена прямая пара доходов и расходов в рублях. Расчётные эффекты и экономия показаны отдельно."
            )
    if not result:
        notes.append(
            "Не удалось определить числовые показатели. Проверьте ячейки или выберите область вручную."
        )
    return result


def discover(extraction):
    sheets = {}
    roles = []
    links = defaultdict(list)
    candidates = defaultdict(list)
    for c in extraction["candidates"]:
        candidates[c["sheet"]].append(c)
    conditional = False
    for s in extraction["sheets"]:
        cells = (
            [
                c
                for c in s["cells"]
                if not c.get("hidden_row")
                and not c.get("hidden_column")
                and (value(c) is not None or c.get("formula"))
            ]
            if s.get("visibility", "visible") == "visible"
            else []
        )
        sheets[s["name"]] = cells
        conditional |= any(re.search(r"условн\w* (?:ден|единиц)", label(c), re.I) for c in cells)
    options = []
    groups = []
    for name, cells in sheets.items():
        grid = {(c["row"], c["column"]): c for c in cells}
        headings = [
            c
            for c in cells
            if label(c).lower() in ("инициатива", "проект", "наименование инициативы", "название проекта")
        ]
        refs = []
        for c in cells:
            m = LINK.fullmatch(c.get("formula") or "")
            if not m:
                continue
            target = (m[1] or m[2]).replace("''", "'")
            if target not in sheets or target == name:
                continue
            header = next((h for h in headings if h["row"] < c["row"]), None)
            if not header:
                continue
            title = label(grid.get((c["row"], header["column"]), {}))
            if title:
                refs.append((target, title, m[3].upper() + m[4], c))
        if refs and (len(refs) > 1 or re.search("свод|реестр|summary", name, re.I)):
            role = "Свод"
            for target, title, coord, c in refs:
                links[target].append((title, coord, f"{name}!{c['coordinate']} → {target}!{coord}"))
        elif not cells:
            role = "Нет видимых данных"
        elif not any(kopecks(value(c), 1) is not None or c.get("formula") for c in cells):
            role = "Описание"
        else:
            role = "Расчёт"
            groups.append((name, cells))
        roles.append(dict(name=name, role=role))
    budget = 210000
    for name, cells in groups:
        markers = {}
        for c in cells:
            if TASK.match(label(c)) or re.match(
                r"^(?:инициатива|проект|задача|вариант|сценарий)\s*[:–—-]\s*\S", label(c), re.I
            ):
                markers.setdefault(c["row"], label(c)[:85])
        starts = sorted(markers) if len(markers) > 1 else [min(c["row"] for c in cells)]
        index = {c["coordinate"]: c for c in cells}
        for start, end in zip(starts, starts[1:] + [1048577]):
            if len(options) >= 100 or budget < 1000:
                break
            block = [c for c in cells if start <= c["row"] < end]
            if not any(kopecks(value(c), 1) is not None or c.get("formula") for c in block):
                continue
            notes = []
            if conditional:
                notes.append(
                    "В книге указаны условные денежные единицы. Даже подпись «руб.» в учебном примере не означает реальные рубли."
                )
            if links[name]:
                notes.append(
                    "В своде возможны разные периоды и основания расчётов. Значения свода не прибавляются к детализации."
                )
            if len(starts) > 1:
                notes.append("Возможно пересечение сценариев. Нельзя складывать их автоматически.")
            title = links[name][0][0] if len(links[name]) == 1 else name
            if len(starts) > 1:
                title += " · " + markers[start]
            option = dict(sheet=name, title=title, range=bounds(block), notes=notes)
            for _, ref, summary in links[name]:
                if ref in index and start <= index[ref]["row"] < end:
                    option["summary"] = summary
            if len(starts) > 1:
                # Include source rows for simple local references into an earlier
                # block only, without selecting that block's estimates.
                deps = set()
                for c in block:
                    formula = c.get("formula") or ""
                    if "!" in formula or '"' in formula or ":" in formula:
                        continue
                    for col, row in REF.findall(formula):
                        if int(row) < start and col + row in index:
                            deps.add(int(row))
                if deps:
                    parts = []
                    for row in sorted(deps):
                        if not parts or row != parts[-1][-1] + 1:
                            parts.append([])
                        parts[-1].append(row)
                    option["related"] = [
                        bounds([c for c in cells if c["row"] in part]) for part in parts[:10]
                    ]
            option["values"] = preview(name, block, candidates[name], notes)
            if conditional:
                for v in option["values"]:
                    if not v["unit"] and re.search(
                        "экономия|возможный эффект|сокращение расходов|если (дополнительно )?проверить|оценка предотвращаемых",
                        v["label"],
                        re.I,
                    ):
                        v["unit"] = "у.е. (по описанию книги)"
            size = len(json.dumps(option, ensure_ascii=False).encode())
            if size <= budget:
                options.append(option)
                budget -= size
    return dict(sheets=roles[:100], options=options)
