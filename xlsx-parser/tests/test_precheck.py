import copy,hashlib,json,os,subprocess,sys,tempfile,unittest
from pathlib import Path
from unittest.mock import patch
import openpyxl
from gpb_xlsx_parser import parse,precheck

BOOK=Path('/Users/idg0d/Downloads/OCR Проекты Учебный Датасет v5.1 (1).xlsx')
RULES={'version':'test-v1','notice':'тест','profiles':{'test':{'name':'Тест','required':{'income':'Доход','cost':'Расходы'}}}}
class PrecheckTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory();self.dir=Path(self.tmp.name)
  self.req={'gate_mode':'methodology_profile','task_id':'task','version_id':'file-v1','profile':'test','context_version':'ctx-v1','initiative':{'initiative_id':'one','name':'Одна инициатива','confirmed':True,'provenance':'caller'},'areas':[{'sheet':'Data','range':'A1:B5','confirmed':True,'provenance':'caller'}]}
 def tearDown(self): self.tmp.cleanup()
 def book(self,setup=None):
  p=self.dir/'input.xlsx';w=openpyxl.Workbook();w.active.title='Data';w.active['A1']='Доходы';w.active['B1']=0;w.active['A3']='Расходы';w.active['B3']=4
  if setup: setup(w)
  w.save(p);return p
 def get(self,p,req=None):
  req=req or self.req;return parse(p,task_id=req['task_id'],version_id=req['version_id'])
 def test_ready_automatic_zero_full_book_and_identity(self):
  def extra(w):w.create_sheet('Дополнительно')['A1']='Контекст'
  p=self.book(extra);before=hashlib.sha256(p.read_bytes()).hexdigest();ex=self.get(p);r=precheck(ex,self.req,RULES)
  self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);self.assertIn('income',r['draft_selection']);self.assertEqual(ex['sheets'][0]['cells'][1]['value'],0);self.assertEqual(len(ex['sheets']),2);self.assertEqual(before,hashlib.sha256(p.read_bytes()).hexdigest())
 def test_missing_and_no_profile(self):
  p=self.book(lambda w:setattr(w.active['B3'],'value',None));ex=self.get(p);r=precheck(ex,self.req,RULES);self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);self.assertTrue(any(x['parameter']=='cost' and x['name']=='Расходы' and x['status']=='not_found' for x in r['questions']))
  req=dict(self.req,profile='auto');self.assertEqual(precheck(ex,req,RULES)['status'],'needs_clarification')
 def test_unavailable_alternative_blocks_and_confirmed_outside_does_not(self):
  def add(w):w.active['C1']='=1+1'
  p=self.book(add);ex=self.get(p);req=copy.deepcopy(self.req);req['areas'][0]['range']='A1:C5';r=precheck(ex,req,RULES);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['parameter']=='income');self.assertEqual({x['value_coordinate'] for x in q['candidates']},{'B1','C1'});self.assertIsNone(r['ai_input'])
  self.assertIn('income',precheck(ex,self.req,RULES)['draft_selection'])
 def test_context_conflict_requires_explicit_choice(self):
  p=self.book();ex=self.get(p);req=copy.deepcopy(self.req);req['context_sources']={'income':[{'id':'manual','value':99,'confirmed':True,'provenance':'от инициатора','context_version':'ctx-v1'}]};r=precheck(ex,req,RULES);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['parameter']=='income');ids=[x['id'] for x in q['candidates']];self.assertEqual(len(ids),2)
  req['selection']={'income':{'confirmed':True,'provenance':'инициатор','selected_id':'context:manual','rejected_ids':[next(x for x in ids if x.startswith('file:'))],'reason':'уточнено инициатором'}};r=precheck(ex,req,RULES);self.assertEqual(r['status'],'needs_clarification');self.assertFalse(any(q['parameter']=='income' for q in r['questions']));self.assertIsNone(r['ai_input']);self.assertEqual(ex['sheets'][0]['cells'][1]['value'],0)
 def test_period_conflict_and_required_unit(self):
  def add(w):s=w.active;s['A1']='Доходы T+1';s['B1']=10;s['A3']='Расходы T+2';s['B3']=4
  p=self.book(add);ex=self.get(p);rule=copy.deepcopy(RULES);rule['profiles']['test']['comparison_groups']=[{'id':'same_period','kind':'period','fields':['income','cost'],'unknown':'clarify'}];r=precheck(ex,self.req,rule);self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(x['name']=='Периоды выбранных данных' for x in r['questions']))
  rules=copy.deepcopy(RULES);rules['profiles']['test']['required']['income']={'name':'Доход','type':'number','require_unit':True};r=precheck(ex,self.req,rules);self.assertTrue(any(x['parameter']=='income' and x['status']=='unavailable' for x in r['questions']))
 def test_source_limits_initiative_and_technical_failures(self):
  p=self.book();ex=self.get(p);req=copy.deepcopy(self.req);req.pop('areas');self.assertEqual(precheck(ex,req,RULES)['status'],'needs_clarification');req=copy.deepcopy(self.req);req['initiative']['confirmed']=False;self.assertEqual(precheck(ex,req,RULES)['status'],'needs_clarification')
  ex['unsupported_detected']=['images'];self.assertEqual(precheck(ex,self.req,RULES)['status'],'needs_clarification');req=copy.deepcopy(self.req);req['irrelevant_features']={'images':{'confirmed':True,'provenance':'owner','reason':'не относятся'}};self.assertFalse(any(q['name']=='Необработанные источники' for q in precheck(ex,req,RULES)['questions']))
  self.assertEqual(precheck({'processing_status':'failed','error':{'code':'invalid_archive'}},self.req,RULES)['status'],'processing_failed')
 def test_cli_safe_and_old_cli(self):
  p=self.book();rq=self.dir/'request.json';rq.write_text(json.dumps(self.req,ensure_ascii=False));rule=self.dir/'rules.json';rule.write_text(json.dumps(RULES,ensure_ascii=False));out=self.dir/'out.json';before=p.read_bytes()
  cmd=[sys.executable,'-m','gpb_xlsx_parser.precheck_cli',str(p),'--request',str(rq),'--rules',str(rule),'--output',str(out)]
  q=subprocess.run(cmd,capture_output=True);self.assertEqual(q.returncode,0,q.stderr);self.assertEqual(json.loads(out.read_text())['status'],'needs_clarification');self.assertEqual(before,p.read_bytes())
  for target in [p,rq,rule]:
   args=cmd[:-1]+[str(target)];q=subprocess.run(args,capture_output=True);self.assertNotEqual(q.returncode,0);self.assertEqual(before,p.read_bytes())
  p.write_bytes(b'broken');q=subprocess.run(cmd,capture_output=True);self.assertNotEqual(q.returncode,0);r=json.loads(out.read_text());self.assertEqual(r['status'],'processing_failed');self.assertIsNone(r['ai_input']);self.assertEqual(r['task_id'],'task')
 def test_source_workbook_unchanged(self):
  if not BOOK.exists():self.skipTest('source workbook unavailable')
  before=hashlib.sha256(BOOK.read_bytes()).hexdigest();ex=self.get(BOOK);req=copy.deepcopy(self.req);req['profile']='losses';req['areas']=[{'sheet':'Проверка первичных документов','range':'A3:B6','confirmed':True,'provenance':'учебная область'}];r=precheck(ex,req);self.assertEqual(r['status'],'needs_clarification');self.assertEqual(before,hashlib.sha256(BOOK.read_bytes()).hexdigest());self.assertTrue(any(c['label_coordinate']=='B3' and c['value_coordinate']=='A3' for c in ex['candidates']))
 def test_single_missing_cache_and_period_conflict(self):
  p=self.book(lambda w:setattr(w.active['B1'],'value','=1+1'));r=precheck(self.get(p),self.req,RULES);self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(x['parameter']=='income' and x['status']=='unavailable' for x in r['questions']))
  def conflict(w):s=w.active;s['A1']='Доходы T+1';s['A2']='Показатель';s['B2']='T+2';s['A3']='Доходы T+1';s['B3']=10;s['A5']='Расходы';s['B5']=4;s['B1']=None
  p=self.book(conflict);req=copy.deepcopy(self.req);req['areas'][0]['range']='A2:B5';r=precheck(self.get(p),req,RULES);self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(x['parameter']=='income' and x['status']=='unavailable' for x in r['questions']))
 def test_no_network_and_tampered_extraction_fails(self):
  p=self.book()
  with patch('socket.socket.connect',side_effect=AssertionError('network')),patch('socket.getaddrinfo',side_effect=AssertionError('network')):
   ex=self.get(p);self.assertIn('income',precheck(ex,self.req,RULES)['draft_selection'])
  ex['candidates'][0]['value']=999;r=precheck(ex,self.req,RULES);self.assertEqual(r['status'],'processing_failed');self.assertEqual(r['error']['code'],'incomplete_extraction')
 def test_money_unit_comparison_and_cli(self):
  rules=copy.deepcopy(RULES)
  for key in ('income','cost'):rules['profiles']['test']['required'][key]={'name':key,'type':'number','require_unit':True}
  for other,expected in [('руб.','needs_clarification'),('у.е.','needs_clarification')]:
   def setup(w):s=w.active;s['A1']='Доходы, у.е.';s['A3']='Расходы, '+other
   p=self.book(setup);r=precheck(self.get(p),self.req,rules);self.assertEqual(r['status'],expected)
   if other=='руб.':
    self.assertIsNone(r['ai_input']);q=next(x for x in r['questions'] if x['name']=='Единицы выбранных данных');self.assertEqual([(x['value'],x['value_coordinate']) for x in q['candidates']],[('у.е.','B1'),('руб.','B3')])
    rq=self.dir/'req.json';rq.write_text(json.dumps(self.req));f=self.dir/'rules.json';f.write_text(json.dumps(rules));out=self.dir/'out.json';q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser.precheck_cli',str(p),'--request',str(rq),'--rules',str(f),'--output',str(out)],capture_output=True);self.assertEqual(q.returncode,0);self.assertEqual(json.loads(out.read_text())['status'],'needs_clarification')
 def test_explicit_groups_unknown_and_context_period(self):
  p=self.book();ex=self.get(p);req=copy.deepcopy(self.req);req['context_sources']={'income':[{'id':'one','value':2,'period':'T+1','unit':'у.е.','confirmed':True,'provenance':'владелец','context_version':'ctx-v1'}]};req['areas']=[{'sheet':'Data','range':'A3:B3','confirmed':True,'provenance':'владелец'}];req['context_sources']['cost']=[{'id':'two','value':3,'period':'T+2','unit':'у.е.','confirmed':True,'provenance':'владелец','context_version':'ctx-v1'}];req['areas']=[]
  rules=copy.deepcopy(RULES);rules['profiles']['test']['comparison_groups']=[{'id':'scenario','kind':'period','fields':['income','cost'],'unknown':'clarify'}];r=precheck(ex,req,rules);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['name']=='Периоды выбранных данных');self.assertEqual([x['source_id'] for x in q['candidates']],['context:one','context:two'])
  req['context_sources']['cost'][0]['period']='T+1';self.assertFalse(any(q['name']=='Периоды выбранных данных' for q in precheck(ex,req,rules)['questions']));req['context_sources']['cost'][0].pop('period');self.assertEqual(precheck(ex,req,rules)['status'],'needs_clarification');rules['profiles']['test']['comparison_groups'][0]['unknown']='allow';self.assertFalse(any(q['name']=='Периоды выбранных данных' for q in precheck(ex,req,rules)['questions']))
 def test_period_field_and_distinct_dimensions(self):
  def setup(w):s=w.active;s['A1']='Клиентская база T+2';s['B1']=17;s['A3']='Период';s['B3']='T+1'
  p=self.book(setup);rules={'version':'v1','profiles':{'test':{'required':{'exposure':{'name':'База','require_period':True},'period':{'name':'Период','type':'text'}}}}};r=precheck(self.get(p),self.req,rules);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['name']=='Периоды выбранных данных');self.assertEqual([(x['parameter'],x['value']) for x in q['candidates']],[('period','T+1'),('exposure','T+2')])
  rq=self.dir/'req.json';rq.write_text(json.dumps(self.req));f=self.dir/'rules.json';f.write_text(json.dumps(rules));out=self.dir/'out.json';q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser.precheck_cli',str(p),'--request',str(rq),'--rules',str(f),'--output',str(out)],capture_output=True);self.assertEqual(q.returncode,0);self.assertEqual(json.loads(out.read_text())['status'],'needs_clarification')
  w=openpyxl.load_workbook(p);w.active['B3']='T+2';w.save(p);self.assertFalse(any(q['name']=='Периоды выбранных данных' for q in precheck(self.get(p),self.req,rules)['questions']))
  # Distinct temporal values are not compared when the profile does not request it.
  rules['profiles']['test']['comparison_groups']=[];w=openpyxl.load_workbook(p);w.active['B3']='T+1';w.save(p);self.assertFalse(any(q['name']=='Периоды выбранных данных' for q in precheck(self.get(p),self.req,rules)['questions']))
 def test_numeric_text_alternative_and_area_boundary(self):
  def setup(w):s=w.active;s['A1']='Показатель';s['B1']=2025;s['C1']=2026;s['A2']='Клиентская база';s['B2']=17;s['C2']='1 234,50';s['A3']=None;s['B3']=None
  p=self.book(setup);rules={'version':'v1','profiles':{'test':{'required':{'exposure':'Клиентская база'}}}};req=copy.deepcopy(self.req);req['areas'][0]['range']='A1:C2';ex=self.get(p);r=precheck(ex,req,rules);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['parameter']=='exposure');self.assertEqual([(x['value_coordinate'],x['usable']) for x in q['candidates']],[('B2',True),('C2',False)]);self.assertEqual(q['candidates'][1]['unusable_reason'],'text_value_not_parsed')
  self.assertIn('exposure',precheck(ex,dict(req,areas=[{'sheet':'Data','range':'A1:B2','confirmed':True,'provenance':'owner'}]),rules)['draft_selection'])
  rq=self.dir/'req.json';rq.write_text(json.dumps(req));f=self.dir/'rules.json';f.write_text(json.dumps(rules));out=self.dir/'out.json';q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser.precheck_cli',str(p),'--request',str(rq),'--rules',str(f),'--output',str(out)],capture_output=True);self.assertEqual(q.returncode,0);self.assertEqual(json.loads(out.read_text())['status'],'needs_clarification')
 def test_sales_period_working_policy_and_cli(self):
  p=self.book();req=copy.deepcopy(self.req);req['profile']='sales';req['areas']=[];values={'exposure':(100,'2025'),'conversion':(0.1,'2025'),'deal_income':(10,'2025'),'period':('2026',None),'cost':(0,'2026')};req['context_sources']={k:[{'id':k,'value':value,'period':period,'confirmed':True,'provenance':'owner','context_version':'ctx-v1'}] for k,(value,period) in values.items()};ex=self.get(p);legacy={'version':'legacy-test','profiles':{'sales':{'required':{'exposure':'Объём','conversion':'Конверсия','deal_income':'Доход','period':{'name':'Период','type':'text'},'cost':'Расходы'},'comparison_groups':[{'id':'period','kind':'period','fields':['period','exposure','conversion','deal_income','cost'],'unknown':'clarify'}]}}};r=precheck(ex,req,legacy);self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);self.assertTrue(any(x['name']=='Периоды выбранных данных' for x in r['questions']))
  rq=self.dir/'req.json';rq.write_text(json.dumps(req));f=self.dir/'legacy.json';f.write_text(json.dumps(legacy));out=self.dir/'out.json';q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser.precheck_cli',str(p),'--request',str(rq),'--rules',str(f),'--output',str(out)],capture_output=True);self.assertEqual(q.returncode,0);self.assertEqual(json.loads(out.read_text())['status'],'needs_clarification')
  for key in ('exposure','conversion','deal_income'):req['context_sources'][key][0]['period']='2026'
  r=precheck(ex,req,legacy);self.assertFalse(any(q['name']=='Периоды выбранных данных' for q in r['questions']));self.assertIn('cost',r['draft_selection'])
 def test_period_alternatives_boolean_date_and_error(self):
  import datetime
  for val,reason in [(True,'boolean_not_numeric'),(False,'boolean_not_numeric'),(datetime.datetime(2026,1,1),'date_not_numeric'),('#DIV/0!','excel_error'),('неизвестное значение','text_value_not_parsed')]:
   with self.subTest(value=val):
    def setup(w):s=w.active;s['A1']='Показатель';s['B1']=2025;s['C1']=2026;s['A2']='Клиентская база';s['B2']=17;s['C2']=val;s['A3']=None;s['B3']=None
    p=self.book(setup);rules={'version':'v1','profiles':{'test':{'required':{'exposure':'Клиентская база'}}}};req=copy.deepcopy(self.req);req['areas'][0]['range']='A1:C2';ex=self.get(p);r=precheck(ex,req,rules);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['parameter']=='exposure');self.assertEqual([x['value_coordinate'] for x in q['candidates']],['B2','C2']);self.assertFalse(q['candidates'][1]['usable']);self.assertEqual(q['candidates'][1]['unusable_reason'],reason)
    old=parse(p,profile='losses',task_id='task',version_id='file-v1',scope_sheet='Data',scope_range='A1:C2');self.assertEqual(next(x for x in old['checks'] if x['parameter']=='exposure')['status'],'ambiguous')
    req['areas'][0]['range']='A1:B2';self.assertFalse(any(q['name']=='Периоды выбранных данных' for q in precheck(ex,req,rules)['questions']))
 def test_boolean_alternative_cli(self):
  def setup(w):s=w.active;s['A1']='Показатель';s['B1']=2025;s['C1']=2026;s['A2']='Клиентская база';s['B2']=17;s['C2']=True;s['A3']=None;s['B3']=None
  p=self.book(setup);original=p.read_bytes();req=copy.deepcopy(self.req);req['areas'][0]['range']='A1:C2';rules={'version':'v1','profiles':{'test':{'required':{'exposure':'Клиентская база'}}}};rq=self.dir/'req.json';rq.write_text(json.dumps(req));f=self.dir/'rules.json';f.write_text(json.dumps(rules));out=self.dir/'out.json';q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser.precheck_cli',str(p),'--request',str(rq),'--rules',str(f),'--output',str(out)],capture_output=True);self.assertEqual(q.returncode,0);r=json.loads(out.read_text());self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);self.assertEqual(p.read_bytes(),original)
if __name__=='__main__':unittest.main()
