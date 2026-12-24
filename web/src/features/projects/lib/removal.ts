/** True while a delete is in progress: the container may still exist, so the row stays (#293). */
export function isRemoving(status: string | undefined | null): boolean {
  return status === 'deleting' || status === 'orphaned'
}
