export function versionLabel(versionNo: number | null | undefined): string {
  return typeof versionNo === 'number' && Number.isSafeInteger(versionNo) && versionNo > 0
    ? `Версия ${versionNo}` : 'Номер версии пока недоступен';
}
export function findVersionLabel(id: string | null | undefined, versions: Array<{id: string; version_no: number | null}> | undefined): string {
  if (!id) return 'Версия ещё не опубликована';
  return versionLabel(versions?.find(version => version.id === id)?.version_no);
}
export function attemptLabel(attempt: number | null | undefined): string {
  return typeof attempt === 'number' && Number.isSafeInteger(attempt) && attempt >= 0
    ? `Попытка ${attempt}` : 'Номер попытки не указан';
}
