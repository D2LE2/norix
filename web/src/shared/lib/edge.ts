/** Public HTTPS URL of a domain. The control plane knows its port; the fallback is for old ones. */
export function domainPublicUrl(hostname: string, httpsUrl?: string): string {
  const host = (hostname || '').trim()
  if (!host) return ''
  if (httpsUrl && /^https:\/\//i.test(httpsUrl)) {
    return httpsUrl
  }
  const port = import.meta.env.VITE_EDGE_HTTPS_PORT || '443'
  if (port === '443') return `https://${host}`
  return `https://${host}:${port}`
}

export function domainHttpUrl(hostname: string): string {
  const host = (hostname || '').trim()
  if (!host) return ''
  const port = import.meta.env.VITE_EDGE_HTTP_PORT || '80'
  if (port === '80') return `http://${host}`
  return `http://${host}:${port}`
}
