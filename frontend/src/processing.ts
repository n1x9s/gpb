import type { Processing, Version } from './domain';
/** Only a run for the current saved content can describe the current result. */
export function currentProcessing(version: Version): Processing | undefined {
  return version.processing.filter(run=>run.contentRevision===version.contentRevision).at(-1);
}
