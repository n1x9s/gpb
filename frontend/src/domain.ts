export type Status = 'draft' | 'review' | 'clarification' | 'confirmed';
export type ProcessingState = 'pending' | 'working' | 'financial' | 'complete' | 'error' | 'incomplete' | 'unsupported' | 'offline' | 'conflict' | 'similar';
export interface Processing { actionId: string; contentRevision: string; snapshot: {title:string; description:string; fileName:string; direction:string}; state: ProcessingState; }
export interface Version { id: string; contentRevision: string; description: string; fileName: string | null; financial?: {income:number; costs:number; year:number; launchYear?:number; effectQuarters?:number[]}; updatedAt?: string; processing: Processing[]; }
export interface Event { id: string; type: 'created' | 'published' | 'clarification' | 'decision' | 'message' | 'assignment'; versionId: string; text: string; actorId?: string; at?: string; resultActionId?: string; contentRevision?: string; }
export interface Initiative { id: string; title: string; direction?: string; team?: string; executorId?: string; authorId: string; validatorId: string; reviewId: string; readers: string[]; status: Status; versions: Version[]; currentVersionId: string; events: Event[]; }
export type DemoRole = 'admin' | 'lead' | 'validator' | 'reader';
export interface Delegation { id: string; from: string; to: string; role: DemoRole; scope: string; start: string; end: string; timezone: string; reason: string; }
export interface DataState { schema: 5; initiatives: Initiative[]; permissions: Record<string, {manageParticipants: boolean; administer: boolean; viewFinance: boolean; viewFiles: boolean}>; directions: string[]; directionDetails?: Record<string, {code:string; active:boolean; lead:string}>; roles?: Record<string, DemoRole>; delegations?: Delegation[]; }
export interface StoragePort { getItem(key: string): string | null; setItem(key: string, value: string): void; removeItem(key: string): void; }
export interface Repository {
  setValidator(id: string, validatorId: string): void;
  transferInitiativeRole(id: string, role: 'validator'|'executor', target: string, reason: string): void;
  assignExecutor(id: string, executorId: string, reason: string): void; listDirections(): string[];
  create(title: string, validatorId: string, description?: string, fileName?: string | null, direction?: string): string; setReaders(id: string, readers: string[]): void; addDirection(name: string, code?: string, lead?: string, active?: boolean): void;
  startProcessing(id: string, versionId: string, actionId: string): void; advanceProcessing(id: string, versionId: string, actionId: string): void; finishProcessing(id: string, versionId: string, actionId: string, state: Exclude<ProcessingState, 'pending'|'working'|'financial'>): void;
  list(): Initiative[]; get(id: string): Initiative; saveDraft(id: string, title: string, description: string, fileName: string | null): void;
  publish(id: string): void; requestClarification(id: string, versionId: string, text: string): void;
  addVersion(id: string, description: string, fileName: string | null): void;
  decide(id: string, versionId: string, actionId: string): void; message(id: string, text: string): void;
  reset(): void;
}
