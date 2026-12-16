import hashlib,json,os,subprocess,sys,tempfile,unittest,zipfile
from pathlib import Path
import openpyxl
from unittest.mock import patch
from gpb_xlsx_parser import parse,ParserError
from gpb_xlsx_parser.parser import configuration
BOOK=Path('/Users/idg0d/Downloads/OCR Проекты Учебный Датасет v5.1 (1).xlsx')
class Tests(unittest.TestCase):
 def setUp(self): self.tmp=tempfile.TemporaryDirectory(); self.dir=Path(self.tmp.name)
 def tearDown(self): self.tmp.cleanup()
 def make(self, setup):
  p=self.dir/'input.xlsx'; w=openpyxl.Workbook(); setup(w); w.save(p); return p
 def check(self,r,k): return next(c for c in r['checks'] if c['parameter']==k)
 def test_source_reference(self):
  if not BOOK.exists(): self.skipTest('source workbook unavailable')
  before=hashlib.sha256(BOOK.read_bytes()).hexdigest(); r=parse(BOOK)
  self.assertEqual(len(r['sheets']),6); self.assertEqual(before,r['source_sha256']); self.assertEqual(before,hashlib.sha256(BOOK.read_bytes()).hexdigest())
  cs={(c['parameter'],c['label_coordinate'],c['value_coordinate']) for c in r['candidates'] if c['sheet']=='Проверка первичных документов'}
  for item in [('exposure','B3','A3'),('error_rate','B5','A5'),('incident_cost','B6','A6')]: self.assertIn(item,cs)
  sheets={s['name']:{c['coordinate']:c for c in s['cells']} for s in r['sheets']}
  self.assertEqual(sheets['Свод']['E4']['formula'],"='OCR отчётность'!K33/1000"); self.assertEqual(sheets['OCR отчётность']['H4']['formula'],'=NPV(12%, J33:L33)'); self.assertEqual(sheets['OCR отчётность']['H4']['formula_metadata']['kind'],'ArrayFormula')
 def test_zero_empty_and_ambiguity(self):
  def setup(w):
   s=w.active; s.title='one'; s['B2']='стоимость инцидента'; s['A2']=0; s['B4']='доля ошибок'; s['B6']='стоимость часа'; s['A6']=1; s['C6']=2
  p=self.make(setup); r=parse(p,profile='losses',scope_sheet='one',scope_range='A2:C2'); c=self.check(r,'incident_cost'); self.assertEqual(c['status'],'found'); self.assertEqual(c['candidates'][0]['value'],0)
  r=parse(p,profile='losses',scope_sheet='one',scope_range='B4:B4'); self.assertEqual(self.check(r,'error_rate')['status'],'not_found')
  r=parse(p,profile='labor',scope_sheet='one',scope_range='A6:C6'); c=self.check(r,'hour_cost'); self.assertEqual(c['status'],'ambiguous'); self.assertEqual({x['value_coordinate'] for x in c['candidates']},{'A6','C6'})
 def test_missing_and_error_cache(self):
  def setup(w): w.active.title='one'; w.active['A1']='стоимость инцидента'; w.active['B1']='=1/0'
  p=self.make(setup); r=parse(p,profile='losses',scope_sheet='one',scope_range='A1:B1'); self.assertEqual(self.check(r,'incident_cost')['status'],'unavailable')
  with zipfile.ZipFile(p) as z: content={n:z.read(n) for n in z.namelist()}
  n='xl/worksheets/sheet1.xml'; before=content[n]; content[n]=content[n].replace(b'<v />',b'<v></v>').replace(b'<v/>',b'<v></v>').replace(b'<c r="B1"><f>1/0</f><v></v></c>',b'<c r="B1" t="e"><f>1/0</f><v>#DIV/0!</v></c>'); self.assertNotEqual(before,content[n])
  with zipfile.ZipFile(p,'w',zipfile.ZIP_DEFLATED) as z:
   for n,b in content.items(): z.writestr(n,b)
  r=parse(p,profile='losses',scope_sheet='one',scope_range='A1:B1'); c=self.check(r,'incident_cost'); self.assertEqual(c['status'],'unavailable'); self.assertEqual(c['candidates'][0]['cached_type'],'e')
 def test_hidden_merged_protected_empty(self):
  def setup(w):
   s=w.active; s.title='hidden'; s.merge_cells('A1:B1'); s['A1']='стоимость инцидента'; s['C1']=10; s.protection.sheet=True; w.create_sheet('visible'); s.sheet_state='hidden'
  p=self.make(setup); r=parse(p,profile='losses',scope_sheet='hidden',scope_range='A1:C1'); self.assertEqual(self.check(r,'incident_cost')['status'],'found'); self.assertEqual(r['sheets'][0]['visibility'],'hidden'); self.assertTrue(r['sheets'][0]['protected'])
  p=self.make(lambda w: None); r=parse(p,profile='losses'); self.assertEqual(sum(len(s['cells']) for s in r['sheets']),0); self.assertEqual(self.check(r,'incident_cost')['status'],'not_found')
 def test_invalid_limits_and_config(self):
  p=self.dir/'bad.xlsx'; p.write_bytes(b'')
  with self.assertRaises(ParserError) as e: parse(p)
  self.assertEqual(e.exception.code,'empty_file'); p.write_bytes(b'junk')
  with self.assertRaises(ParserError) as e: parse(p)
  self.assertEqual(e.exception.code,'invalid_archive')
  p=self.make(lambda w: setattr(w.active['A1'],'value',1)); cfg=configuration(None); cfg['limits']['entry_bytes']=1; conf=self.dir/'conf.json'; conf.write_text(json.dumps(cfg))
  with self.assertRaises(ParserError) as e: parse(p,config_path=conf)
  self.assertEqual(e.exception.code,'limit_entry')
 def test_determinism_cli_and_no_cross_initiative_found(self):
  def setup(w):
   s=w.active;s.title='one';s['A1']='стоимость инцидента';s['B1']=1;s['A4']='доля ошибок';s['B4']=0.2; t=w.create_sheet('two');t['A1']='клиентская база';t['B1']=8
  p=self.make(setup); self.assertEqual(parse(p),parse(p)); r=parse(p,profile='losses'); self.assertEqual(self.check(r,'incident_cost')['status'],'ambiguous'); self.assertEqual(self.check(r,'exposure')['status'],'ambiguous')
  out=self.dir/'out.json'; proc=subprocess.run([sys.executable,'-m','gpb_xlsx_parser',str(p),'--output',str(out)],capture_output=True); self.assertEqual(proc.returncode,0); self.assertEqual(json.loads(out.read_text())['processing_status'],'completed')
 def test_custom_labels_order_scope_and_external_formula(self):
  def setup(w):
   s=w.active; s.title='B'; s['D8']='Моя величина'; s['D9']=5; s['A1']="='[other.xlsx]Sheet1'!A1"; a=w.create_sheet('A',0); a['A1']='unrelated'
  p=self.make(setup); cfg=configuration(None); cfg['parameters']['custom']={'type':'number','synonyms':['моя величина']}; cfg['profiles']['custom']=['custom']; f=self.dir/'custom.json'; f.write_text(json.dumps(cfg))
  r=parse(p,profile='custom',config_path=f,scope_sheet='B',scope_range='D8:D9'); c=self.check(r,'custom'); self.assertEqual(c['status'],'found'); self.assertEqual(c['candidates'][0]['value_coordinate'],'D9'); self.assertTrue(next(x for x in r['sheets'][1]['cells'] if x['coordinate']=='A1')['references']['external'])
 def test_cli_failure_and_range_limit(self):
  p=self.dir/'bad.xlsx'; p.write_bytes(b'bad'); out=self.dir/'out.json'; proc=subprocess.run([sys.executable,'-m','gpb_xlsx_parser',str(p),'--output',str(out)],capture_output=True); self.assertNotEqual(proc.returncode,0); self.assertEqual(json.loads(out.read_text())['error']['code'],'invalid_archive')
  p=self.make(lambda w: setattr(w.active['B2'],'value',1)); cfg=configuration(None); cfg['limits']['rows']=1; f=self.dir/'limits.json'; f.write_text(json.dumps(cfg))
  with self.assertRaises(ParserError) as e: parse(p,config_path=f)
  self.assertEqual(e.exception.code,'limit_range')
 def test_input_aliases_and_write_failure_leave_bytes(self):
  p=self.make(lambda w: setattr(w.active['A1'],'value',12)); original=p.read_bytes(); sym=self.dir/'symlink.xlsx'; sym.symlink_to(p); hard=self.dir/'hard.xlsx'; os.link(p,hard)
  for target in [p, self.dir/'.'/p.name, sym, hard, self.dir]:
   q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser',str(p),'--output',str(target)],capture_output=True); self.assertNotEqual(q.returncode,0); self.assertEqual(p.read_bytes(),original); self.assertEqual(hard.read_bytes(),original)
  q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser','input.xlsx','--output',str(p)],cwd=self.dir,env=dict(os.environ,PYTHONPATH=str(Path(__file__).resolve().parents[1])),capture_output=True); self.assertNotEqual(q.returncode,0); self.assertEqual(p.read_bytes(),original)
 def test_failed_provenance(self):
  p=self.dir/'bad.xlsx'; p.write_bytes(b'broken'); out=self.dir/'report.json'; q=subprocess.run([sys.executable,'-m','gpb_xlsx_parser',str(p),'--output',str(out),'--task-id','task','--version-id','rev'],capture_output=True); self.assertNotEqual(q.returncode,0)
  r=json.loads(out.read_text()); self.assertEqual((r['task_id'],r['version_id'],r['source_sha256']),('task','rev',hashlib.sha256(b'broken').hexdigest()))
 def test_date_epochs_serial_zero(self):
  from openpyxl.utils.datetime import CALENDAR_MAC_1904
  def setup(w):
   w.epoch=CALENDAR_MAC_1904; s=w.active; s['A1']=0; s['A1'].number_format='yyyy-mm-dd'
  p=self.make(setup); r=parse(p); a=r['sheets'][0]['cells'][0]; self.assertEqual(a['date_source']['serial'],'0'); self.assertEqual(a['date_source']['epoch'],'1904-01-01')
  w=openpyxl.Workbook();w.active['A1']=0;w.active['A1'].number_format='yyyy-mm-dd'; w.save(p); r=parse(p); a=r['sheets'][0]['cells'][0]; self.assertEqual(a['date_source']['serial'],'0'); self.assertEqual(a['date_source']['epoch'],'1899-12-30')
 def test_multi_period_candidates(self):
  def setup(w):
   s=w.active;s.title='Data';s['B1']=2026;s['C1']=2027;s['A2']='доход';s['B2']=0;s['C2']=20;s['A3']='расходы';s['B3']=3;s['C3']=4
  p=self.make(setup);cfg=configuration(None);cfg['parameters']['income']['synonyms'].append('доход'); f=self.dir/'config.json';f.write_text(json.dumps(cfg)); r=parse(p,profile='common',config_path=f,scope_sheet='Data',scope_range='A1:C3')
  for key,vals in [('income',{'B2':('2026',0),'C2':('2027',20)}),('cost',{'B3':('2026',3),'C3':('2027',4)})]:
   check=self.check(r,key);self.assertEqual(check['status'],'ambiguous'); self.assertEqual({c['value_coordinate']:(c['period'],c['value']) for c in check['candidates']},vals)
 def test_period_headers_vs_yearlike_values(self):
  for headers in [(2026,2027),('2026','2027'),('1Q T','2Q T')]:
   def setup(w):
    s=w.active;s.title='Data';s['A1']='Показатель';s['B1'],s['C1']=headers;s['A2']='доход';s['B2']=2000;s['C2']=2100;s['A3']='расходы';s['B3']=3;s['C3']=4
   p=self.make(setup);cfg=configuration(None);cfg['parameters']['income']['synonyms'].append('доход'); f=self.dir/'cfg.json';f.write_text(json.dumps(cfg));r=parse(p,profile='common',config_path=f,scope_sheet='Data',scope_range='A1:C3')
   for key,coords in [('income',('B2','C2')),('cost',('B3','C3'))]:
    check=self.check(r,key);self.assertEqual(check['status'],'ambiguous'); self.assertEqual([(c['value_coordinate'],c['period']) for c in check['candidates']],list(zip(coords,map(str,headers))))
 def test_no_header_keeps_neighbor_values_unresolved(self):
  def setup(w):
   s=w.active;s.title='Data';s['A1']='расходы';s['B1']=2000;s['C1']=2100;s['A2']='расходы';s['B2']=3;s['C2']=4
  p=self.make(setup);r=parse(p,profile='common',scope_sheet='Data',scope_range='A1:C2'); c=self.check(r,'cost');self.assertEqual(c['status'],'ambiguous');self.assertEqual([(x['value_coordinate'],x['period']) for x in c['candidates']],[('B1',None),('C1',None),('B2',None),('C2',None)])
 def test_separate_blocks_do_not_gain_false_period(self):
  def setup(w):
   s=w.active;s.title='Data';s['B1']=2026;s['C1']=2027;s['A2']='доход';s['B2']=2000;s['C2']=2100;s['A4']='расходы';s['B4']=3;s['C4']=4
  p=self.make(setup);r=parse(p,profile='common',scope_sheet='Data',scope_range='A1:C4');c=self.check(r,'cost');self.assertEqual(c['status'],'ambiguous');self.assertEqual([(x['value_coordinate'],x['period']) for x in c['candidates']],[('B4',None),('C4',None)])
 def test_partial_headers_keep_unresolved_values(self):
  for extra in ('неизвестный период', None):
   def setup(w):
    s=w.active;s.title='Data';s['A1']='Показатель';s['B1']=2026;s['C1']=extra;s['A2']='расходы';s['B2']=10;s['C2']=20
   p=self.make(setup);r=parse(p,profile='common',scope_sheet='Data',scope_range='A1:D3');check=self.check(r,'cost');self.assertEqual(check['status'],'ambiguous');self.assertEqual([(x['value_coordinate'],x['period']) for x in check['candidates']],[('B2','2026'),('C2',None)]);self.assertEqual(check['candidates'][1]['rule'],'adjacent_unresolved')
 def test_label_header_period_conflict_and_consistency(self):
  for label,expected in [('T+1','ambiguous'),('T+2','found')]:
   def setup(w):
    s=w.active;s.title='Data';s['A1']='Показатель';s['B1']='T+2';s['A2']='расходы '+label;s['B2']=10
   p=self.make(setup);r=parse(p,profile='common',scope_sheet='Data',scope_range='A1:C2');check=self.check(r,'cost');self.assertEqual(check['status'],expected);c=check['candidates'][0];self.assertEqual(c['period_conflict'],label!='T+2');self.assertEqual([(x['coordinate'],x['period']) for x in c['period_sources']],[('A2',label),('B1','T+2')]);self.assertEqual(c['period'],None if expected=='ambiguous' else 'T+2')
 def test_merge_preflight_before_load(self):
  def modify(p,refs):
   with zipfile.ZipFile(p) as z: content={n:z.read(n) for n in z.namelist()}
   n='xl/worksheets/sheet1.xml'; xml=content[n]; marker=b'</worksheet>'; merged=('<mergeCells count="%s">'%len(refs)+''.join('<mergeCell ref="%s"/>'%x for x in refs)+'</mergeCells>').encode(); self.assertIn(marker,xml); content[n]=xml.replace(marker,merged+marker)
   with zipfile.ZipFile(p,'w',zipfile.ZIP_DEFLATED) as z:
    for name,data in content.items():z.writestr(name,data)
  for refs,limits,expected in [(['A1:Z1000'],{'rows':10,'columns':10},'limit_range'),(['A1:C3','B2:D4'],{'cells':18},'limit_cells'),(['B3:A1'],{},'invalid_workbook'),(['A1:Z999999999'],{},'limit_range'),(['A0:B1'],{},'invalid_workbook')]:
   with self.subTest(refs=refs):
    p=self.make(lambda w:setattr(w.active['A1'],'value',1));modify(p,refs);cfg=configuration(None);cfg['limits'].update(limits);f=self.dir/'limits.json';f.write_text(json.dumps(cfg))
    with patch('gpb_xlsx_parser.parser.openpyxl.load_workbook') as loader:
     with self.assertRaises(ParserError) as e:parse(p,config_path=f)
     self.assertEqual(e.exception.code,expected);loader.assert_not_called()
 def test_nonstandard_sheet_relationship_blocked_before_load(self):
  p=self.make(lambda w:setattr(w.active['A1'],'value',1))
  with zipfile.ZipFile(p) as z: content={n:z.read(n) for n in z.namelist()}
  n='xl/_rels/workbook.xml.rels';self.assertIn(b'/xl/worksheets/sheet1.xml',content[n]);content[n]=content[n].replace(b'/xl/worksheets/sheet1.xml',b'/xl/worksheets/other.xml');content['xl/worksheets/other.xml']=content.pop('xl/worksheets/sheet1.xml')
  with zipfile.ZipFile(p,'w',zipfile.ZIP_DEFLATED) as z:
   for name,data in content.items():z.writestr(name,data)
  with patch('gpb_xlsx_parser.parser.openpyxl.load_workbook') as loader:
   with self.assertRaises(ParserError) as e:parse(p)
   self.assertEqual(e.exception.code,'unsupported_sheet_relationship');loader.assert_not_called()
if __name__=='__main__': unittest.main()
