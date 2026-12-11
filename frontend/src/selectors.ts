import type { Initiative } from './domain';
import { currentProcessing } from './processing';

export interface AnalyticsSlice {
  year: string;
  launchYear: string;
  quarter: string;
  direction: string;
  team: string;
  state: 'ready' | 'loading' | 'error';
}

/** Absence of an explicitly modelled quarter never becomes a positive match. */
export function matchesEffectQuarter(initiative: Initiative, quarter: string): boolean {
  if (!quarter) return true;
  const version = initiative.versions.find(v => v.id === initiative.currentVersionId);
  return version?.financial?.effectQuarters?.includes(Number(quarter)) ?? false;
}

/** Select from already-authorized data; the demo contains only one comparable series. */
export function selectAnalyticsSeries(items: Initiative[], slice: AnalyticsSlice): Initiative | undefined {
  if (slice.state !== 'ready') return undefined;
  return items.find(i => {
    const v = i.versions.find(version => version.id === i.currentVersionId);
    const f = v?.financial;
    return i.id === 'DEMO-042' && i.status === 'confirmed' && v?.id === 'v2' &&
      !!f && !!v && currentProcessing(v)?.state === 'complete' && String(f.year) === slice.year && String(f.launchYear) === slice.launchYear &&
      (slice.direction === 'all' || (i.direction ?? 'Клиентские сервисы') === slice.direction) &&
      (slice.team === 'all' || (slice.team === 'unknown' && !i.team)) &&
      (slice.quarter === 'all' || (f.effectQuarters?.includes(Number(slice.quarter)) ?? false));
  });
}
