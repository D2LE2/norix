import { opsFetch } from '../../ops/services/ops-api'

/** A domain, and what Norix sees of it from outside (internal/api/domain_check.go). */
export type DomainPage = {
  id: string
  hostname: string
  status: string
  last_error: string
  tls_mode: string
  url: string
  app_id: string
  app_name: string
  app_status: string
  project_id: string
  /** Empty until the app has a node. */
  node: string
  no_proxy: boolean
  /** Where the DNS has to point. Empty: Norix does not know the public address of the node. */
  address: string
  dns: 'local' | 'missing' | 'other' | 'ok' | 'unknown'
  found: string[]
  /** The TXT record that is missing: the domain does not open until it is there (#829). */
  proof: { name: string; value: string; state: 'missing' | 'unknown' } | null
  certificate: 'internal' | 'ok' | 'waiting' | 'closed' | 'unknown'
}

export const listDomainPages = async () => (await opsFetch<{ domains: DomainPage[] }>('/domains')).domains
export const getDomainPage = (id: string) => opsFetch<DomainPage>(`/domains/${encodeURIComponent(id)}`)
