import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { CheckCircle2, Copy, Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { Node } from '../../../gen/v1/agent_pb'
import { useLocale } from '../../../shared/i18n'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { MoreOptions } from '../../resources/ConfigureResourcePage'
import { createJoinToken, listNodes } from '../services/nodes-api'

const LOOK_MS = 3000

/** Paste one command in a server, and wait here until it answers (#301). */
export function ConnectNodePage() {
  const { t, apiError } = useLocale()
  const [address, setAddress] = useState(() => window.location.origin)
  const [version, setVersion] = useState('')
  const [key, setKey] = useState<{ token: string } | null>(null)
  const [error, setError] = useState('')
  const [joined, setJoined] = useState<Node | null>(null)
  // The nodes that were there before the command.
  const before = useRef<Set<string> | null>(null)
  const started = useRef(false)

  const prepare = useCallback(async (name = '') => {
    setError('')
    setKey(null)
    try {
      const [nodes, status] = await Promise.all([listNodes(), fetchControlPlaneStatus()])
      before.current = new Set(nodes.map((node) => node.id))
      const url = typeof status?.public_url === 'string' ? status.public_url.trim().replace(/\/$/, '') : ''
      // What the person wrote stays.
      if (url) setAddress((current) => (current === window.location.origin ? url : current))
      if (typeof status?.version === 'string') setVersion(status.version.trim())
      setKey(await createJoinToken({ nodeName: name }))
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    // Once for each visit: each call makes a key.
    if (started.current) return
    started.current = true
    void prepare()
  }, [prepare])

  useEffect(() => {
    if (!key || joined) return
    const timer = window.setInterval(() => {
      if (document.hidden) return
      listNodes().then(
        (nodes) => setJoined(nodes.find((node) => node.status === 'online' && !before.current?.has(node.id)) ?? null),
        () => undefined, // it tries again
      )
    }, LOOK_MS)
    return () => window.clearInterval(timer)
  }, [key, joined])

  if (joined) {
    const works = joined.capabilities?.dockerSocket || joined.capabilities?.containerdSocket
    return (
      <section className="flex max-w-3xl flex-col gap-8">
        <h1 className="nx-title flex items-center gap-3">
          <CheckCircle2 className="size-6 shrink-0 text-brand-text" aria-hidden />
          {t('nodes.new.joined', { name: joined.name })}
        </h1>
        <p role="status" className={works ? 'text-fg-dim' : 'text-err'}>{t(works ? 'nodes.new.ready' : 'nodes.noDockerDesc')}</p>
        <div className="flex flex-wrap gap-2">
          {works ? <Button asChild><Link to="/projects">{t('nodes.new.publish')}</Link></Button> : null}
          <Button asChild variant="outline"><Link to={`/nodes/${joined.id}`}>{t('nodes.new.open')}</Link></Button>
        </div>
      </section>
    )
  }

  const release = /^v?\d/.test(version) ? `v${version.replace(/^v/, '')}` : 'v1.0.0-rc.1'
  const command = key
    ? `curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/${release}/scripts/install-agent.sh \\\n  | bash -s -- --version ${release} \\\n      --control-plane '${address.trim().replace(/['\s]/g, '')}' \\\n      --token '${key.token}'`
    : ''
  // A tunnel or a panel opened on its own server gives an address that only that server can use.
  const loopback = /^https?:\/\/(localhost|127\.|\[::1\])/i.test(address.trim())

  async function copy() {
    try {
      await navigator.clipboard.writeText(command)
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('nodes.new.copyFailed'))
    }
  }
  function onAnother(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    void prepare(String(new FormData(event.currentTarget).get('name') ?? '').trim())
  }

  return (
    <section className="flex max-w-3xl flex-col gap-8">
      <header>
        <h1 className="nx-title">{t('home.connectNode')}</h1>
        <p className="text-sm text-fg-dim">{t('nodes.new.intro')}</p>
      </header>
      {error ? <ErrorState what={t('nodes.new.command')} message={error} onRetry={() => void prepare()} /> : null}
      {!key && !error ? <LoadingRows rows={3} columns={1} /> : null}
      {key ? (
        <LayerCard title={t('nodes.new.paste')} description={t('nodes.joinHelp')}>
          {loopback ? (
            <Field className="mb-6">
              <FieldLabel htmlFor="node-panel-address">{t('nodes.panelAddress')}</FieldLabel>
              <Input id="node-panel-address" type="url" value={address} onChange={(event) => setAddress(event.target.value)} aria-describedby="node-panel-address-help" />
              <p id="node-panel-address-help" className="text-sm text-err">{t('nodes.panelAddressLoopback')}</p>
            </Field>
          ) : null}
          <pre className="nx-mono overflow-x-auto rounded-lg bg-hover p-4 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]" data-testid="join-command">{command}</pre>
          <div className="mt-4 flex flex-wrap items-center gap-4">
            <Button type="button" onClick={() => void copy()}><Copy data-icon="inline-start" aria-hidden />{t('nodes.new.copy')}</Button>
            <span role="status" className="flex items-center gap-2 text-sm text-fg-dim">
              <Loader2Icon className="size-4 animate-spin" aria-hidden />
              {t('nodes.new.waiting')}
            </span>
          </div>
          <MoreOptions>
            <form className="flex max-w-xl flex-col gap-6" onSubmit={onAnother}>
              {loopback ? null : (
                <Field>
                  <FieldLabel htmlFor="node-panel-address">{t('nodes.panelAddress')}</FieldLabel>
                  <Input id="node-panel-address" type="url" value={address} onChange={(event) => setAddress(event.target.value)} />
                  <p className="text-sm text-fg-faint">{t('nodes.panelAddressHelp')}</p>
                </Field>
              )}
              <Field>
                <FieldLabel htmlFor="node-name">{t('nodes.suggestedName')}</FieldLabel>
                <Input id="node-name" name="name" autoComplete="off" spellCheck={false} placeholder="edge-1" />
              </Field>
              <Button type="submit" variant="outline" className="self-start">{t('nodes.new.another')}</Button>
            </form>
          </MoreOptions>
        </LayerCard>
      ) : null}
    </section>
  )
}
