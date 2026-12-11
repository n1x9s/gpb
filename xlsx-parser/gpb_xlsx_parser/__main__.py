import argparse,json,os,sys,tempfile
from pathlib import Path
from . import parse,ParserError

def same_target(source, output):
    source=Path(source); output=Path(output)
    if source.resolve()==output.resolve(): return True
    try: return os.path.samefile(source,output)
    except FileNotFoundError: return False

def main():
 p=argparse.ArgumentParser(description='Extract XLSX facts and cautious parameter candidates locally.')
 p.add_argument('input'); p.add_argument('--output',required=True); p.add_argument('--profile',default='auto'); p.add_argument('--config'); p.add_argument('--task-id'); p.add_argument('--version-id'); p.add_argument('--scope-sheet'); p.add_argument('--scope-range'); a=p.parse_args()
 # Never write an error report to an alias of the input.
 try:
  if same_target(a.input,a.output):
   print('Output must differ from input.',file=sys.stderr); return 1
 except OSError:
  print('Cannot validate output path.',file=sys.stderr); return 1
 try:
  result=parse(a.input,profile=a.profile,config_path=a.config,task_id=a.task_id,version_id=a.version_id,scope_sheet=a.scope_sheet,scope_range=a.scope_range); code=0
 except ParserError as e:
  result={'schema_version':'1.0','task_id':a.task_id,'version_id':a.version_id,'source_sha256':getattr(e,'source_sha256',None),'processing_status':'failed','error':{'code':e.code,'message':str(e)},'warnings':[],'limitations':['No parameter assessment was performed.']}; code=1
 temp=None
 try:
  payload=json.dumps(result,ensure_ascii=False,indent=2,allow_nan=False)+'\n'
  # Write to a new inode; never truncate an existing path, including a hardlink.
  with tempfile.NamedTemporaryFile(mode='w',encoding='utf-8',dir=Path(a.output).parent,delete=False) as f:
   temp=f.name; f.write(payload)
  if same_target(a.input,a.output): raise OSError('Output aliases input')
  os.replace(temp,a.output); temp=None
 except (OSError,ValueError,TypeError):
  print('Could not write JSON output safely.',file=sys.stderr); return 1
 finally:
  if temp:
   try: os.unlink(temp)
   except OSError: pass
 return code
if __name__=='__main__': sys.exit(main())
