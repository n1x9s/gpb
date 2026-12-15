import tempfile
import unittest
from pathlib import Path
import openpyxl
from gpb_xlsx_parser import parse, precheck


class DiscoveryTests(unittest.TestCase):
    def make(self, rows, more=None):
        book = openpyxl.Workbook()
        book.active.title = "Проекты"
        for row in rows:
            book.active.append(row)
        if more:
            more(book)
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "data.xlsx"
            book.save(path)
            return parse(path, task_id="task", version_id="v")

    def check(self, data, **extra):
        return precheck(
            data, dict(task_id="task", version_id="v", context_version="ctx", import_money=True, **extra)
        )

    def correction(self, data, area="A1:B2", **refs):
        return self.check(
            data,
            initiative=dict(initiative_id="1", name="Проект", confirmed=True, provenance="Автор"),
            areas=[dict(sheet="Проекты", range=area, confirmed=True, provenance="Автор")],
            money_cells=dict(sheet="Проекты", confirmed=True, **refs),
        )

    def test_summary_links_roles_and_separate_tasks(self):
        def extra(w):
            w.create_sheet("Описание")["A1"] = "Назначение документа"
            s = w.create_sheet("Свод")
            s.append(["Инициатива", "Эффект"])
            s.append(["Название проекта", "='Проекты'!A6/1000"])
            w.create_sheet("Приватный")["A1"] = "Скрытый текст"
            w["Приватный"].sheet_state = "hidden"

        data = self.make(
            [
                ["Задача 1"],
                [10, "Объём операций"],
                [12, "Время обработки"],
                [],
                ["Задача 2"],
                ["=A2*A3", "Доходы, руб."],
            ],
            extra,
        )
        before = self.check(data)
        self.assertIsNone(before["ai_input"])
        d = before["discovery"]
        self.assertEqual(len(d["sheets"]), 4)
        one, two = d["options"]
        self.assertEqual(one["range"], "A1:B3")
        self.assertEqual(two["range"], "A5:B6")
        self.assertEqual(two["related"], ["A2:B3"])
        self.assertIn("Название проекта", two["title"])
        self.assertIn("Свод!B2", two["summary"])
        self.assertNotIn("Скрытый текст", str(d))
        self.assertIn("Нет сохранённого числа", str(two["values"]))

    def test_independent_titled_blocks_and_scaled_preview(self):
        d = self.check(
            self.make(
                [
                    ["Проект: Один"],
                    ["Доходы, тыс. руб.", 10],
                    ["Расходы, тыс. руб.", -1],
                    [],
                    ["Проект: Два"],
                    ["Доходы, руб.", 3],
                    ["Расходы, руб.", 0],
                ]
            )
        )["discovery"]
        self.assertEqual([o["range"] for o in d["options"]], ["A1:B3", "A5:B7"])
        self.assertEqual(d["options"][0]["values"][0]["value"], "10000.00")
        self.assertEqual(d["options"][1]["values"][1]["value"], "0.00")

    def test_correction_keeps_known_counterpart(self):
        data = self.make([["Доходы, руб.", "Расходы, руб."], [50, -3]])
        (row,) = self.correction(data, income="$A$2")["ai_input"]["imported"]
        self.assertEqual((row["income"], row["expense"]), (5000, 300))
        self.assertIn("выбор инициатора", row["income_source"])
        self.assertIn("B2", row["expense_source"])
        missing = self.correction(data, area="A1:A2", income="A2")
        self.assertEqual(
            [(q["code"], q["parameter"]) for q in missing["questions"]], [("money_missing", "expense")]
        )
        for bad in [
            dict(income="A2", expense="A2"),
            dict(income="A1"),
            dict(income="Z1"),
            dict(income="A2", value=5),
        ]:
            self.assertIsNone(self.correction(data, **bad)["ai_input"])

    def test_reject_incompatible_units_and_periods(self):
        for unit in (
            "тыс. руб.",
            "в тысячах рублей",
            "1000 руб.",
            "в миллионах рублей",
            "USD",
            "млн ₽",
            "у.е.",
            "%",
        ):
            data = self.make([["Доход, " + unit, "Расходы, руб."], [5, 3]])
            self.assertIsNone(self.correction(data, income="A2", expense="B2")["ai_input"], unit)
        data = self.make([["Показатель", "T+1", "T+2"], ["Доходы, руб.", 10, 20], ["Расходы, руб.", 2, 3]])
        self.assertIsNone(self.correction(data, area="A1:C3", income="B2", expense="C3")["ai_input"])
