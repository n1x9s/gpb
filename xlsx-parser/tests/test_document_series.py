"""Regression tests for the document gate, independently of the §12 files."""
import tempfile
import unittest
from pathlib import Path

import openpyxl

from gpb_xlsx_parser import parse, precheck


class DocumentSeriesTests(unittest.TestCase):
    def check_rows(self, rows, regions=None, transpose=False):
        with tempfile.TemporaryDirectory() as work:
            path = Path(work) / 'data.xlsx'
            wb = openpyxl.Workbook()
            sheet = wb.active
            for row in zip(*rows) if transpose else rows:
                sheet.append(row)
            wb.save(path)
            parsed = parse(path, task_id='task', version_id='version')
            request = {
                'task_id': 'task', 'version_id': 'version', 'context_version': 'context',
                'initiative': {'initiative_id': 'id', 'name': 'Проверка', 'confirmed': True, 'provenance': 'Автор'},
                'areas': [{'sheet': sheet.title, 'range': area, 'confirmed': True, 'provenance': 'Автор'}
                          for area in regions or [sheet.dimensions]],
            }
            return precheck(parsed, request)

    def test_metrics_need_no_revenue_column(self):
        rows = [('Годовой Impact', 'млн руб.', 8), ('Стоимость затрат', 'млн руб.', 4),
                ('ROI_RICES', 'коэф.', 2)]
        for transpose, coords in [(False, ['C1', 'C2', 'C3']), (True, ['A3', 'B3', 'C3'])]:
            result = self.check_rows(rows, transpose=transpose)
            self.assertEqual(result['status'], 'ready_for_ai', result['questions'])
            self.assertEqual([x['coordinate'] for x in result['ai_input']['evidence']], coords)
            self.assertNotIn('imported', result['ai_input'])

    def test_series_does_not_bind_different_regions_or_unrelated_rows(self):
        rows = [('Эффект за период', 'млн руб.', 9), ('Изменение затрат', 'млн руб.', 2),
                ('Консолидированный эффект', 'млн руб.', 7)]
        for regions in [['A1:C1', 'A2:C3'], ['B1:C3']]:
            result = self.check_rows(rows, regions)
            self.assertEqual(result['status'], 'needs_clarification')
        rows[1] = ('Инвентарный номер', 'шт.', 2024)
        self.assertEqual(self.check_rows(rows)['status'], 'needs_clarification')

    def test_breakdown_preserves_rows_and_repeated_team_is_ambiguous(self):
        rows = [('Расходы команды Север', 'руб.', 120), ('Расходы команды Юг', 'руб.', 20),
                ('Итоговые расходы', 'руб.', 140)]
        result = self.check_rows(rows)
        self.assertEqual(result['status'], 'ready_for_ai', result['questions'])
        self.assertEqual(len(result['ai_input']['composite_tables'][0]['cells']), 3)
        rows[1] = ('Расходы команды Север', 'руб.', 20)
        self.assertIn('file_source_conflict', [q['code'] for q in self.check_rows(rows)['questions']])

    def test_control_and_treatment_are_not_competing_sources(self):
        rows = [('Конверсия контроля', '%', 0.1), ('Конверсия теста', '%', 0.12)]
        result = self.check_rows(rows)
        self.assertEqual(result['status'], 'ready_for_ai', result['questions'])
        self.assertEqual(len(result['ai_input']['composite_tables'][0]['cells']), 2)
        paired = self.check_rows([('Конверсия без ИИ', '%', 0.1), ('Конверсия с ИИ', '%', 0.2)])
        self.assertEqual(paired['status'], 'ready_for_ai', paired['questions'])
        for ambiguous in [rows + [('Конверсия теста', '%', 0.2)],
                          [rows[0], ('Конверсия контроля', '%', 0.2)]]:
            self.assertIn('file_source_conflict', [q['code'] for q in self.check_rows(ambiguous)['questions']])

    def test_quality_liquidity_reserves_and_capital_are_independent_metrics(self):
        for rows in [
            [('Точность до', '%', 0.6), ('Точность после', '%', 0.7), ('Рост точности', 'п.п.', 10)],
            [('Доля ошибок до', '%', 0.1), ('Доля ошибок после', '%', 0.05), ('Изменение ошибок', 'п.п.', -5)],
            [('NPS до', 'баллы', 20), ('NPS после', 'баллы', 24), ('Прирост NPS', 'пункты', 4)],
            [('Высвобождённые средства', 'руб.', 1200), ('Ставка размещения', '%', 0.1),
             ('Срок размещения', 'мес.', 6), ('Доход от размещения', 'руб.', 60)],
            [('Резервы до', 'руб.', 300), ('Резервы после', 'руб.', 200), ('Изменение резервов', 'руб.', -100)],
            [('Капитал до', 'руб.', 2000), ('Капитал после', 'руб.', 1900), ('Снижение капитала', 'руб.', 100)],
        ]:
            with self.subTest(rows=rows):
                result = self.check_rows(rows)
                self.assertEqual(result['status'], 'ready_for_ai', result['questions'])
                self.assertEqual(len(result['ai_input']['evidence']), len(rows))
                self.assertNotIn('imported', result['ai_input'])
