import type { Node } from '../../../gen/v1/agent_pb'

const canRun = (node: Node) => !!(node.capabilities?.dockerSocket || node.capabilities?.containerdSocket)

/** The control plane is a node too, but it can only run apps with a container engine. */
export const ownNodes = (nodes: Node[]) => nodes.filter((node) => canRun(node) || !node.isLocal)

/** One word for the state, the most important first. */
export function nodeState(node: Node) {
  if (node.tokenRevoked) return 'failed'
  if (node.status !== 'online') return 'offline'
  if (node.draining) return 'draining'
  return node.cordoned ? 'cordoned' : 'online'
}

/** The version of the panel when the agent has another one. A panel built by hand has no version to compare. */
export function agentUpdate(node: Node, panelVersion: string): string {
  const plain = (version: string) => version.trim().replace(/^v/, '')
  const panel = plain(panelVersion), agent = plain(node.capabilities?.agentVersion ?? '')
  return !node.isLocal && /^\d+\.\d+\.\d+/.test(panel) && agent && agent !== panel ? panel : ''
}
