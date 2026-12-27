import type { TFn } from '../i18n'

export function formatWhen(t: TFn, value: string | undefined) {
  if (!value) return t('time.never')
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

export function shortId(id: string, size = 8) {
  if (!id) return '—'
  return id.length <= size ? id : `${id.slice(0, size)}…`
}

export function relativeAge(t: TFn, value: string | undefined) {
  if (!value) return t('time.never')
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const delta = Date.now() - date.getTime()
  if (delta < 5_000) return t('time.now')
  if (delta < 60_000) return t('time.seconds', { n: Math.floor(delta / 1000) })
  if (delta < 3_600_000) return t('time.minutes', { n: Math.floor(delta / 60_000) })
  if (delta < 86_400_000) return t('time.hours', { n: Math.floor(delta / 3_600_000) })
  return formatWhen(t, value)
}

export function nodeCanRunContainers(node: {
  status?: string
  capabilities?: { dockerSocket?: boolean; containerdSocket?: boolean }
}) {
  const caps = node.capabilities
  return node.status === 'online' && !!(caps?.dockerSocket || caps?.containerdSocket)
}

export function workloadHint(t: TFn, status: string, observed: bigint | number, desired: bigint | number, hasOnlineNode: boolean) {
  const obs = Number(observed)
  const des = Number(desired)
  if (!hasOnlineNode && (status === 'deploying' || des > obs)) {
    return t('appDetail.hint.waiting')
  }
  if (status === 'deploying' && des > obs) {
    return t('compose.hint.deploying')
  }
  if (status === 'running' && des === obs) {
    return t('appDetail.hint.running')
  }
  if (status === 'failed') {
    return t('appDetail.hint.failed')
  }
  if (status === 'pending') {
    return t('appDetail.hint.pending')
  }
  if (status === 'stopped') {
    return t('appDetail.hint.stopped')
  }
  return t('appDetail.hint.other')
}

/** Without accents and in lower case, so "metricas" finds "Métricas". */
export function plain(text: string) {
  return text.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
}
