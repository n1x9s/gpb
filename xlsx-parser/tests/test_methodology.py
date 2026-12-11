import copy,subprocess,sys,tempfile,unittest
from pathlib import Path
import openpyxl
from gpb_xlsx_parser import parse,precheck

class MethodologyTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory();self.p=Path(self.tmp.name)/'synthetic.xlsx';w=openpyxl.Workbook();w.active['A1']='Контекст';w.save(self.p);self.ex=parse(self.p,task_id='task',version_id='file-v1')
  self.req={'gate_mode':'methodology_profile','task_id':'task','version_id':'file-v1','profile':'labor','context_version':'ctx1','initiative':{'initiative_id':'one','name':'Учебный пример','confirmed':True,'provenance':'Автор'},'areas':[],'methodology':{'confirmed':True,'provenance':'Автор','version':'учебная','method':'per_operation','baseline':'сопоставимый процесс','process_scope':'операции','attribution_source':'пример','period':'T','currency':'у.е.','financial_basis':'PnL','assessment_type':'forecast','evidence':'условный пример','formula_source':'объём × время × ставка','financial_realization_source':'пример реализации','coverage':{'confirmed':True,'provenance':'Автор','mode':'included_in_volume'},'components':{'income_delta':{'confirmed':True,'provenance':'Автор','status':'not_applicable','reason':'учебное обоснование'},'expense_reduction':{'confirmed':True,'provenance':'Автор','status':'derived'},'incremental_cost':{'confirmed':True,'provenance':'Автор','status':'not_applicable','reason':'учебное обоснование'}}}}
  self.add('operation_volume',100);self.add('unit_time',12,'мин');self.add('time_after',5,'мин');self.add('hour_cost',50,'у.е.')
 def tearDown(self):self.tmp.cleanup()
 def add(self,key,value,unit=None):self.req.setdefault('context_sources',{})[key]=[{'id':key,'value':value,'unit':unit,'confirmed':True,'provenance':'Автор','context_version':'ctx1'}]
 def result(self):return precheck(self.ex,self.req)
 def test_labor_included_coverage_not_required_and_explicit_cost_zero(self):
  r=self.result();self.assertEqual(r['status'],'ready_for_ai');self.assertNotIn('coverage',r['ai_input']['applied_requirements']);self.assertNotIn('incremental_cost',r['ai_input']['applied_requirements']);self.assertEqual(r['ai_input']['methodology']['components']['incremental_cost']['status'],'not_applicable')
  self.req['methodology']['components']['incremental_cost']['status']='direct';self.assertEqual(self.result()['status'],'needs_clarification');self.add('incremental_cost',0,'у.е.');r=self.result();self.assertEqual(r['status'],'ready_for_ai');self.assertEqual(r['ai_input']['selected_fields']['incremental_cost']['source']['value'],0)
 def test_coverage_and_realization_require_specific_evidence(self):
  self.req['methodology']['coverage']['mode']='apply_to_volume';r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(x['parameter']=='coverage' for x in r['questions']));self.add('coverage',0.8);self.assertEqual(self.result()['status'],'ready_for_ai')
  self.req['methodology'].pop('financial_realization_source');self.assertTrue(any(x['name']=='Реализация экономии' for x in self.result()['questions']))
 def test_total_effort_alternative_and_unknown_applicability(self):
  self.req['methodology']['method']='total_effort';self.req['context_sources']={};self.add('effort_before',20,'час./шт.');self.add('effort_after',10,'час./шт.');self.add('hour_cost',5,'у.е.');r=self.result();self.assertEqual(r['status'],'ready_for_ai');self.assertNotIn('operation_volume',r['ai_input']['applied_requirements'])
  self.req['methodology']['components']['incremental_cost']['status']='unknown';self.assertEqual(self.result()['status'],'needs_clarification')
 def test_sales_requires_delta_and_margin_not_generic_conversion_revenue(self):
  self.req['profile']='sales';self.req['methodology']['method']='conversion_lift';c=self.req['methodology']['components'];c['income_delta']['status']='derived';c['expense_reduction']['status']='not_applicable';c['expense_reduction']['reason']='учебное обоснование';self.req['context_sources']={};self.add('exposure',100);self.add('conversion',0.3);self.add('deal_income',100)
  r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertEqual({q['parameter'] for q in r['questions'] if q['parameter']},{'conversion_delta','deal_margin'});self.add('conversion_delta',0.02);self.add('deal_margin',30);self.assertEqual(self.result()['status'],'ready_for_ai')
 def test_loss_alternatives_and_multiple_derived_block(self):
  self.req['profile']='losses';self.req['methodology']['method']='loss_totals';self.req['context_sources']={};self.add('loss_before',100,'у.е.');self.add('loss_after',40,'у.е.');self.assertEqual(self.result()['status'],'ready_for_ai')
  self.req['methodology']['method']='frequency_severity';r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertIn('incident_cost',{q['parameter'] for q in r['questions']})
  self.req['methodology']['components']['income_delta']['status']='derived';self.assertTrue(any(q['name']=='Разделение компонентов' for q in self.result()['questions']))
 def test_direct_and_metadata_missing_currency_conflict(self):
  self.req['methodology']['method']='direct';self.req['methodology']['components']['expense_reduction']['status']='direct';self.req['context_sources']={};self.add('expense_reduction',0,'у.е.');self.assertEqual(self.result()['status'],'ready_for_ai')
  self.req['methodology'].pop('baseline');self.assertTrue(any(q['name']=='База сравнения' for q in self.result()['questions']));self.req['methodology']['baseline']='сопоставимая база';self.req['context_sources']['expense_reduction'][0]['unit']='руб.';self.assertEqual(self.result()['status'],'needs_clarification')
 def test_old_profile_without_methodology_does_not_ready(self):
  self.req.pop('methodology');r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input'])
 def test_unverified_custom_cannot_bypass_methodology(self):
  from gpb_xlsx_parser import load_rules
  rules=load_rules();rules['profiles']['labor']['methods']['per_operation']['required']={};r=precheck(self.ex,self.req,rules);self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input'])
  custom={'version':'v1','profiles':{'test':{'required':{'operation_volume':'Объём'}}}};req=copy.deepcopy(self.req);req['profile']='test';r=precheck(self.ex,req,custom);self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input'])
 def test_effort_units_must_be_comparable(self):
  self.req['methodology']['method']='total_effort';self.req['context_sources']={};self.add('effort_before',20,'час./шт.');self.add('effort_after',10,'мин');self.add('hour_cost',5,'у.е.');r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);q=next(x for x in r['questions'] if x['name']=='Единицы выбранных данных');self.assertEqual([x['value'] for x in q['candidates']],['час./шт.','мин'])
  self.req['context_sources']['effort_after'][0]['unit']='час./шт.';self.assertEqual(self.result()['status'],'ready_for_ai');self.req['context_sources']['effort_after'][0]['unit']=None;self.assertEqual(self.result()['status'],'needs_clarification')
 def test_loss_totals_units_must_be_comparable(self):
  self.req['profile']='losses';self.req['methodology']['method']='loss_totals';self.req['context_sources']={};self.add('loss_before',100,'руб.');self.add('loss_after',40,'у.е.');r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);self.assertTrue(any(x['name']=='Единицы выбранных данных' for x in r['questions']));self.req['context_sources']['loss_after'][0]['unit']='руб.';self.assertEqual(self.result()['status'],'needs_clarification');self.req['context_sources']['loss_before'][0]['unit']='у.е.';self.req['context_sources']['loss_after'][0]['unit']='у.е.';self.assertEqual(self.result()['status'],'ready_for_ai');self.req['context_sources']['loss_after'][0]['unit']=None;self.assertEqual(self.result()['status'],'needs_clarification')
 def test_currency_scale_and_unknown_never_drop_multiplier(self):
  from gpb_xlsx_parser.parser import unit_from
  self.assertEqual(unit_from('Доход, млн руб.'),'млн руб.');self.assertEqual(unit_from('Расходы, тыс. руб.'),'тыс. руб.');self.assertIsNone(unit_from('десятки млн руб.'))
  self.req['methodology']['method']='direct';self.req['methodology']['components']['expense_reduction']['status']='direct';self.req['context_sources']={};self.req['methodology']['currency']='млн руб.';self.add('expense_reduction',10,'руб.');r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);self.req['context_sources']['expense_reduction'][0]['unit']='млн руб.';self.assertEqual(self.result()['status'],'ready_for_ai')
  for currency in ('десятки млн руб.','мин'):
   self.req['methodology']['currency']=currency;self.assertEqual(self.result()['status'],'needs_clarification')
 def test_xlsx_scale_extraction_and_cli(self):
  import json
  w=openpyxl.Workbook();w.active['A1']='Сокращение сопоставимых расходов, млн руб.';w.active['B1']=10;w.save(self.p);self.ex=parse(self.p,task_id='task',version_id='file-v1');self.req['areas']=[{'sheet':'Sheet','range':'A1:B1','confirmed':True,'provenance':'Автор'}];self.req['context_sources']={};self.req['methodology']['method']='direct';self.req['methodology']['components']['expense_reduction']['status']='direct';self.req['methodology']['currency']='руб.';r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(q['parameter']=='expense_reduction' for q in r['questions']));self.req['methodology']['currency']='млн руб.';self.assertEqual(self.result()['status'],'ready_for_ai')
  self.req['methodology']['currency']='руб.';rq=Path(self.tmp.name)/'request.json';rq.write_text(json.dumps(self.req));out=Path(self.tmp.name)/'out.json';q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser.precheck_cli',str(self.p),'--request',str(rq),'--output',str(out)],capture_output=True);self.assertEqual(q.returncode,0);self.assertEqual(json.loads(out.read_text())['status'],'needs_clarification')
 def test_spelled_scale_xlsx_never_reduces_to_rubles(self):
  from gpb_xlsx_parser.parser import unit_from
  for raw,unit in [('в миллионах руб.','миллионах руб.'),('в тысячах руб.','тысячах руб.'),('в миллионах рублей','миллионах рублей'),('в тысячах рублях','тысячах рублях'),('в миллиардах рублях','миллиардах рублях')]:
   with self.subTest(raw=raw):
    w=openpyxl.Workbook();w.active['A1']='Сокращение сопоставимых расходов, '+raw;w.active['B1']=10;w.save(self.p);before=self.p.read_bytes();self.ex=parse(self.p,task_id='task',version_id='file-v1');self.req['areas']=[{'sheet':'Sheet','range':'A1:B1','confirmed':True,'provenance':'Автор'}];self.req['context_sources']={};self.req['methodology']['method']='direct';self.req['methodology']['components']['expense_reduction']['status']='direct';self.req['methodology']['currency']='руб.';r=self.result();self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['parameter']=='expense_reduction');self.assertEqual(q['candidates'][0]['unit'],unit);self.assertEqual(q['candidates'][0]['value_coordinate'],'B1');self.assertEqual(unit_from('значение '+raw),unit)
    self.req['methodology']['currency']=raw;r=self.result();self.assertEqual(r['status'],'ready_for_ai');self.assertEqual(r['ai_input']['selected_fields']['expense_reduction']['source']['unit'],unit);self.assertEqual(self.p.read_bytes(),before)
 def test_spelled_scale_context_and_incomplete_units(self):
  from gpb_xlsx_parser.parser import unit_from
  self.req['methodology']['method']='direct';self.req['methodology']['components']['expense_reduction']['status']='direct';self.req['context_sources']={};self.add('expense_reduction',10,'в тысячах рублей');self.req['methodology']['currency']='руб.';self.assertEqual(self.result()['status'],'needs_clarification');self.req['methodology']['currency']='в тысячах рублей';r=self.result();self.assertEqual(r['status'],'ready_for_ai');self.assertEqual(r['ai_input']['selected_fields']['expense_reduction']['source']['unit'],'в тысячах рублей')
  for text in ['миллионzzz руб.','миллионах российских руб.','в десятках млн руб.','миллионах рубл']:
   self.assertIsNone(unit_from(text));self.req['context_sources']['expense_reduction'][0]['unit']=text;self.assertEqual(self.result()['status'],'needs_clarification')
 def test_numeric_multiplier_is_unknown_not_rubles(self):
  from gpb_xlsx_parser.parser import unit_from,unknown_currency_scale
  for raw in ('в 1000 руб.','в 1 000 руб.','в 1e3 руб.','в 10^3 руб.','масштаб: 1000 российских руб.','в 1000 тыс. руб.','в 1000-руб.'):
   with self.subTest(raw=raw):
    self.assertTrue(unknown_currency_scale(raw));self.assertIsNone(unit_from(raw))
    w=openpyxl.Workbook();w.active['A1']='Сокращение сопоставимых расходов, '+raw;w.active['B1']=10;w.save(self.p);self.ex=parse(self.p,task_id='task',version_id='file-v1');self.req['areas']=[{'sheet':'Sheet','range':'A1:B1','confirmed':True,'provenance':'Автор'}];self.req['context_sources']={};self.req['methodology']['method']='direct';self.req['methodology']['components']['expense_reduction']['status']='direct';self.req['methodology']['currency']='руб.';r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);q=next(x for x in r['questions'] if x['parameter']=='expense_reduction');self.assertEqual(q['candidates'][0]['value_coordinate'],'B1');self.assertIsNone(q['candidates'][0]['unit']);self.assertEqual(q['candidates'][0]['unit_unresolved_reason'],'possible_numeric_scale')
    self.req['areas']=[];self.add('expense_reduction',10,raw);self.assertEqual(self.result()['status'],'needs_clarification')
  self.assertEqual(unit_from('стоимость составляет 1000 руб.'),'руб.');self.assertEqual(unit_from('Сокращение расходов, руб.'),'руб.');self.assertEqual(unit_from('Сокращение расходов, млн руб.'),'млн руб.')
  self.req['methodology']['currency']='руб.';self.req['context_sources']['expense_reduction'][0]['unit']='руб.';self.assertEqual(self.result()['status'],'ready_for_ai')
 def test_hours_from_xlsx_and_noncomparable_minutes(self):
  from gpb_xlsx_parser.parser import unit_from
  self.assertEqual(unit_from('Трудозатраты до, час.'),'час.');self.assertEqual(unit_from('Трудозатраты после, ч'),'ч');self.assertIsNone(unit_from('стоимость часа'));self.assertEqual(unit_from('стоимость часа, у.е.'),'у.е.')
  self.req['methodology']['method']='total_effort';self.req['context_sources']={};self.add('hour_cost',50,'у.е.');self.req['areas']=[{'sheet':'Sheet','range':'A1:B3','confirmed':True,'provenance':'Автор'}]
  w=openpyxl.Workbook();w.active['A1']='Трудозатраты до, час.';w.active['B1']=20;w.active['A3']='Трудозатраты после, ч';w.active['B3']=10;w.save(self.p);self.ex=parse(self.p,task_id='task',version_id='file-v1');r=self.result();self.assertEqual(r['status'],'ready_for_ai');a=r['ai_input'];self.assertEqual(a['selected_fields']['effort_before']['source']['unit'],'час.');self.assertEqual(a['selected_fields']['effort_after']['source']['unit'],'ч')
  w.active['A3']='Трудозатраты после, мин';w.save(self.p);self.ex=parse(self.p,task_id='task',version_id='file-v1');r=self.result();self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(x['name']=='Единицы выбранных данных' for x in r['questions']))
if __name__=='__main__':unittest.main()
