import tempfile
import unittest
from pathlib import Path
import openpyxl
from gpb_xlsx_parser import parse, precheck


class ImportTest(unittest.TestCase):
    def run_book(self, rows, **context):
        with tempfile.TemporaryDirectory() as d:
            book = openpyxl.Workbook()
            for row in rows:
                book.active.append(row)
            path = Path(d) / "source.xlsx"
            book.save(path)
            data = parse(path, task_id="task", version_id="version")
        return precheck(
            data,
            dict(
                task_id="task",
                version_id="version",
                context_version="ctx",
                initiative=dict(initiative_id="1", name="Пример", confirmed=True, provenance="Автор"),
                areas=[dict(sheet="Sheet", range="A1:F20", confirmed=True, provenance="Автор")],
                import_money=True,
                **context
            ),
        )

    def test_summary(self):
        rows = [["Доходы, руб.", "Расходы, руб."], [21.125, -1.005]]
        r = self.run_book(rows, money_answers={"income": {"value": "999", "source": "вне книги"}})
        (row,) = r["ai_input"]["imported"]
        self.assertEqual((row["income"], row["expense"]), (2113, 101))
        self.assertEqual(row["income_source"], "Sheet!A2")
        self.assertEqual(row["period"], "Период не указан")

    def test_missing_expense(self):
        rows = [["Доходы, тыс. руб.", 2], ["Расходы, руб.", "-"]]
        (q,) = self.run_book(rows)["questions"]
        self.assertEqual((q["code"], q["parameter"]), ("money_missing", "expense"))
        answer = {"expense": dict(value="0", source="")}
        self.assertIsNone(self.run_book(rows, money_answers=answer)["ai_input"])
        answer["expense"]["source"] = "Бюджет"
        (item,) = self.run_book(rows, money_answers=answer)["ai_input"]["imported"]
        self.assertEqual((item["income"], item["expense"]), (200000, 0))
        self.assertIn("Инициатор", item["expense_source"])

    def test_missing_period_does_not_replace_other_period(self):
        rows = [["Показатель", "T+1", "T+2"], ["Доходы, руб.", 10, 20], ["Расходы, руб.", 1, None]]
        (q,) = self.run_book(rows)["questions"]
        self.assertEqual((q["parameter"], q["period"]), ("expense", "T+2"))
        answer = {"expense:T+2": dict(value="2.5", source="Бюджет")}
        items = self.run_book(rows, money_answers=answer)["ai_input"]["imported"]
        self.assertEqual([(i["period"], i["expense"]) for i in items], [("T+1", 100), ("T+2", 250)])

    def test_unknown_unit_and_explicit_foreign(self):
        rows = [["Доходы", 100], ["Расходы", 30]]
        self.assertIn("money_unit", [q["code"] for q in self.run_book(rows)["questions"]])
        self.assertEqual(self.run_book(rows, money_unit="RUB")["ai_input"]["imported"][0]["income"], 10000)
        rows[1].append("USD")
        self.assertIsNone(self.run_book(rows, money_unit="RUB")["ai_input"])

    def test_savings_are_not_expenses(self):
        r = self.run_book([["Сокращение расходов", 20, "руб."]])
        self.assertNotIn("imported", r["ai_input"] or {})

    def test_several_initiatives_and_missing_formula_cache(self):
        rows = [["Доходы, руб.", "Расходы, руб."], [1, 2], [3, 4]]
        self.assertIsNone(self.run_book(rows)["ai_input"])
        r = self.run_book([rows[0], ["=2+2", 1]])
        self.assertIn("formula_cache", [q["code"] for q in r["questions"]])
