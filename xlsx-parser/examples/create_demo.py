"""Create two synthetic workbooks and a request; never uses real data."""
import argparse,json
from pathlib import Path
import openpyxl
p=argparse.ArgumentParser();p.add_argument('directory');args=p.parse_args();d=Path(args.directory);d.mkdir(parents=True,exist_ok=True)
for name,missing in [('ready.xlsx',False),('missing.xlsx',True)]:
 w=openpyxl.Workbook();s=w.active;s.title='Демо'
 rows=[('Объём операций',100),('Время обработки',12),('Время после автоматизации',5),('Охват автоматизации',0.8),('Стоимость часа',40),('Дополнительные расходы',None if missing else 0)]
 for n,(label,value) in enumerate(rows):s.cell(1+2*n,1,label);s.cell(1+2*n,2,value)
 s['C3']='мин';s['C5']='мин';s['C9']='у.е.';s['C11']='у.е.';w.create_sheet('Контекст')['A1']='Синтетический учебный пример';w.save(d/name)
request={'task_id':'demo','version_id':'file-v1','profile':'labor','context_version':'demo-v1','initiative':{'initiative_id':'demo-one','name':'Учебная инициатива','confirmed':True,'provenance':'Автор синтетического примера'},'areas':[{'sheet':'Демо','range':'A1:B12','confirmed':True,'provenance':'Автор синтетического примера'}]}
request['methodology']={'confirmed':True,'provenance':'Автор синтетического примера','version':'учебная-версия','method':'per_operation','baseline':'сопоставимый процесс без ИИ','process_scope':'учебные операции','attribution_source':'учебное допущение','period':'T','currency':'у.е.','financial_basis':'PnL','assessment_type':'forecast','evidence':'условные данные для примера','formula_source':'объём × разница времени × стоимость часа','financial_realization_source':'учебное допущение о денежной реализации','coverage':{'confirmed':True,'provenance':'Автор примера','mode':'included_in_volume'},'components':{'income_delta':{'confirmed':True,'provenance':'Автор примера','status':'not_applicable','reason':'учебное обоснование'},'expense_reduction':{'confirmed':True,'provenance':'Автор примера','status':'derived'},'incremental_cost':{'confirmed':True,'provenance':'Автор примера','status':'direct'}}}
(d/'request.json').write_text(json.dumps(request,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
print('Созданы учебные файлы в',d)
