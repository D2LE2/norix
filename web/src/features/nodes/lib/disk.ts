import type { Node } from '../../../gen/v1/agent_pb'
import type { LightLevel } from '../../../shared/ui/Light'

/** 0: its agent is old and does not say it. */
export const diskTotal = (node: Node) => Number(node.diskTotalMb)
export const diskFree = (node: Node) => Number(node.diskFreeMb)

/** The last value of a node that does not answer is old. */
export function diskLevel(node: Node): LightLevel {
  if (node.status !== 'online' || diskTotal(node) <= 0) return 'ok'
  return node.diskAlert === 'critical' ? 'urgent' : node.diskAlert === 'low' ? 'warn' : 'ok'
}

/** Norix only knows what each image is for with Docker, and through the agent. */
export const canClean = (node: Node) => !node.isLocal && !!node.capabilities?.dockerSocket && diskTotal(node) > 0

/** Nodes with a full disk, the worst one first. */
export const lowDisks = (nodes: Node[]) =>
  nodes.filter((node) => diskLevel(node) !== 'ok').sort((a, b) => diskFree(a) / diskTotal(a) - diskFree(b) / diskTotal(b))
