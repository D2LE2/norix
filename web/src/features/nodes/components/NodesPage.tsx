import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Copy, Loader2Icon, Plus, Server, TriangleAlert } from 'lucide-react'
import { toast } from 'sonner'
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
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { formatWhen } from '../../../shared/lib/format'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import type { Node } from '../../../gen/v1/agent_pb'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { cordonNode, createJoinToken, drainNode, listNodes } from '../services/nodes-api'
import { useLocale } from '../../../shared/i18n'
import { NodeResourceCard } from './NodeResourceCard'

export function NodesPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [nodes, setNodes] = useState<Node[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [creating, setCreating] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [joinToken, setJoinToken] = useState<{ token: string; expiresAt: string } | null>(null)
  const [controlPlaneUrl, setControlPlaneUrl] = useState(() => window.location.origin)
  const [controlPlaneVersion, setControlPlaneVersion] = useState('')
  const [actionBusyId, setActionBusyId] = useState('')
  const [drainTarget, setDrainTarget] = useState<Node | null>(null)
  const agentRelease = controlPlaneVersion
    ? controlPlaneVersion.startsWith('v') ? controlPlaneVersion : `v${controlPlaneVersion}`
    : 'v1.0.0-rc.1'

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const [items, statusRes] = await Promise.all([listNodes(), fetchControlPlaneStatus()])
        if (!cancelled) {
          setNodes(items)
          const pub = typeof statusRes?.public_url === 'string' ? statusRes.public_url.trim() : ''
          if (pub) setControlPlaneUrl(pub.replace(/\/$/, ''))
          const ver = typeof statusRes?.version === 'string' ? statusRes.version.trim() : ''
          if (ver) setControlPlaneVersion(ver)
        }
      } catch (cause) {
        if (!cancelled) setError(cause instanceof Error ? apiError(cause.message) : t('nodes.loadFailed'))
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void listNodes()
        .then((items) => {
          if (cancelled) return
          setNodes(items)
        })
        .catch(() => { /* keep */ })
    }, 3000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- poll interval must not reset on locale change
  }, [])

  async function onCreateToken(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setCreating(true)
    setError('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await createJoinToken({
        nodeName: String(form.get('name') ?? ''),
      })
      setJoinToken(created)
      setModalOpen(false)
      const items = await listNodes()
      setNodes(items)
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('nodes.joinFailed'))
    } finally {
      setCreating(false)
    }
  }

  async function copyText(_kind: 'token' | 'cmd', value: string) {
    await navigator.clipboard.writeText(value)
    toast.success(t('common.copied'))
  }

  async function onCordon(node: Node, cordoned: boolean) {
    setActionBusyId(node.id)
    setError('')
    try {
      await cordonNode(node.id, cordoned)
      setNodes(await listNodes())
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('nodes.card.actionFailed'))
    } finally {
      setActionBusyId('')
    }
  }

  async function onConfirmDrain() {
    if (!drainTarget) return
    const node = drainTarget
    const draining = !node.draining
    setActionBusyId(node.id)
    setError('')
    setDrainTarget(null)
    try {
      const result = await drainNode(node.id, draining)
      if (result.warnings.length > 0) {
        setError(result.warnings.join(' · '))
      }
      setNodes(await listNodes())
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('nodes.card.actionFailed'))
    } finally {
      setActionBusyId('')
    }
  }

  const online = nodes.filter((node) => node.status === 'online').length
  const installCommand = joinToken
    ? `curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/${agentRelease}/scripts/install-agent.sh \\\n  | bash -s -- --version ${agentRelease} \\\n      --control-plane '${controlPlaneUrl.trim().replace(/['\s]/g, '')}' \\\n      --token '${joinToken.token}'`
    : ''

  // A tunnel or a panel opened on its own server gives an address that only that server can use.
  const loopbackUrl = /^https?:\/\/(localhost|127\.|\[::1\])/i.test(controlPlaneUrl.trim())

  const cardNodes = useMemo(() => nodes, [nodes])

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">{t('nodes.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('nodes.subtitle')}</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          {t('nodes.createJoin')}
        </Button>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {online === 0 ? (
        <Alert variant="destructive">
          <TriangleAlert />
          <AlertTitle>{t('nodes.fleetOffline')}</AlertTitle>
          <AlertDescription>
            {nodes.length === 0 ? t('nodes.emptyHint') : t('nodes.agentsOffline')}
          </AlertDescription>
        </Alert>
      ) : null}

      {joinToken ? (
        <Card>
          <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
            <div className="flex flex-col gap-1">
              <CardTitle className="text-base">{t('nodes.joinToken')}</CardTitle>
              <CardDescription>
                {t('nodes.expires', { when: formatWhen(joinToken.expiresAt) })}
              </CardDescription>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button type="button" size="sm" variant="outline" onClick={() => void copyText('token', joinToken.token)}>
                <Copy data-icon="inline-start" />
                {t('nodes.copyToken')}
              </Button>
              <Button type="button" size="sm" variant="outline" onClick={() => void copyText('cmd', installCommand)}>
                <Copy data-icon="inline-start" />
                {t('nodes.copyInstall')}
              </Button>
            </div>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <p className="text-sm text-muted-foreground">{t('nodes.installHelp')}</p>
            <Field>
              <FieldLabel htmlFor="join-control-plane-url">{t('nodes.panelAddress')}</FieldLabel>
              <Input
                id="join-control-plane-url"
                type="url"
                value={controlPlaneUrl}
                onChange={(event) => setControlPlaneUrl(event.target.value)}
                aria-describedby="join-control-plane-url-help"
              />
              <p
                id="join-control-plane-url-help"
                className={loopbackUrl ? 'text-sm text-destructive' : 'text-sm text-muted-foreground'}
              >
                {t(loopbackUrl ? 'nodes.panelAddressLoopback' : 'nodes.panelAddressHelp')}
              </p>
            </Field>
            <code className="block break-all rounded-lg border bg-muted/40 p-3 font-mono text-xs">{joinToken.token}</code>
            <pre className="max-h-48 overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs whitespace-pre-wrap">
              {installCommand}
            </pre>
          </CardContent>
        </Card>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { label: t('nodes.metric.enrolled'), value: loading ? null : String(nodes.length) },
          { label: t('nodes.metric.online'), value: loading ? null : String(online) },
          { label: t('nodes.metric.offline'), value: loading ? null : String(nodes.length - online) },
          { label: t('nodes.metric.runtime'), value: 'docker' },
        ].map((item) => (
          <Card key={item.label} size="sm">
            <CardHeader className="pb-2">
              <CardDescription>{item.label}</CardDescription>
              <CardTitle className="text-2xl tabular-nums">
                {item.value === null ? <Skeleton className="h-7 w-10" /> : item.value}
              </CardTitle>
            </CardHeader>
          </Card>
        ))}
      </div>

      <div className="flex flex-col gap-3">
        <div className="flex flex-col gap-1 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <h2 className="text-base font-medium">{t('nodes.card.fleetTitle')}</h2>
            <p className="text-sm text-muted-foreground">
              {loading
                ? t('common.ellipsis')
                : nodes.length === 1
                  ? t('common.oneResult', { count: nodes.length })
                  : t('common.manyResults', { count: nodes.length })}
              {' · '}
              {t('nodes.pollEvery')}
            </p>
          </div>
        </div>

        {loading ? (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            <Skeleton className="h-48 w-full rounded-xl" />
            <Skeleton className="h-48 w-full rounded-xl" />
            <Skeleton className="h-48 w-full rounded-xl" />
          </div>
        ) : nodes.length === 0 ? (
          <ResourceEmpty
            icon={<Server />}
            title={t('nodes.empty')}
            description={t('nodes.emptyHint')}
            actionLabel={t('nodes.emptyCta')}
            onAction={() => setModalOpen(true)}
          />
        ) : (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {cardNodes.map((node) => (
              <NodeResourceCard
                key={node.id}
                node={node}
                busy={actionBusyId === node.id}
                onOpen={() => navigate(`/nodes/${node.id}`)}
                onCordon={(cordoned) => void onCordon(node, cordoned)}
                onDrainRequest={() => setDrainTarget(node)}
              />
            ))}
          </div>
        )}
      </div>

      <AlertDialog open={!!drainTarget} onOpenChange={(open) => { if (!open) setDrainTarget(null) }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {drainTarget?.draining ? t('nodes.card.stopDrainTitle') : t('nodes.card.drainTitle')}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {drainTarget?.draining
                ? t('nodes.card.stopDrainDesc', { name: drainTarget.name })
                : t('nodes.card.drainDesc', { name: drainTarget?.name ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={!!actionBusyId}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant={drainTarget?.draining ? 'default' : 'destructive'}
              disabled={!!actionBusyId}
              onClick={() => void onConfirmDrain()}
            >
              {drainTarget?.draining ? t('nodes.card.stopDrain') : t('nodes.card.drain')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateToken(event)}>
            <DialogHeader>
              <DialogTitle>{t('nodes.createJoin')}</DialogTitle>
              <DialogDescription>{t('nodes.joinHelp')}</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="node-name">Suggested name</FieldLabel>
                <Input id="node-name" name="name" placeholder="edge-1" disabled={creating} autoFocus />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={creating}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating}>
                {creating ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {t('nodes.createToken')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}
