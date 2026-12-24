export class ApiError extends Error {
  constructor(message:string, public readonly status:number, public readonly code:string, public readonly requestId?:string){ super(message); }
}
export type User = {id:string;role:'author'|'reviewer'|'manager'|'admin';workspace_admin?:boolean};
export type CardInput = {title:string;description:string;department:string;stage:string;process:string;expected_outcome:string;reviewer_id?:string};
export type Card = CardInput & {auto_returned?:boolean;external_id?:string|null;board_status?:"draft"|"review"|"clarification"|"confirmed";version_no?:number|null;id:string;created_by:string;revision:number;can_review?:boolean;observer_only?:boolean;observer_summary?:Array<{period:string;kind:'forecast'|'actual'|null;} & ({total:string}|{conditional:boolean;income:string;savings:string;expense:string;net:string})>|null;snapshot_current?:boolean|null;current_version_id:string|null;current_task_id:string|null;processing_status:string|null;current_step?:string|null;validation_status:string|null;validation_task_id:string|null;current_finance_status:string|null;novelty_status:string|null; finance?:Finance|null;novelty?:Novelty|null;amount?:Money|null;versions?:Array<{id:string;version_no:number|null;publication_status:string}>};
export type Money = {kopecks:number;unit:string;period:string;kind:string;sheet?:string;cell?:string};
export type Finance = {auto_returned?:boolean;status:string;source?:string;label?:string;method?:string;amount?:Money|null;checks?:Array<{method_rule?:string;verified_by?:'model'|'server';severity?:'blocker'|'clarification'|'recommendation';finding_id?:string;rule:string;outcome:string;explanation:string;next_action?:string;evidence?:Array<{sheet:string;cell:string}>}>};
export type Novelty = {status:string;source?:string;matches?:Array<{initiative_id:string;title:string;reason:string}>};
export type Task = {task_id:string;version_id:string;initiative_id:string;processing_status:'queued'|'running'|'waiting_clarification'|'waiting_manual_review'|'manual_reviewed'|'completed'|'failed';step:string;attempt:number;result_id?:string|null;finance?:Finance|null;novelty?:Novelty|null;error_code?:string|null;error_message?:string|null;block_reason?:string|null};
export type Message = {id:string;initiative_id:string;version_id:string;version_no:number|null;author_id:string;text:string;created_at:string};
export type HistoryVersion = {version_id:string;version_no:number|null;filename:string;publication_status:string;tasks:Array<{task_id:string;status:string;step:string;attempt?:number|null;finance?:Finance|null;novelty?:Novelty|null;error_code?:string|null;block_reason?:string|null}>;reviews:Array<{id:string;revision?:number;run_id?:string;decision:string;comment:string;reviewer_id:string;review_mode?:string}>};
export type ImportedMoney = {conditional_units?:boolean;period:string;income:number;expense:number;savings?:number;savings_source?:string;income_source:string;expense_source:string;id?:string;title?:string;department?:string};
export type FinancialAggregate = {effect_year:number;launch_year:number;quarter:number;quarter_complete:boolean;team:string;department:string;income:number;payroll:number;infrastructure:number;equipment:number;hiring:number;initiatives:number};
export type Estimate = {
  kind: 'resource' | 'potential_income' | 'risk_limit';
  amount: string;
  unit: string;
  period: string;
  source: string;
  label: string;
  warning: string;
  id?: string;
  title?: string;
  department?: string;
};
export function checkEstimates(rows: unknown): asserts rows is Estimate[] | undefined {
  if (rows === undefined) return;
  if (!Array.isArray(rows) || !rows.every(row =>
    row && ['resource','potential_income','risk_limit'].includes(row.kind)
    && typeof row.amount === 'string' && /^[+-]?\d+(?:\.\d+)?$/.test(row.amount)
    && ['unit','period','source','label','warning'].every(key => typeof row[key] === 'string')
    && ['id','title','department'].every(key => row[key] === undefined || typeof row[key] === 'string')
  )) throw Error('Некорректные данные об оценках из расчёта.');
}
export type Analytics = {annual?:import("./annual").Source[];estimates?:Estimate[];imported?:ImportedMoney[];financial?:FinancialAggregate[];total:number;counts:Array<{status:string;decision?:'approved'|'changes_requested'|'none';department:string;stage:string;initiatives:number}>;effects:Array<{status:string;department:string;kind:string;period:string;initiatives:number;total_kopecks:number|string}>;without_amount:number;monthly:Array<{month:string;initiatives:number}>};
export type Accepted = {task_id:string;version_id?:string;initiative_id?:string;processing_status:string;status_url?:string;context_version?:string};
function basic(login:string,password:string):string {const bytes=new TextEncoder().encode(`${login}:${password}`);return `Basic ${btoa(Array.from(bytes,b=>String.fromCharCode(b)).join(''))}`;}
export class ApiClient {
  private authorization:string;
  private csrfToken:string|null=null;
  private cookieMode=false;
  constructor(login:string,password:string,private onUnauthorized:()=>void=()=>{}){this.authorization=basic(login,password)}
  clear(){this.authorization='';this.csrfToken=null}
  static cookie(token:string,onUnauthorized:()=>void=()=>{}){const c=new ApiClient('','',onUnauthorized);c.authorization='';c.cookieMode=true;c.csrfToken=token;return c}
  static async session(method:'GET'|'POST',login='',password=''):Promise<{user:User;csrf_token:string}>{const headers=new Headers();if(method==='POST')headers.set('Authorization',basic(login,password));let response:Response;try{response=await fetch('/api/v1/session',{method,headers,credentials:'same-origin',redirect:'error'})}catch{throw new ApiError('Нет связи с сервером.',0,'network_error')}if(!response.ok){let data:{message?:string;code?:string}={};try{data=await response.json()}catch{}throw new ApiError(data.message||`Ошибка сервера (${response.status}).`,response.status,data.code||'http_error')}const data=await response.json();if(!data||typeof data.csrf_token!=='string'||!data.csrf_token||!data.user||typeof data.user.id!=='string'||typeof data.user.role!=='string')throw new Error('Сервер вернул некорректную сессию.');return data}
  async endSession(){await this.request('/api/v1/session',{method:'DELETE'});this.clear()}
  async request<T>(path:string, init:RequestInit={}, key?:string, binary=false):Promise<T> {
    const url=new URL(path,window.location.origin); if(!path.startsWith('/api/v1/')||path.includes('\\')||url.origin!==window.location.origin||!url.pathname.startsWith('/api/v1/')) throw new Error('Недопустимый адрес API.');
    const headers=new Headers(init.headers);if(this.cookieMode){if(!['GET','HEAD','OPTIONS'].includes((init.method||'GET').toUpperCase())&&this.csrfToken)headers.set('X-CSRF-Token',this.csrfToken)}else headers.set('Authorization',this.authorization);if(key) headers.set('Idempotency-Key',key);
    let response:Response;try{response=await fetch(path,{...init,headers,credentials:this.cookieMode?'same-origin':'omit',redirect:'error'});}catch{throw new ApiError('Нет связи с сервером. Результат операции может быть неизвестен; повторите с теми же данными.',0,'network_error')}
    if(!response.ok){let data:{message?:string;code?:string;request_id?:string}={};try{data=await response.json()}catch{/* server or proxy returned non-JSON */}if(response.status===401)this.onUnauthorized();throw new ApiError(data.message||`Ошибка сервера (${response.status}).`,response.status,data.code||'http_error',data.request_id)}
    return (binary?await response.blob():await response.json()) as T;
  }
  me(){return this.request<User>('/api/v1/me')}
  validators(){return this.request<{items:Array<{id:string;role:string}>}>('/api/v1/validators')}
  users(){return this.request<{items:Array<{id:string;role:string}>}>('/api/v1/users')}
  list(query:URLSearchParams){return this.request<{items:Card[];total:number}>('/api/v1/initiatives?'+query)}
  detail(id:string){return this.request<Card>('/api/v1/initiatives/'+encodeURIComponent(id))}
  history(id:string,offset:number){return this.request<{versions:HistoryVersion[]}>(`/api/v1/initiatives/${encodeURIComponent(id)}/history?limit=20&offset=${offset}`)}
  async analytics(query:URLSearchParams){const data=await this.request<Analytics>('/api/v1/analytics?'+query);checkEstimates(data.estimates);return data}
  json<T>(path:string,method:string,body:unknown,key:string){return this.request<T>(path,{method,headers:{'Content-Type':'application/json'},body:JSON.stringify(body)},key)}
  upload(id:string,file:File,base:string|null,key:string){const data=new FormData();data.append('file',file);data.append('base_version_id',base??'');return this.request<Accepted>(`/api/v1/initiatives/${encodeURIComponent(id)}/uploads`,{method:'POST',body:data},key)}
  version(id:string){return this.request<{id:string;initiative_id:string;sha256:string;version_no?:number|null}>('/api/v1/file-versions/'+encodeURIComponent(id))}
  task(id:string){return this.request<Task>('/api/v1/tasks/'+encodeURIComponent(id))}
  result(id:string){return this.request<Task>('/api/v1/tasks/'+encodeURIComponent(id)+'/result')}
  download(id:string){return this.request<Blob>('/api/v1/file-versions/'+encodeURIComponent(id)+'/download',{},undefined,true)}
}
export function money(value:number|string,conditional=false):string { try {if(typeof value==='number'&&!Number.isSafeInteger(value))return 'Сумма недоступна: потеря точности';const n=BigInt(value);const neg=n<0n;const abs=neg?-n:n;return `${neg?'−':''}${(abs/100n).toLocaleString('ru-RU')},${String(abs%100n).padStart(2,'0')} ${conditional?'у.е.':'₽'}`;} catch {return 'Сумма недоступна';} }

export function decisionLabel(decision: Analytics['counts'][number]['decision']){
  switch(decision){
    case 'approved': return 'Подтверждено'
    case 'changes_requested': return 'Запрошены изменения'
    case 'none': return 'Решения пока нет'
    default: return 'Нет данных'
  }
}
