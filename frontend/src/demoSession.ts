export const DEMO_LOGIN = 'demo';
export const DEMO_PASSWORD = 'gpb-demo';
export const SESSION_KEY = 'gpb-demo-session-v1';
const MARKER = 'oleg';
export interface SessionStoragePort { getItem(key: string): string | null; setItem(key: string, value: string): void; removeItem(key: string): void }
export class DemoSession {
  constructor(private readonly storage: SessionStoragePort) {}
  read(): boolean {
    const value = this.storage.getItem(SESSION_KEY);
    if (value === null) return false;
    if (value !== MARKER) throw new Error('Повреждены данные демосессии.');
    return true;
  }
  signIn(login: string, password: string): boolean {
    if (login !== DEMO_LOGIN || password !== DEMO_PASSWORD) return false;
    this.storage.setItem(SESSION_KEY, MARKER);
    return true;
  }
  signOut(): void { this.storage.removeItem(SESSION_KEY); }
}
