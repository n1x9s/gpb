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
