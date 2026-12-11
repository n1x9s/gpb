import copy,glob,hashlib,tempfile,unittest
from pathlib import Path
import openpyxl
from gpb_xlsx_parser import parse,precheck
class SimpleTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory();self.p=Path(self.tmp.name)/'test.xlsx';self.req={'task_id':'task','version_id':'v1','context_version':'c1','initiative':{'initiative_id':'one','name':'Одна','confirmed':True,'provenance':'Автор'},'areas':[{'sheet':'Sheet','range':'A1:C10','confirmed':True,'provenance':'Автор'}]}
 def tearDown(self):self.tmp.cleanup()
 def calc(self,setup,req=None):
  w=openpyxl.Workbook();setup(w);w.save(self.p);e=parse(self.p,task_id='task',version_id='v1');return e,precheck(e,req or self.req)
 def test_no_questionnaire_ready_with_zero(self):
  def setup(w):s=w.active;s['A1']='Чистый экономический эффект';s['B1']=0
  e,r=self.calc(setup);self.assertEqual(r['status'],'ready_for_ai');a=r['ai_input'];self.assertEqual(a['schema_version'],'ai-input-2.0');self.assertEqual(a['extraction'],e);self.assertEqual(a['evidence'],[{'sheet':'Sheet','coordinate':'B1'}]);self.assertEqual(r['questions'],[]);self.assertIsNone(a['methodology'])
 def test_unrelated_or_empty_does_not_pass(self):
  def setup(w):w.active['A1']='Идентификатор';w.active['B1']=2025
  _,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');self.assertIn('calculation_relevance',[x['code'] for x in r['questions']]);_,r=self.calc(lambda w:None);self.assertEqual(r['status'],'processing_failed');self.assertEqual(r['error']['code'],'empty_workbook')
 def test_selected_method_missing_input_and_net_alternative(self):
  req=copy.deepcopy(self.req);req['profile']='labor';req['methodology']={'method':'per_operation'}
  def setup(w):s=w.active;s['A1']='Объём операций';s['B1']=100;s['A3']='Время обработки';s['B3']=12;s['A5']='Стоимость часа';s['B5']=40
  _,r=self.calc(setup,req);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['code']=='calculation_inputs');self.assertIn('time_after',[x['parameter'] for x in q['candidates']])
  def with_net(w):setup(w);w.active['A7']='Чистый экономический эффект';w.active['B7']=50
  _,r=self.calc(with_net,req);self.assertEqual(r['status'],'ready_for_ai')
 def test_declared_expense_missing_vs_not_applicable(self):
  def setup(w):w.active['A1']='Чистый эффект';w.active['B1']=50
  req=copy.deepcopy(self.req);req['methodology']={'components':{'incremental_cost':{'status':'direct'}}};_,r=self.calc(setup,req);self.assertEqual(r['status'],'needs_clarification');self.assertIn('declared_component_missing',[x['code'] for x in r['questions']]);req['methodology']['components']['incremental_cost']['status']='not_applicable';_,r=self.calc(setup,req);self.assertEqual(r['status'],'ready_for_ai')
 def test_multisheet_scope_and_no_combining(self):
  def setup(w):
   s=w.active;s['A1']='Доходы';s['B1']=100;s['C1']='T+1';b=w.create_sheet('Второй лист');b['A1']='Расходы';b['B1']=0;b['C1']='T+2';other=w.create_sheet('Другая инициатива');other['A1']='Доходы';other['B1']=999
  req=copy.deepcopy(self.req);req['areas'].append({'sheet':'Второй лист','range':'A1:C1','confirmed':True,'provenance':'Автор'});e,r=self.calc(setup,req);self.assertEqual(r['status'],'ready_for_ai');a=r['ai_input'];self.assertEqual(len(a['extraction']['sheets']),3);self.assertEqual({v['sheet'] for v in a['evidence']},{'Sheet','Второй лист'});self.assertIn('не объединяйте периоды',a['note'].lower());self.assertNotIn('selected_fields',a)
 def test_uncertain_formula_and_boolean_alternative(self):
  def setup(w):s=w.active;s['A1']='Показатель';s['B1']=2025;s['C1']=2026;s['A2']='Клиентская база';s['B2']=17;s['C2']=True;s['A4']='Доходы';s['B4']='=1+1'
  _,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');codes={q['code'] for q in r['questions']};self.assertIn('value_type',codes);self.assertIn('formula_cache',codes)
 def test_requires_scope_and_preserves_input_identity(self):
  def setup(w):w.active['A1']='Доходы';w.active['B1']=3
  req=copy.deepcopy(self.req);req.pop('areas');_,r=self.calc(setup,req);self.assertEqual(r['status'],'needs_clarification');self.assertEqual([x['code'] for x in r['questions']],['area']);req['version_id']='v2';e=parse(self.p,task_id='task',version_id='v1');self.assertEqual(precheck(e,req)['error']['code'],'identity_mismatch')
 def test_external_conflict_requires_selection(self):
  def setup(w):w.active['A1']='Дополнительный доход';w.active['B1']=3
  req=copy.deepcopy(self.req);req['context_sources']={'income_delta':[{'id':'other','value':4,'confirmed':True,'provenance':'Автор','context_version':'c1'}]};e,r=self.calc(setup,req);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['code']=='source_conflict');file_id=next(x['id'] for x in q['candidates'] if x['source']=='file');req['selection']={'income_delta':{'selected_id':'context:other','rejected_ids':[file_id],'confirmed':True,'provenance':'Автор','reason':'уточнение'}};self.assertEqual(precheck(e,req)['status'],'ready_for_ai')
 def test_supplied_workbook_one_confirmed_initiative(self):
  paths=glob.glob('/Users/idg0d/Downloads/OCR*5.1 (1).xlsx')
  if not paths:self.skipTest('source unavailable')
  p=Path(paths[0]);before=hashlib.sha256(p.read_bytes()).hexdigest();e=parse(p,task_id='task',version_id='v1');req=copy.deepcopy(self.req);req['areas']=[{'sheet':'Проверка первичных документов','range':'A2:B17','confirmed':True,'provenance':'Учебный сценарий'}];r=precheck(e,req);self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(q['code']=='file_source_conflict' for q in r['questions']));self.assertEqual(len(e['sheets']),6);self.assertEqual(before,hashlib.sha256(p.read_bytes()).hexdigest());self.assertNotIn('drawings',e['unsupported_detected'])
 def test_file_only_conflict_and_resolution(self):
  def setup(w):s=w.active;s['A1']='Чистый эффект';s['B1']=100;s['A5']='Чистый эффект';s['B5']=200
  e,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['code']=='file_source_conflict');self.assertEqual({x['value_coordinate'] for x in q['candidates']},{'B1','B5'});ids=[x['id'] for x in q['candidates']];req=copy.deepcopy(self.req);req['selection']={'net_effect':{'selected_id':ids[0],'rejected_ids':[ids[1]],'confirmed':True,'provenance':'Автор','reason':'Подтверждён источник'}};r=precheck(e,req);self.assertEqual(r['status'],'ready_for_ai');self.assertEqual(r['ai_input']['selection'],req['selection'])
 def test_selection_rejects_nonexistent_and_inexact_sources(self):
  def setup(w):s=w.active;s['A1']='Чистый эффект';s['B1']=100;s['A5']='Чистый эффект';s['B5']=200
  e,r=self.calc(setup);ids=[x['id'] for x in next(q for q in r['questions'] if q['code']=='file_source_conflict')['candidates']];req=copy.deepcopy(self.req)
  req['selection']={'net_effect':{'selected_id':'context:DOES-NOT-EXIST','rejected_ids':ids,'confirmed':True,'provenance':'Автор','reason':'выбор'}}
  self.assertEqual(precheck(e,req)['status'],'needs_clarification')
  req['selection']['net_effect'].update(selected_id=ids[0],rejected_ids=[ids[1],ids[1]])
  self.assertEqual(precheck(e,req)['status'],'needs_clarification')
  req['selection']['net_effect']['rejected_ids']=[ids[1]]
  self.assertEqual(precheck(e,req)['status'],'ready_for_ai')
  req['context_sources']={'net_effect':[{'id':'actual','value':300,'confirmed':True,'provenance':'Автор','context_version':'c1'}]}
  req['selection']['net_effect'].update(selected_id='context:actual',rejected_ids=ids)
  self.assertEqual(precheck(e,req)['status'],'ready_for_ai')
 def test_differently_labeled_same_parameter_requires_clarification(self):
  def setup(w):s=w.active;s['A1']='Сокращение расходов';s['B1']=10;s['A3']='Сокращение сопоставимых расходов';s['B3']=20
  e,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');q=next(q for q in r['questions'] if q['code']=='file_source_conflict');self.assertEqual(q['parameter'],'expense_reduction');ids=[c['id'] for c in q['candidates']];req=copy.deepcopy(self.req);req['selection']={'expense_reduction':{'selected_id':ids[0],'rejected_ids':[ids[1]],'confirmed':True,'provenance':'Автор','reason':'уточнение'}};self.assertEqual(precheck(e,req)['status'],'ready_for_ai')
 def test_incremental_cost_alone_needs_effect_basis(self):
  def setup(w):w.active['A1']='Дополнительные расходы';w.active['B1']=100
  _,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');self.assertIn('effect_basis',[q['code'] for q in r['questions']]);self.assertIsNone(r['ai_input'])
  def with_effect(w):setup(w);w.active['A3']='Чистый эффект';w.active['B3']=0
  _,r=self.calc(with_effect);self.assertEqual(r['status'],'ready_for_ai')
 def test_chart_explicit_irrelevant(self):
  from openpyxl.chart import BarChart,Reference
  def setup(w):s=w.active;s['A1']='Доходы';s['B1']=10;ch=BarChart();ch.add_data(Reference(s,min_col=2,min_row=1));s.add_chart(ch,'F1')
  e,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');self.assertIn('unsupported_content',[q['code'] for q in r['questions']]);req=copy.deepcopy(self.req);req['irrelevant_features']={f:{'confirmed':True,'provenance':'Автор','reason':'не влияет'} for f in e['unsupported_detected']};r=precheck(e,req);self.assertEqual(r['status'],'ready_for_ai')
 def test_formula_missing_context_resolution_preserves_formula(self):
  def setup(w):s=w.active;s['A1']='Чистый эффект';s['B1']='=100';s['A3']='Доходы';s['B3']=100
  e,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');self.assertIn('formula_cache',[q['code'] for q in r['questions']]);c=next(c for c in e['candidates'] if c['parameter']=='net_effect' and c['value_coordinate']=='B1');import json;cid='file:'+json.dumps([c['sheet'],c['label_coordinate'],c['value_coordinate']],ensure_ascii=False,separators=(',',':'));req=copy.deepcopy(self.req);req['context_sources']={'net_effect':[{'id':'cache','value':100,'confirmed':True,'provenance':'Автор','context_version':'c1'}]};req['selection']={'net_effect':{'selected_id':'context:cache','rejected_ids':[cid],'confirmed':True,'provenance':'Автор','reason':'Значение подтверждено'}};r=precheck(e,req);self.assertEqual(r['status'],'needs_clarification');req['context_sources']['net_effect'][0]['resolves']={'sheet':'Sheet','coordinate':'B1','version_id':'v1','source_sha256':e['source_sha256']};r=precheck(e,req);self.assertEqual(r['status'],'ready_for_ai');cell=next(c for c in r['ai_input']['extraction']['sheets'][0]['cells'] if c['coordinate']=='B1');self.assertEqual(cell['formula'],'=100');self.assertIsNone(cell['cached_value'])
 def test_explicit_whole_workbook_scope(self):
  def setup(w):
   w.active['A1']='Доходы';w.active['B1']=0;b=w.create_sheet('Второй');b['A1']='Расходы';b['B1']=2
  req=copy.deepcopy(self.req);req['areas']=[];req['initiative']['scope']={'mode':'whole_workbook','confirmed':True,'provenance':'Автор подтвердил всю книгу'};_,r=self.calc(setup,req);self.assertEqual(r['status'],'ready_for_ai');self.assertEqual({a['sheet'] for a in r['ai_input']['resolved_areas']},{'Sheet','Второй'});req['initiative']['scope']['confirmed']=False;_,r=self.calc(setup,req);self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(x['code']=='area' for x in r['questions']))
 def test_single_rate_needs_calculation_basis(self):
  def setup(w):w.active['A1']='Стоимость часа';w.active['B1']=40
  _,r=self.calc(setup);self.assertEqual(r['status'],'needs_clarification');self.assertIn('calculation_basis',[q['code'] for q in r['questions']])
 def test_periods_are_preserved_not_merged(self):
  def setup(w):s=w.active;s['A1']='Показатель';s['B1']=2025;s['C1']=2026;s['A2']='Чистый эффект';s['B2']=5;s['C2']=7
  e,r=self.calc(setup);self.assertEqual(r['status'],'ready_for_ai');a=r['ai_input'];self.assertEqual(a['evidence'],[{'sheet':'Sheet','coordinate':'B2'},{'sheet':'Sheet','coordinate':'C2'}]);c=[x for x in e['candidates'] if x['parameter']=='net_effect'];self.assertEqual([(x['value_coordinate'],x['period']) for x in c],[('B2','2025'),('C2','2026')])
 def test_explicit_years_in_labels_and_conflicting_header(self):
  def setup(w):s=w.active;s['A1']='Чистый эффект 2025';s['B1']=10;s['A3']='Чистый эффект 2026';s['B3']=20
  e,r=self.calc(setup);self.assertEqual(r['status'],'ready_for_ai');c=[x for x in e['candidates'] if x['parameter']=='net_effect'];self.assertEqual([x['period'] for x in c],['2025','2026'])
  def conflict(w):s=w.active;s['A1']='Показатель';s['B1']=2026;s['A2']='Чистый эффект 2025';s['B2']=10
  e,r=self.calc(conflict);c=next(x for x in e['candidates'] if x['parameter']=='net_effect');self.assertIsNone(c['period']);self.assertTrue(c['period_conflict']);self.assertEqual({x['period'] for x in c['period_sources']},{'2025','2026'});self.assertEqual(r['status'],'needs_clarification');self.assertIn('context_conflict',[q['code'] for q in r['questions']])
  def ambiguous(w):w.active['A1']='Чистый эффект 2025–2026';w.active['B1']=10
  e,r=self.calc(ambiguous);c=next(x for x in e['candidates'] if x['parameter']=='net_effect');self.assertIsNone(c['period']);self.assertTrue(c['period_conflict']);self.assertEqual(r['status'],'needs_clarification')
if __name__=='__main__':unittest.main()
