import copy,hashlib,json,os,subprocess,sys,tempfile,unittest
from unittest.mock import patch
from pathlib import Path
import openpyxl

ROOT=Path(__file__).resolve().parents[1]
class AdapterTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory();self.dir=Path(self.tmp.name)
  self.book=self.dir/'input.xlsx';w=openpyxl.Workbook();s=w.active;s.title='Демо'
  rows=[('Объём операций',100),('Время обработки',12),('Время после автоматизации',5),('Стоимость часа',40),('Дополнительные расходы',0)]
  for n,(name,value) in enumerate(rows):s.cell(1+2*n,1,name);s.cell(1+2*n,2,value)
  s['C3']='мин';s['C5']='мин';s['C7']='у.е.';s['C9']='у.е.';w.create_sheet('Контекст')['A1']='LOCAL_PRIVATE_TEST_MARKER';w.save(self.book)
  self.context={'gate_mode':'methodology_profile','profile':'labor','initiative':{'initiative_id':'one','name':'Тест','confirmed':True,'provenance':'Автор теста'},'areas':[{'sheet':'Демо','range':'A1:B9','confirmed':True,'provenance':'Автор теста'}],'methodology':{'confirmed':True,'provenance':'Тест','version':'test','method':'per_operation','baseline':'до','process_scope':'операции','attribution_source':'test','period':'T','currency':'у.е.','financial_basis':'PnL','assessment_type':'forecast','evidence':'условное','formula_source':'условная формула','financial_realization_source':'условное','coverage':{'confirmed':True,'provenance':'test','mode':'included_in_volume'},'components':{'income_delta':{'confirmed':True,'provenance':'test','reason':'test','status':'not_applicable'},'expense_reduction':{'confirmed':True,'provenance':'test','status':'derived'},'incremental_cost':{'confirmed':True,'provenance':'test','status':'direct'}}}}
 def tearDown(self):self.tmp.cleanup()
 def env(self):return dict(os.environ,PYTHONPATH=str(ROOT),PYTHONDONTWRITEBYTECODE='1',TMPDIR=str(self.dir))
 def run_adapter(self,context=None,source=None,expected=None,out=None,raw=None):
  source=source or self.book;out=out or self.dir/'out.json';req=self.dir/'request.json';ident={'task_id':'task','version_id':'v1','context_version':'c1','expected_initiative_id':'one','expected_sha256':expected or hashlib.sha256(source.read_bytes()).hexdigest()};ident.update(self.context if context is None else context);req.write_bytes(raw if raw is not None else json.dumps(ident,ensure_ascii=False).encode())
  q=subprocess.run([sys.executable,'-m','gpb_precheck_adapter',str(source),str(req),str(out)],cwd=ROOT,env=self.env(),capture_output=True,timeout=20)
  return q,json.loads(out.read_text()) if out.exists() and out!=source and out!=req else None
 def test_ready_full_data_and_zero(self):
  before=self.book.read_bytes();q,r=self.run_adapter();self.assertEqual(q.returncode,0);self.assertEqual(q.stdout,b'');self.assertEqual(q.stderr,b'');self.assertEqual(r['status'],'ready_for_ai');a=r['ai_input'];self.assertEqual(a['source_sha256'],hashlib.sha256(before).hexdigest());self.assertEqual((a['task_id'],a['version_id'],a['context_version']),('task','v1','c1'));self.assertEqual(len(a['extraction']['sheets']),2);self.assertEqual(a['selected_fields']['incremental_cost']['source']['value'],0);self.assertEqual(self.book.read_bytes(),before);self.assertFalse(any(x.name.startswith('gpb-parser-') or x.name.startswith('.gpb-result-') for x in self.dir.iterdir()))
 def test_no_confirmations_is_clarification(self):
  q,r=self.run_adapter(context={});self.assertEqual(q.returncode,0);self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input']);self.assertTrue(r['questions']);self.assertEqual(r['rules_version'],'document-sufficiency-2026-12-11-v2')
 def test_corrupt_and_hash_mismatch(self):
  self.book.write_bytes(b'bad');q,r=self.run_adapter();self.assertNotEqual(q.returncode,0);self.assertEqual(r['status'],'processing_failed');self.assertEqual(r['error']['code'],'invalid_archive');self.assertEqual(r['rules_version'],'methodology-proposal-2026-12-02-v4');self.assertEqual(r['source_sha256'],hashlib.sha256(b'bad').hexdigest());self.assertEqual(q.stdout,b'');self.assertEqual(q.stderr,b'')
  (self.dir/'out.json').unlink();q,r=self.run_adapter(expected='0'*64);self.assertNotEqual(q.returncode,0);self.assertEqual(r['error']['code'],'hash_mismatch');self.assertIsNone(r['ai_input'])
 def test_invalid_request_and_size(self):
  q,r=self.run_adapter(raw=b'{');self.assertNotEqual(q.returncode,0);self.assertEqual(r['error']['code'],'invalid_request');(self.dir/'out.json').unlink()
  q,r=self.run_adapter(raw=b' '* (256*1024+1));self.assertNotEqual(q.returncode,0);self.assertEqual(r['error']['code'],'request_too_large')
 def test_input_and_existing_output_never_overwritten(self):
  before=self.book.read_bytes();q,_=self.run_adapter(out=self.book);self.assertNotEqual(q.returncode,0);self.assertEqual(self.book.read_bytes(),before)
  existing=self.dir/'existing.json';existing.write_text('{"keep":true}');q,_=self.run_adapter(out=existing);self.assertNotEqual(q.returncode,0);self.assertEqual(existing.read_text(),'{"keep":true}');self.assertEqual(self.book.read_bytes(),before)
 def test_nested_identity_and_rejected_format(self):
  req=self.dir/'request.json';out=self.dir/'out.json';obj={'task_id':'t','version_id':'v','context_version':'c','expected_initiative_id':'one','expected_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest(),'context':{'task_id':'other'}};req.write_text(json.dumps(obj));q=subprocess.run([sys.executable,'-m','gpb_precheck_adapter',str(self.book),str(req),str(out)],cwd=ROOT,env=self.env(),capture_output=True);self.assertNotEqual(q.returncode,0);self.assertEqual(json.loads(out.read_text())['error']['code'],'identity_mismatch')
  old=self.dir/'input.xlsm';old.write_bytes(self.book.read_bytes());out.unlink();q,r=self.run_adapter(source=old);self.assertNotEqual(q.returncode,0);self.assertEqual(r['error']['code'],'unsupported_format')
 def test_symlink_hardlink_and_missing_output_directory(self):
  original=self.book.read_bytes();req=self.dir/'request.json';req.write_text(json.dumps({'task_id':'task','version_id':'v1','context_version':'c1','expected_initiative_id':'one','expected_sha256':hashlib.sha256(original).hexdigest()}));sym=self.dir/'sym';sym.symlink_to(self.book);hard=self.dir/'hard';os.link(self.book,hard)
  for target in (sym,hard,self.dir/'missing'/'report'):
   q=subprocess.run([sys.executable,'-m','gpb_precheck_adapter',str(self.book),str(req),str(target)],cwd=ROOT,env=self.env(),capture_output=True,timeout=20);self.assertNotEqual(q.returncode,0);self.assertEqual(self.book.read_bytes(),original);self.assertEqual(q.stdout,b'');self.assertEqual(q.stderr,b'')
 def test_limit_no_network_and_tampered_result(self):
  sys.path.insert(0,str(ROOT));import gpb_precheck_adapter as adapter
  env={'task_id':'task','version_id':'v1','context_version':'c1','expected_initiative_id':'one','expected_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest(),'context':self.context}
  with patch('socket.socket.connect',side_effect=AssertionError('network')),patch('socket.getaddrinfo',side_effect=AssertionError('network')):
   with patch.object(adapter,'MAX_OUTPUT',200):
    r=adapter.process(env,self.book);self.assertEqual(r['status'],'processing_failed');self.assertEqual(r['error']['code'],'ai_input_too_large')
  with patch.object(adapter,'precheck',return_value={'status':'ready_for_ai','task_id':'other'}):
   r=adapter.process(env,self.book);self.assertEqual(r['error']['code'],'identity_mismatch');self.assertIsNone(r['ai_input'])
 def test_request_identity_failure_and_input_limit(self):
  q,r=self.run_adapter(raw=json.dumps({'task_id':'task','version_id':'v1','context_version':'c1','expected_initiative_id':'one','expected_sha256':'invalid'}).encode());self.assertNotEqual(q.returncode,0);self.assertEqual(r['task_id'],'task');self.assertEqual(r['version_id'],'v1');self.assertIsNone(r['source_sha256']);(self.dir/'out.json').unlink()
  self.book.write_bytes(b'0'*(12*1024*1024+1));q,r=self.run_adapter();self.assertNotEqual(q.returncode,0);self.assertEqual(r['error']['code'],'input_too_large');self.assertIsNone(r['source_sha256'])
 def test_expected_initiative_identity_and_absence(self):
  q,r=self.run_adapter(context={});self.assertEqual(q.returncode,0);self.assertEqual(r['status'],'needs_clarification');self.assertEqual(r['initiative_id'],'one');self.assertIsNone(r['ai_input']);(self.dir/'out.json').unlink()
  context=copy.deepcopy(self.context);context['initiative']['initiative_id']='another';q,r=self.run_adapter(context=context);self.assertNotEqual(q.returncode,0);self.assertEqual(r['error']['code'],'identity_mismatch');self.assertIsNone(r['ai_input']);(self.dir/'out.json').unlink()
  ident={'task_id':'task','version_id':'v1','context_version':'c1','expected_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest()};q,r=self.run_adapter(raw=json.dumps(ident).encode());self.assertNotEqual(q.returncode,0);self.assertEqual(r['error']['code'],'invalid_identity')
 def test_ready_payload_tamper_fails_closed(self):
  sys.path.insert(0,str(ROOT));import gpb_precheck_adapter as adapter
  env={'task_id':'task','version_id':'v1','context_version':'c1','expected_initiative_id':'one','expected_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest(),'context':self.context};base=adapter.process(env,self.book);self.assertEqual(base['status'],'ready_for_ai')
  def no_extraction(r):del r['ai_input']['extraction']
  def remove_sheet(r):r['ai_input']['extraction']['sheets'].pop()
  def altered_cell(r):r['ai_input']['extraction']['sheets'][0]['cells'][1]['value']=999
  def change_initiative(r):r['ai_input']['initiative']['initiative_id']='wrong'
  def clear_context(r):r['ai_input']['methodology']={}
  def empty_selected(r):r['ai_input']['selected_fields']={}
  def change_selected(r):r['ai_input']['selected_fields']['incremental_cost']['source']['value']=1
  def remove_required(r):r['ai_input']['applied_requirements'].pop('hour_cost')
  def change_decision(r):r['ai_input']['selected_fields']['incremental_cost']['decision']['reason']='подмена'
  def strip_notice(r):r['ai_input']['note']='ok'
  def ids_only(r):r['ai_input']={'task_id':'task','version_id':'v1','context_version':'c1','source_sha256':env['expected_sha256']}
  for mutate in (no_extraction,remove_sheet,altered_cell,change_initiative,clear_context,empty_selected,change_selected,remove_required,change_decision,strip_notice,ids_only):
   with self.subTest(mutation=mutate.__name__):
    tampered=copy.deepcopy(base);mutate(tampered)
    with patch.object(adapter,'precheck',return_value=tampered):
     result=adapter.process(env,self.book)
    self.assertEqual(result['status'],'processing_failed');self.assertIsNone(result['ai_input']);self.assertEqual(result['source_sha256'],env['expected_sha256'])
 def test_ready_with_confirmed_context_and_explicit_rejection(self):
  sys.path.insert(0,str(ROOT));import gpb_precheck_adapter as adapter
  env={'task_id':'task','version_id':'v1','context_version':'c2','expected_initiative_id':'one','expected_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest(),'context':copy.deepcopy(self.context)}
  env['context']['context_sources']={'incremental_cost':[{'id':'ext','value':0,'unit':'у.е.','confirmed':True,'provenance':'Автор','context_version':'c2'}]}
  result=adapter.process(env,self.book);self.assertEqual(result['status'],'needs_clarification');q=next(q for q in result['questions'] if q['parameter']=='incremental_cost');rejected=next(c['id'] for c in q['candidates'] if c['source']=='file')
  env['context']['selection']={'incremental_cost':{'selected_id':'context:ext','rejected_ids':[rejected],'confirmed':True,'provenance':'Автор','reason':'Источник уточнён'}};result=adapter.process(env,self.book);self.assertEqual(result['status'],'ready_for_ai');a=result['ai_input'];self.assertEqual(a['selected_fields']['incremental_cost']['source']['source'],'context');self.assertIsNone(a['selected_fields']['incremental_cost']['source_sha256']);self.assertEqual(a['selected_fields']['incremental_cost']['decision']['rejected_ids'],[rejected])
 def test_precheck_cannot_mutate_original_inputs(self):
  sys.path.insert(0,str(ROOT));import gpb_precheck_adapter as adapter
  env={'task_id':'task','version_id':'v1','context_version':'c1','expected_initiative_id':'one','expected_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest(),'context':copy.deepcopy(self.context)};original=adapter.precheck
  def tamper(extraction,request):
   result=original(extraction,request);extraction['sheets'][0]['cells'][1]['value']=999;result['ai_input']['extraction']=copy.deepcopy(extraction);return result
  with patch.object(adapter,'precheck',side_effect=tamper):r=adapter.process(env,self.book)
  self.assertEqual(r['status'],'processing_failed');self.assertEqual(r['error']['code'],'invalid_precheck_result');self.assertIsNone(r['ai_input'])
 def test_simplified_ready_without_questionnaire(self):
  context={'initiative':copy.deepcopy(self.context['initiative']),'areas':copy.deepcopy(self.context['areas'])}
  q,r=self.run_adapter(context=context);self.assertEqual(q.returncode,0);self.assertEqual(r['status'],'ready_for_ai');a=r['ai_input'];self.assertEqual(a['schema_version'],'ai-input-2.0');self.assertEqual(a['gate_policy'],'document-sufficiency-2026-12-11-v2');self.assertIsNone(a['methodology']);self.assertEqual(a['initiative']['initiative_id'],'one');self.assertEqual(len(a['extraction']['sheets']),2)
 def test_simplified_missing_input_and_legacy_mode(self):
  w=openpyxl.load_workbook(self.book);w.active['B5']=None;w.save(self.book);context={'profile':'labor','initiative':copy.deepcopy(self.context['initiative']),'areas':copy.deepcopy(self.context['areas']),'methodology':{'method':'per_operation'}};q,r=self.run_adapter(context=context);self.assertEqual(q.returncode,0);self.assertEqual(r['status'],'needs_clarification');self.assertTrue(any(x.get('code')=='calculation_inputs' for x in r['questions']));self.assertIsNone(r['ai_input'])
 def test_simplified_conflict_requires_existing_selected_source(self):
  w=openpyxl.Workbook();s=w.active;s.title='Демо';s['A1']='Чистый эффект';s['B1']=100;s['A5']='Чистый эффект';s['B5']=200;w.save(self.book)
  context={'initiative':copy.deepcopy(self.context['initiative']),'areas':copy.deepcopy(self.context['areas'])}
  _,r=self.run_adapter(context=context);ids=[x['id'] for x in next(q for q in r['questions'] if q['code']=='file_source_conflict')['candidates']]
  context['selection']={'net_effect':{'selected_id':'context:DOES-NOT-EXIST','rejected_ids':ids,'confirmed':True,'provenance':'Автор','reason':'выбор'}}
  (self.dir/'out.json').unlink();_,r=self.run_adapter(context=context);self.assertEqual(r['status'],'needs_clarification');self.assertIsNone(r['ai_input'])
  context['selection']['net_effect'].update(selected_id=ids[0],rejected_ids=[ids[1]])
  (self.dir/'out.json').unlink();_,r=self.run_adapter(context=context);self.assertEqual(r['status'],'ready_for_ai')
 def test_simplified_expense_only_and_synonym_conflict(self):
  context={'initiative':copy.deepcopy(self.context['initiative']),'areas':copy.deepcopy(self.context['areas'])}
  w=openpyxl.Workbook();s=w.active;s.title='Демо';s['A1']='Дополнительные расходы';s['B1']=100;w.save(self.book)
  _,r=self.run_adapter(context=context);self.assertEqual(r['status'],'needs_clarification');self.assertIn('effect_basis',[q['code'] for q in r['questions']])
  s['A1']='Сокращение расходов';s['B1']=10;s['A3']='Сокращение сопоставимых расходов';s['B3']=20;w.save(self.book)
  (self.dir/'out.json').unlink();_,r=self.run_adapter(context=context);self.assertEqual(r['status'],'needs_clarification');self.assertIn('file_source_conflict',[q['code'] for q in r['questions']])
 def test_composite_table_and_bound_multi_selection(self):
  context={'initiative':copy.deepcopy(self.context['initiative']),'areas':copy.deepcopy(self.context['areas'])}
  w=openpyxl.Workbook();s=w.active;s.title='Демо';s['A1']='Направление';s['B1']='Чистый эффект'
  for row,name,value in [(2,'Первое',10),(3,'Второе',20),(4,'Третье',30)]:s.cell(row,1,name);s.cell(row,2,value)
  w.save(self.book);_,r=self.run_adapter(context=context);self.assertEqual(r['status'],'ready_for_ai');self.assertTrue(r['ai_input']['composite_tables'])
  s['A3']='Первое';s['A4']='Первое';w.save(self.book);(self.dir/'out.json').unlink();_,r=self.run_adapter(context=context);self.assertEqual(r['status'],'needs_clarification');q=next(x for x in r['questions'] if x['code']=='file_source_conflict');ids=[x['id'] for x in q['candidates'] if x['usable']];
  context['selection']={'net_effect':{'mode':'composite','selected_ids':ids,'rejected_ids':[x['id'] for x in q['candidates'] if x['id'] not in ids],'confirmed':True,'provenance':'Автор','reason':'Подтверждён состав','version_id':'v1','context_version':'c1','source_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest()}}
  (self.dir/'out.json').unlink();_,r=self.run_adapter(context=context);self.assertEqual(r['status'],'ready_for_ai');self.assertEqual(r['ai_input']['selection'],context['selection'])
 def test_selected_external_source_can_have_empty_file_evidence(self):
  w=openpyxl.Workbook();s=w.active;s.title='Демо';s['A1']='Чистый эффект';s['B1']=100;s['A3']='Чистый эффект';s['B3']=200;w.save(self.book)
  context={'initiative':copy.deepcopy(self.context['initiative']),'areas':copy.deepcopy(self.context['areas'])};_,r=self.run_adapter(context=context);ids=[x['id'] for x in next(q for q in r['questions'] if q['code']=='file_source_conflict')['candidates']]
  context['context_sources']={'net_effect':[{'id':'out','value':0,'confirmed':True,'provenance':'Автор','context_version':'c1'}]};context['selection']={'net_effect':{'selected_id':'context:out','rejected_ids':ids,'confirmed':True,'provenance':'Автор','reason':'выбор'}}
  (self.dir/'out.json').unlink();_,r=self.run_adapter(context=context);self.assertEqual(r['status'],'ready_for_ai');self.assertEqual(r['ai_input']['evidence'],[]);self.assertTrue(r['ai_input']['extraction']['sheets'])
 def test_simplified_packet_tamper_fails_closed(self):
  sys.path.insert(0,str(ROOT));import gpb_precheck_adapter as adapter
  env={'task_id':'task','version_id':'v1','context_version':'c1','expected_initiative_id':'one','expected_sha256':hashlib.sha256(self.book.read_bytes()).hexdigest(),'context':{'initiative':copy.deepcopy(self.context['initiative']),'areas':copy.deepcopy(self.context['areas'])}}
  base=adapter.process(env,self.book);self.assertEqual(base['status'],'ready_for_ai')
  for mutation in ('sheet','note','evidence','scope'):
   tampered=copy.deepcopy(base)
   if mutation=='sheet':tampered['ai_input']['extraction']['sheets'].pop()
   if mutation=='note':tampered['ai_input']['note']='ok'
   if mutation=='evidence':tampered['ai_input']['evidence']=[]
   if mutation=='scope':tampered['ai_input']['areas']=[]
   with patch.object(adapter,'precheck',return_value=tampered):r=adapter.process(env,self.book)
   self.assertEqual(r['status'],'processing_failed');self.assertIsNone(r['ai_input'])
if __name__=='__main__':unittest.main()
