"""Run extraction and preliminary sufficiency check, entirely locally."""
import argparse
import json
import os
import sys
import tempfile
from pathlib import Path
from . import parse, ParserError
from .precheck import precheck, load_rules
from .__main__ import same_target

def main(argv=None):
    p=argparse.ArgumentParser(description='Локальная предварительная проверка данных перед ИИ.')
    p.add_argument('input',help='Исходная XLSX-книга')
    p.add_argument('--request',required=True,help='JSON с профилем, подтверждённой областью и идентификаторами')
    p.add_argument('--output',required=True,help='Путь итогового JSON')
    p.add_argument('--rules',help='JSON с версионированными правилами профилей')
    p.add_argument('--config',help='JSON конфигурации извлечения')
    a=p.parse_args(argv)
    protected=[a.input,a.request]+([a.rules] if a.rules else [])+([a.config] if a.config else [])
    try:
        if any(same_target(x,a.output) for x in protected):
            print('Output должен отличаться от входных файлов.',file=sys.stderr);return 1
    except OSError:
        print('Не удалось проверить путь output.',file=sys.stderr);return 1
    req={}
    try:
        req=json.loads(Path(a.request).read_text(encoding='utf-8'))
        if not isinstance(req,dict): raise ValueError('invalid request')
        rules=load_rules(a.rules)
        extraction=parse(a.input,config_path=a.config,task_id=req.get('task_id'),version_id=req.get('version_id'))
        result=precheck(extraction,req,rules)
    except ParserError as e:
        result=precheck({'processing_status':'failed','task_id':req.get('task_id'),'version_id':req.get('version_id'),'source_sha256':getattr(e,'source_sha256',None),'error':{'code':e.code,'message':str(e)}},req)
    except (OSError,ValueError,TypeError,json.JSONDecodeError):
        result={'schema_version':'precheck-1.0','status':'processing_failed','task_id':req.get('task_id'),'version_id':req.get('version_id'),'source_sha256':None,'questions':[],'draft_selection':{},'ai_input':None,'error':{'code':'invalid_input','message':'Не удалось прочитать запрос или правила.'}}
    temp=None
    try:
        payload=json.dumps(result,ensure_ascii=False,indent=2,allow_nan=False)+'\n'
        with tempfile.NamedTemporaryFile(mode='w',encoding='utf-8',dir=Path(a.output).parent,delete=False) as f:
            temp=f.name;f.write(payload)
        if any(same_target(x,a.output) for x in protected): raise OSError('Output aliases input')
        os.replace(temp,a.output);temp=None
    except (OSError,ValueError,TypeError):
        print('Не удалось безопасно записать результат.',file=sys.stderr);return 1
    finally:
        if temp:
            try: os.unlink(temp)
            except OSError: pass
    return 1 if result['status']=='processing_failed' else 0
if __name__=='__main__': sys.exit(main())
