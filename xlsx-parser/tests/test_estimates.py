import unittest
from gpb_xlsx_parser.estimates import project_estimates


class Estimates(unittest.TestCase):
    def setUp(self):
        self.cells = []
        self.data = {"sheets": [{"name": "План", "cells": self.cells}]}

    def cell(self, address, v, **extra):
        self.cells.append(dict(coordinate=address, row=int(address[1:]),
                               column=ord(address[0])-64, value=v, **extra))

    def rows(self, excluded="", rejected=""):
        return project_estimates(self.data, lambda _, addr: addr != excluded, {("План", rejected)})

    def test_savings_by_period_no_total(self):
        self.cell("A1", "Стоимость ч/ч, у.е.")
        self.cell("B2", "T+1")
        self.cell("C2", "Итого")
        self.cell("A3", "Сокращение расходов")
        self.cell("B3", 0)
        self.cell("C3", 32)
        row, = self.rows()
        self.assertEqual((row["amount"], row["source"], row["period"]), ("0", "План!B3", "T+1"))
        self.assertFalse(self.rows(rejected="B3"))
        self.assertFalse(self.rows(excluded="A1"))
        self.cells[4]["hidden_column"] = True
        self.assertFalse(self.rows())

    def test_risk_scope_and_unit(self):
        self.cell("B1", "Стоимость, у.е.")
        self.cell("B2", "Оценка предотвращаемых издержек (верхняя граница)")
        self.cell("A1", 2)
        self.cell("A2", None, formula="=A1*2", cached_value=4)
        self.assertEqual(self.rows()[0]["kind"], "risk_limit")
        self.assertFalse(self.rows(excluded="A1"))
        self.assertFalse(self.rows(rejected="A1"))
        for formula in ("=Elsewhere!A1", "=SUM(A1:A5)", "=A11"):
            self.cells[-1]["formula"] = formula
            self.assertFalse(self.rows())
        self.cells[-1]["formula"] = "=A1*2"
        self.cells[-1]["number_format"] = "0.00%"
        self.assertFalse(self.rows())
        self.cells[-1]["number_format"] = "General"
        self.cells[0]["value"] = "тыс. у.е."
        self.assertFalse(self.rows())

    def test_economic_components_are_separate(self):
        self.cell("A1", "Экономия труда, у.е.")
        self.cell("A2", "Общая экономия в год")
        self.cell("B2", 34.3456)
        self.cell("C1", "Привлечение нового бизнеса")
        self.cell("C2", "Общий возможный эффект, новый ОР")
        self.cell("D2", 150)
        self.assertEqual([(x["kind"], x["amount"]) for x in self.rows()],
                         [("resource", "34.3456"), ("potential_income", "150")])

    def test_nested_dependencies_and_currency(self):
        self.cell("A1", "Экономия труда, у.е.")
        self.cell("A2", "Общая экономия в год")
        self.cell("B2", None, formula="=B3*2", cached_value=8)
        self.cell("B3", None, formula="=B4+1", cached_value=4)
        self.cell("B4", 3)
        self.assertEqual(self.rows()[0]["amount"], "8")
        for text in ("$", "тыс. условных единиц", "тысяч у.е.", "1000 у.е."):
            self.cell("D1", text)
            self.assertFalse(self.rows())
            self.cells.pop()
        self.assertFalse(self.rows(excluded="B4"))
        self.cells[-1]["hidden_row"] = True
        self.assertFalse(self.rows())
        self.cells[-1]["hidden_row"] = False
        for formula in ("=B2", "='Other'!C1"):
            self.cells[-2]["formula"] = formula
            self.assertFalse(self.rows())
