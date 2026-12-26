export function formatWhen(value: string | undefined) {
  if (!value) return 'never'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

export function shortId(id: string, size = 8) {
  if (!id) return '—'
  return id.length <= size ? id : `${id.slice(0, size)}…`
}

export function relativeAge(value: string | undefined) {
  if (!value) return 'never'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const delta = Date.now() - date.getTime()
  if (delta < 5_000) return 'just now'
  if (delta < 60_000) return `${Math.floor(delta / 1000)}s ago`
  if (delta < 3_600_000) return `${Math.floor(delta / 60_000)}m ago`
  if (delta < 86_400_000) return `${Math.floor(delta / 3_600_000)}h ago`
  return formatWhen(value)
}

export function nodeCanRunContainers(node: {
  status?: string
  capabilities?: { dockerSocket?: boolean; containerdSocket?: boolean }
}) {
  const caps = node.capabilities
  return node.status === 'online' && !!(caps?.dockerSocket || caps?.containerdSocket)
}

export function workloadHint(status: string, observed: bigint | number, desired: bigint | number, hasOnlineNode: boolean) {
  const obs = Number(observed)
  const des = Number(desired)
  if (!hasOnlineNode && (status === 'deploying' || des > obs)) {
    return 'Waiting for an agent with Docker. The control-plane inventory node does not run containers.'
  }
  if (status === 'deploying' && des > obs) {
    return 'Deploying. It takes a few seconds.'
  }
  if (status === 'running' && des === obs) {
    return 'The app is running.'
  }
  if (status === 'failed') {
    return 'Runtime reported the container is down. Check last error and logs, then click Start.'
  }
  if (status === 'pending') {
    return 'Created only. Click Start to push desired state to a node.'
  }
  if (status === 'stopped') {
    return 'The app is stopped. Choose Start to run it again.'
  }
  return 'Status updates when the agent reports observed state.'
}
