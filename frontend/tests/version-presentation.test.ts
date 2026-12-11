import { describe, expect, it } from 'vitest';
import { attemptLabel, findVersionLabel, versionLabel } from '../src/versionPresentation';
describe('version and attempt presentation',()=>{
 it('uses the real version number, never the ID',()=>{const id='11111111-2222-4333-8444-555555555555';expect(findVersionLabel(id,[{id,version_no:12}])).toBe('Версия 12');expect(findVersionLabel(id,[])).toBe('Номер версии пока недоступен');expect(findVersionLabel(id,[{id,version_no:null}])).toBe('Номер версии пока недоступен');expect(findVersionLabel(null,[])).toBe('Версия ещё не опубликована');expect(versionLabel(0)).toBe('Номер версии пока недоступен')});
 it('shows only an actual attempt number',()=>{expect(attemptLabel(0)).toBe('Попытка 0');expect(attemptLabel(3)).toBe('Попытка 3');expect(attemptLabel(undefined)).toBe('Номер попытки не указан')});
});
