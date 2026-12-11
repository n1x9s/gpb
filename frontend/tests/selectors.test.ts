import { describe,expect,it } from 'vitest';
import { fixtures } from '../src/fixtures';
import { matchesEffectQuarter, selectAnalyticsSeries, type AnalyticsSlice } from '../src/selectors';

const base:AnalyticsSlice={year:'2026',launchYear:'2026',quarter:'all',direction:'all',team:'all',state:'ready'};
function confirmed(){const state=fixtures();const item=state.initiatives.find(i=>i.id==='DEMO-042')!;item.status='confirmed';return state.initiatives;}
describe('slice selectors',()=>{
 it('selects only the same complete analytics context used by the answer',()=>{const items=confirmed();expect(selectAnalyticsSeries(items,base)?.id).toBe('DEMO-042');for(const slice of [{...base,year:'2025'},{...base,launchYear:'2025'},{...base,direction:'Другое'},{...base,team:'another'},{...base,quarter:'5'},{...base,state:'loading' as const},{...base,state:'error' as const}]) expect(selectAnalyticsSeries(items,slice)).toBeUndefined();expect(selectAnalyticsSeries(items,{...base,quarter:'2',team:'unknown'})?.id).toBe('DEMO-042');});
 it('uses only explicit quarters and does not infer a period for missing or masked financial data',()=>{const items=confirmed();const item=items.find(i=>i.id==='DEMO-042')!;expect(matchesEffectQuarter(item,'2')).toBe(true);expect(matchesEffectQuarter(items.find(i=>i.id==='DEMO-050')!,'2')).toBe(false);delete item.versions.find(v=>v.id===item.currentVersionId)!.financial;expect(matchesEffectQuarter(item,'2')).toBe(false);expect(selectAnalyticsSeries(items,base)).toBeUndefined();});
});
