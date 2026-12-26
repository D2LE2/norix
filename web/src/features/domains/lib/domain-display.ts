export type DomainStatus = 'pending' | 'provisioning' | 'active' | 'failed' | 'deleting' | 'unknown'

/** The control plane says `failed`; old versions said `error` (#234). */
export function normalizeDomainStatus(status: string | undefined | null): DomainStatus {
  const key = (status || '').trim().toLowerCase()
  if (!key) return 'pending'
  if (key === 'error') return 'failed'
  return (['pending', 'provisioning', 'active', 'failed', 'deleting'] as const).find((item) => item === key) ?? 'unknown'
}
