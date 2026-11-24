import { statusBadgeVariant } from '../../../shared/ui/status-badge'
import { relativeAge, shortId } from '../../../shared/lib/format'
import type { Node } from '../../../gen/v1/agent_pb'

export function nodeStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  return statusBadgeVariant(status === 'online' ? 'online' : 'offline')
}

export function scheduleBadge(node: Node): {
  label: string
  variant: 'default' | 'secondary' | 'destructive' | 'outline'
} {
  if (node.tokenRevoked) return { label: 'revoked', variant: 'destructive' }
  if (node.draining) return { label: 'draining', variant: 'secondary' }
  if (node.cordoned) return { label: 'cordoned', variant: 'destructive' }
  return { label: 'ok', variant: 'default' }
}

export function nodeFleetStatusLabel(node: Node): string {
  if (node.tokenRevoked) return 'revoked'
  return node.status || 'offline'
}

export function NodeDetailFields({
  selected,
  controlPlaneVersion,
}: {
  selected: Node
  controlPlaneVersion: string
}) {
  return (
    <>
      <div>
        <dt className="text-muted-foreground">ID</dt>
        <dd className="font-mono text-xs">{shortId(selected.id, 16)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Role / zone</dt>
        <dd>
          {selected.role || 'worker'} · {selected.zone || 'default'}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Schedule</dt>
        <dd>
          {selected.tokenRevoked
            ? 'revoked'
            : selected.cordoned
              ? 'cordoned'
              : 'schedulable'}
          {selected.draining && !selected.tokenRevoked ? ' · draining' : ''}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Seen</dt>
        <dd>{relativeAge(selected.lastSeenAt)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Agent version</dt>
        <dd className="font-mono text-xs">{selected.capabilities?.agentVersion || '—'}</dd>
      </div>
      {selected.desiredAgentVersion ? (
        <div>
          <dt className="text-muted-foreground">Desired agent</dt>
          <dd className="font-mono text-xs">{selected.desiredAgentVersion}</dd>
        </div>
      ) : null}
      {selected.isLocal && controlPlaneVersion ? (
        <div>
          <dt className="text-muted-foreground">Control plane</dt>
          <dd className="font-mono text-xs">{controlPlaneVersion}</dd>
        </div>
      ) : null}
      <div>
        <dt className="text-muted-foreground">Hostname</dt>
        <dd>{selected.capabilities?.hostname || '—'}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">CPU / RAM</dt>
        <dd>
          {selected.capabilities?.cpuCores ?? 0}c · {String(selected.capabilities?.memoryTotalMb ?? 0)} MB
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">CPU uso</dt>
        <dd>{Number(selected.cpuUsagePercent || 0).toFixed(1)}%</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">RAM libre</dt>
        <dd>{String(selected.memoryFreeMb || 0)} MB</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Docker</dt>
        <dd>{selected.capabilities?.dockerSocket ? 'yes' : 'no'}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">KVM</dt>
        <dd>{selected.capabilities?.kvmLevel ?? 0}</dd>
      </div>
      {!selected.isLocal ? (
        <>
          <div>
            <dt className="text-muted-foreground">Token rotate</dt>
            <dd>{selected.credentialRotatePending ? 'pending (next heartbeat)' : 'idle'}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">mTLS cert</dt>
            <dd>{selected.clientCertConfigured ? 'bound' : 'not set'}</dd>
          </div>
        </>
      ) : null}
    </>
  )
}