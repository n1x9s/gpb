import { describe, expect, it } from 'vitest';
import { analyticsCsv, csvCell } from '../src/analyticsCsv';

describe('analytics CSV',()=>{
 it('quotes CSV metacharacters and prevents spreadsheet formula execution',()=>{
  expect(csvCell('=1+1')).toBe('"\'=1+1"');
  expect(csvCell(' \t@cmd')).toBe('"\' \t@cmd"');
  expect(csvCell('\ttext')).toBe('"\'\ttext"');
  expect(csvCell('\u0000=1')).toBe('"\'\u0000=1"');
  expect(csvCell('line;"quoted"\nnext')).toBe('"line;""quoted""\nnext"');
  expect(csvCell('ordinary')).toBe('"ordinary"');
 });
 it('exports precisely the loaded aggregate rows, zeroes, and safe sums',()=>{
  const csv=analyticsCsv({total:1,without_amount:0,counts:[{status:'=cmd',department:'Команда;1',stage:'idea',initiatives:1}],effects:[{status:'verified',department:'Команда',kind:'forecast',period:'annual',initiatives:1,total_kopecks:12345}],monthly:[{month:'2026-01',initiatives:1}]});
  expect(csv.startsWith('\uFEFF')).toBe(true);
  expect(csv).toContain('"\'=cmd";"Команда;1"');
  expect(csv).toContain('"123,45 ₽"');
  expect(csv).toContain('"2026-01";"1"');
  expect(csv).not.toContain('"=cmd"');
 });
});
it('includes each manual-plan component with launch and effect year',()=>{const csv=analyticsCsv({total:1,without_amount:1,counts:[],effects:[],monthly:[],financial:[{effect_year:2026,launch_year:2025,quarter:2,quarter_complete:true,team:'=cmd',department:'Отдел',income:0,payroll:100,infrastructure:200,equipment:300,hiring:400,initiatives:1}]});expect(csv).toContain('"Показатели • Доход";"";"Отдел";"\'=cmd";"Квартал 2";"1";"0,00 ₽";"2025";"2026"');expect(csv).toContain('"Показатели • Найм"');expect(csv).toContain('Результаты модельной проверки • Без денежной суммы')});
