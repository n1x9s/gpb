import type { HistoryVersion } from './apiClient'

// The same run may receive clarification and approval without another upload.
// Match the registry's ORDER BY revision DESC, independently of display order.
export function latestDecision(file: HistoryVersion | undefined, run: string | null) {
  if (!file || !run) return null
  let latest: HistoryVersion['reviews'][number] | undefined
  for (const review of file.reviews) {
    if (review.run_id !== run) continue
    if (!latest || (review.revision ?? 0) >= (latest.revision ?? 0)) latest = review
  }
  return latest?.decision ?? null
}
