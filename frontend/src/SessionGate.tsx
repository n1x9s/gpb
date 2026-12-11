import { useState } from 'react';
import { DemoSession, DEMO_LOGIN, DEMO_PASSWORD } from './demoSession';
import { Workspace } from './main';

type State = 'signed-in' | 'signed-out' | 'read-error' | 'logout-error';
const session = () => new DemoSession(window.sessionStorage);
function read(): State { try { return session().read() ? 'signed-in' : 'signed-out'; } catch { return 'read-error'; } }
export function SessionGate() {
  const [state, setState] = useState<State>(read);
  const [login, setLogin] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [storageError, setStorageError] = useState(false);
  function clearSession() {
    try { session().signOut(); setState('signed-out'); setError(''); setStorageError(false); }
    catch { setState('logout-error'); }
  }
  function clearUnreadable() { try { session().signOut(); setState('signed-out'); setError(''); } catch { setError('Не удалось очистить демосессию. Повторите.'); } }
  function logout() { setPassword(''); clearSession(); }
  if (state === 'signed-in') return <Workspace onLogout={logout}/>;
  return <main className="login-page"><div className="login-brand">ГПБ <span>ИИ-инициативы</span></div><section className="login-card" aria-labelledby="login-heading"><h1 id="login-heading">Вход в рабочее пространство</h1><p>Демонстрационный вход. Не вводите реальные учётные данные.</p>
    {state === 'logout-error' ? <div role="alert"><p>Выход не завершён, повторите. При перезагрузке прежняя демосессия может восстановиться: локальный мок не может надёжно подтвердить выход.</p><button onClick={clearSession}>Повторить выход</button></div> : state === 'read-error' ? <div role="alert"><p>Не удалось прочитать демосессию или её данные повреждены. Рабочая область скрыта.</p><button onClick={()=>setState(read())}>Повторить</button> <button onClick={clearUnreadable}>Очистить демосессию</button>{error && <p>{error}</p>}</div> : <form noValidate onSubmit={e=>{ e.preventDefault(); setStorageError(false); if(!login.trim() || !password){setError('Введите логин и пароль.');return} try { if(!session().signIn(login,password)){setError('Неверный логин или пароль.');return} setPassword(''); setError(''); history.replaceState(null,'','/initiatives'); setState('signed-in'); } catch { setStorageError(true);setError('Не удалось сохранить демосессию. Повторите вход.'); } }}>
      <label htmlFor="demo-login">Логин</label><input id="demo-login" autoComplete="username" value={login} onChange={e=>setLogin(e.target.value)} aria-invalid={!!error && !storageError} aria-describedby={error?'login-error':undefined}/>
      <label htmlFor="demo-password">Пароль</label><input id="demo-password" type="password" autoComplete="current-password" value={password} onChange={e=>setPassword(e.target.value)} aria-invalid={!!error && !storageError} aria-describedby={error?'login-error':undefined}/>
      {error && <p id="login-error" role="alert" className="error">{error}</p>}<button className="primary login-submit" type="submit">Войти</button>
      <p className="login-hint">Демо: логин <strong>{DEMO_LOGIN}</strong>, пароль <strong>{DEMO_PASSWORD}</strong>.</p><p className="login-hint">Демосессия хранится в этой вкладке и не является защитой данных.</p>
    </form>}
  </section></main>;
}
