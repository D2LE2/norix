import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { LayoutDashboard, Loader2Icon, Terminal, TriangleAlert } from 'lucide-react'
import { useNavigate, useParams } from 'react-router-dom'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { Node } from '../../../gen/v1/agent_pb'
import { Role } from '../../../gen/v1/auth_pb'
import { sessionStore } from '../../auth/services/session'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import {
  cordonNode,
  deleteNode,
  drainNode,
  listNodes,
  revokeNodeToken,
  rotateNodeToken,
  setNodeClientCert,
  updateNodeAgent,
  updateNodeSchedule,
} from '../services/nodes-api'
import { useLocale } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { NodeDetailFields, nodeFleetStatusLabel, scheduleBadge } from '../lib/node-display'
import { NodeShellPanel } from './NodeShellPanel'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import type { ResourceChrome } from '../../dashboard/resource-chrome'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function canManageFleet(): boolean {
  const role = sessionStore.getUser()?.role
  return role === Role.OWNER || role === Role.ADMIN
}

const NODE_SECTIONS = ['overview', 'shell'] as const

export function NodeDetailPage() {
  const { t, apiError } = useLocale()
  const { nodeId = '', section } = useParams()
  const navigate = useNavigate()
  const activeSection =
    section && NODE_SECTIONS.includes(section as (typeof NODE_SECTIONS)[number]) ? section : 'overview'
  useEffect(() => {
    if (!section || NODE_SECTIONS.includes(section as (typeof NODE_SECTIONS)[number])) return
    navigate(`/nodes/${nodeId}`, { replace: true })
  }, [section, nodeId, navigate])
  const [node, setNode] = useState<Node | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [actionBusy, setActionBusy] = useState('')
  const [scheduleRole, setScheduleRole] = useState('worker')
  const [scheduleZone, setScheduleZone] = useState('default')
  const [controlPlaneVersion, setControlPlaneVersion] = useState('')
  const [clientCertSha, setClientCertSha] = useState('')
  const [notice, setNotice] = useState('')
  const [drainWarnings, setDrainWarnings] = useState<string[]>([])
  const [drainConfirmOpen, setDrainConfirmOpen] = useState(false)
  const [rotateConfirmOpen, setRotateConfirmOpen] = useState(false)
  const [revokeConfirmOpen, setRevokeConfirmOpen] = useState(false)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const mutator = canManageFleet()

  async function refreshNode() {
    if (!nodeId) return
    const items = await listNodes()
    const found = items.find((item) => item.id === nodeId) ?? null
    setNode(found)
    if (found) {
      setScheduleRole(found.role || 'worker')
      setScheduleZone(found.zone || 'default')
    }
    return found
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const [, statusRes] = await Promise.all([refreshNode(), fetchControlPlaneStatus()])
        if (!cancelled) {
          const ver = typeof statusRes?.version === 'string' ? statusRes.version.trim() : ''
          if (ver) setControlPlaneVersion(ver)
        }
      } catch (cause) {
        if (!cancelled) {
          setError(cause instanceof Error ? cause.message : t('nodes.loadFailed'))
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void refreshNode().catch(() => { /* keep */ })
    }, 3000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- poll interval must not reset on locale change
  }, [nodeId])

  async function onCordon(cordoned: boolean) {
    if (!node) return
    setActionBusy(cordoned ? 'cordon' : 'uncordon')
    setError('')
    try {
      await cordonNode(node.id, cordoned)
      await refreshNode()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : 'Could not update cordon')
    } finally {
      setActionBusy('')
    }
  }

  async function onDrain(draining: boolean) {
    if (!node) return
    setActionBusy(draining ? 'drain' : 'undrain')
    setError('')
    setDrainWarnings([])
    setNotice('')
    try {
      const result = await drainNode(node.id, draining)
      if (result.warnings.length > 0) {
        setDrainWarnings(result.warnings)
      } else {
        setNotice(t('nodes.drainNotice'))
      }
      await refreshNode()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : 'Could not update drain')
    } finally {
      setActionBusy('')
    }
  }

  async function onSaveSchedule(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!node) return
    setActionBusy('schedule')
    setError('')
    try {
      await updateNodeSchedule({
        nodeId: node.id,
        role: scheduleRole,
        zone: scheduleZone,
        labels: node.labels ?? {},
      })
      await refreshNode()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : 'Could not save schedule')
    } finally {
      setActionBusy('')
    }
  }

  async function onUpdateAgent() {
    if (!node || node.isLocal) return
    setActionBusy('update-agent')
    setError('')
    try {
      await updateNodeAgent({
        nodeId: node.id,
        version: controlPlaneVersion || undefined,
      })
      await refreshNode()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : 'Could not request agent update')
    } finally {
      setActionBusy('')
    }
  }

  async function onRotateToken() {
    if (!node || node.isLocal) return
    setActionBusy('rotate')
    setError('')
    setNotice('')
    try {
      const result = await rotateNodeToken(node.id)
      setNotice(result.message)
      await refreshNode()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : 'Could not rotate token')
    } finally {
      setActionBusy('')
    }
  }

  async function onRevokeToken() {
    if (!node || node.isLocal) return
    setActionBusy('revoke')
    setError('')
    setNotice('')
    try {
      await revokeNodeToken(node.id)
      setNotice(t('nodes.revokeNotice'))
      await refreshNode()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : 'Could not revoke token')
    } finally {
      setActionBusy('')
    }
  }

  async function onDeleteNode() {
    if (!node || node.isLocal) return
    setActionBusy('delete')
    setError('')
    setNotice('')
    try {
      await deleteNode(node.id)
      navigate('/nodes', { replace: true })
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('nodes.removeFailed'))
    } finally {
      setActionBusy('')
    }
  }

  async function onSaveClientCert(event: FormEvent) {
    event.preventDefault()
    if (!node || node.isLocal) return
    setActionBusy('client-cert')
    setError('')
    setNotice('')
    try {
      await setNodeClientCert(node.id, clientCertSha.trim())
      setNotice(clientCertSha.trim() ? 'Client cert fingerprint saved.' : 'Client cert binding cleared.')
      await refreshNode()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : 'Could not save client cert')
    } finally {
      setActionBusy('')
    }
  }

  const chrome = useMemo((): ResourceChrome | null => {
    if (!node) return null
    const base = `/nodes/${node.id}`
    return {
      id: node.id,
      name: node.name,
      kind: t('infra.node.kind'),
      status: node.status || 'offline',
      statusLabel: nodeFleetStatusLabel(node),
      crumbs: [
        { label: t('infra.nodes.back'), to: '/nodes' },
        { label: node.name },
      ],
      menu: {
        backLabel: t('infra.nodes.back'),
        groups: [
          {
            items: [
              { to: base, label: t('infra.node.menu.overview'), icon: LayoutDashboard, end: true },
              { to: `${base}/shell`, label: t('infra.node.menu.shell'), icon: Terminal },
            ],
          },
        ],
      },
    }
  }, [node, t])

  if (loading && !node) {
    return (
      <ResourceWorkspace chrome={null}>
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </ResourceWorkspace>
    )
  }

  if (!node) {
    return (
      <ResourceWorkspace chrome={null}>
        <div className="flex flex-col gap-4">
          <p className="text-sm text-muted-foreground">{error || t('nodes.notFound')}</p>
          <Button type="button" variant="outline" onClick={() => navigate('/nodes')}>
            {t('common.back')}
          </Button>
        </div>
      </ResourceWorkspace>
    )
  }

  const sched = scheduleBadge(node)

  return (
    <ResourceWorkspace
      chrome={chrome}
      summary={
        <span>
          {node.isLocal ? t('nodes.localHost') : t('nodes.remoteAgent')}
          {' · '}
          {t('nodes.pollEvery')}
          {sched.label !== 'ok' ? (
            <>
              {' · '}
              <Badge variant={sched.variant}>{sched.label}</Badge>
            </>
          ) : null}
        </span>
      }
    >

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {drainWarnings.length > 0 ? (
        <Alert>
          <TriangleAlert />
          <AlertTitle>{t('nodes.drainNotice')}</AlertTitle>
          <AlertDescription>
            <ul className="mt-1 list-disc space-y-1 pl-4">
              {drainWarnings.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      ) : null}

      {node.tokenRevoked ? (
        <Alert variant="destructive">
          <AlertTitle>{t('nodes.revokedHintTitle')}</AlertTitle>
          <AlertDescription>{t('nodes.revokedHintDesc')}</AlertDescription>
        </Alert>
      ) : node.draining ? (
        <Alert>
          <AlertTitle>{t('nodes.drainingHintTitle')}</AlertTitle>
          <AlertDescription>{t('nodes.drainingHintDesc')}</AlertDescription>
        </Alert>
      ) : (node.status || '').toLowerCase() !== 'online' ? (
        <Alert>
          <AlertTitle>{t('nodes.offlineHintTitle')}</AlertTitle>
          <AlertDescription>
            {t('nodes.offlineHintDesc', {
              seen: node.lastSeenAt ? relativeAge(node.lastSeenAt) : '—',
            })}
          </AlertDescription>
        </Alert>
      ) : null}

      {activeSection === 'overview' ? (
      <Card>
        <CardContent className="flex flex-col gap-4 pt-6">
          {node.capabilities && !node.capabilities.dockerSocket ? (
            <Alert>
              <TriangleAlert />
              <AlertTitle>Docker socket</AlertTitle>
              <AlertDescription>
                This node has no Docker socket. Container workloads cannot run here until the agent can reach the
                Docker API.
              </AlertDescription>
            </Alert>
          ) : null}

          <dl className="grid grid-cols-1 gap-2 text-sm sm:grid-cols-2">
            <NodeDetailFields selected={node} controlPlaneVersion={controlPlaneVersion} />
          </dl>

          {notice ? (
            <Alert>
              <AlertDescription>{notice}</AlertDescription>
            </Alert>
          ) : null}

          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!mutator || !!actionBusy || node.cordoned}
              onClick={() => void onCordon(true)}
            >
              {actionBusy === 'cordon' ? <Loader2Icon className="size-4 animate-spin" /> : null}
              {t('nodes.card.cordon')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!mutator || !!actionBusy || !node.cordoned}
              onClick={() => void onCordon(false)}
            >
              {t('nodes.card.uncordon')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!mutator || !!actionBusy || node.draining}
              onClick={() => setDrainConfirmOpen(true)}
            >
              {t('nodes.card.drain')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!mutator || !!actionBusy || !node.draining}
              onClick={() => void onDrain(false)}
            >
              {t('nodes.card.stopDrain')}
            </Button>
            {!node.isLocal ? (
              <>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!mutator || !!actionBusy || node.status !== 'online'}
                  onClick={() => void onUpdateAgent()}
                  title={controlPlaneVersion ? `Pin agent to ${controlPlaneVersion}` : 'Pin agent to control-plane version'}
                >
                  {actionBusy === 'update-agent' ? <Loader2Icon className="size-4 animate-spin" /> : null}
                  Update agent
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!mutator || !!actionBusy}
                  onClick={() => setRotateConfirmOpen(true)}
                >
                  Rotate token
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="destructive"
                  disabled={!mutator || !!actionBusy || node.tokenRevoked}
                  onClick={() => setRevokeConfirmOpen(true)}
                >
                  Revoke token
                </Button>
                {mutator ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    disabled={!!actionBusy}
                    onClick={() => setDeleteConfirmOpen(true)}
                  >
                    {actionBusy === 'delete' ? <Loader2Icon className="size-4 animate-spin" /> : null}
                    {t('nodes.remove')}
                  </Button>
                ) : null}
              </>
            ) : null}
          </div>

          {!node.isLocal ? (
            <form className="flex flex-col gap-3 border-t pt-4" onSubmit={(event) => void onSaveClientCert(event)}>
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor="node-client-cert">Client cert SHA-256 (optional mTLS)</FieldLabel>
                  <Input
                    id="node-client-cert"
                    value={clientCertSha}
                    onChange={(event) => setClientCertSha(event.target.value)}
                    placeholder="64 hex chars — empty clears"
                    disabled={!mutator || !!actionBusy}
                  />
                </Field>
              </FieldGroup>
              <Button type="submit" size="sm" variant="outline" disabled={!mutator || !!actionBusy}>
                {actionBusy === 'client-cert' ? 'Saving…' : 'Save client cert'}
              </Button>
            </form>
          ) : null}

          <form className="flex flex-col gap-3 border-t pt-4" onSubmit={(event) => void onSaveSchedule(event)}>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="node-schedule-role">Role</FieldLabel>
                <select
                  id="node-schedule-role"
                  className={selectClass}
                  value={scheduleRole}
                  onChange={(event) => setScheduleRole(event.target.value)}
                  disabled={!mutator || !!actionBusy}
                >
                  <option value="worker">worker</option>
                  <option value="edge">edge</option>
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="node-zone">Zone</FieldLabel>
                <Input
                  id="node-zone"
                  value={scheduleZone}
                  onChange={(event) => setScheduleZone(event.target.value)}
                  disabled={!mutator || !!actionBusy}
                />
              </Field>
            </FieldGroup>
            <Button type="submit" size="sm" disabled={!mutator || !!actionBusy}>
              {actionBusy === 'schedule' ? 'Saving…' : 'Save schedule'}
            </Button>
          </form>
        </CardContent>
      </Card>
      ) : (
        <Card>
          <CardContent className="pt-6">
            <NodeShellPanel nodeId={node.id} mode="host" />
          </CardContent>
        </Card>
      )}

      <AlertDialog open={drainConfirmOpen} onOpenChange={setDrainConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('nodes.card.drainTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('nodes.card.drainDesc', { name: node.name })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setDrainConfirmOpen(false)
                void onDrain(true)
              }}
            >
              {t('nodes.card.drain')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={rotateConfirmOpen} onOpenChange={setRotateConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Rotate token</AlertDialogTitle>
            <AlertDialogDescription>
              Rotate credentials for “{node.name}”? Next heartbeat delivers a new token to the agent.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setRotateConfirmOpen(false)
                void onRotateToken()
              }}
            >
              Rotate token
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={revokeConfirmOpen} onOpenChange={setRevokeConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke token</AlertDialogTitle>
            <AlertDialogDescription>
              Revoke credentials for “{node.name}”? Agent stops until you re-enroll with a new join token.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => {
                setRevokeConfirmOpen(false)
                void onRevokeToken()
              }}
            >
              Revoke token
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={deleteConfirmOpen} onOpenChange={setDeleteConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('nodes.removeTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('nodes.removeDesc', { name: node.name })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => {
                setDeleteConfirmOpen(false)
                void onDeleteNode()
              }}
            >
              {t('nodes.remove')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </ResourceWorkspace>
  )
}
