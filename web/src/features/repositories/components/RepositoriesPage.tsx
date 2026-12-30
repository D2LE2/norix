import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { ExternalLink, FolderGit2, Loader2Icon } from 'lucide-react'
import { useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { sessionStore } from '../../auth/services/session'
import { connectAccount, disconnectAccount, finishGitHub, goToGitHub, listConnections, listRepositories, PROVIDER_NAMES, siteOf, type Connection, type Provider } from '../services/git-api'

const PROVIDERS: Provider[] = ['github', 'gitlab', 'gitea']

/** Accounts of GitHub, GitLab and Gitea: connected once, and used to choose repositories from a list (#327). */
export function RepositoriesPage() {
  const { t, apiError } = useLocale()
  const [query, setQuery] = useSearchParams()
  const [list, setList] = useState<Connection[] | null>(null)
  const [error, setError] = useState('')
  const [problem, setProblem] = useState('')
  const [connecting, setConnecting] = useState<Provider | null>(null)
  const [leaving, setLeaving] = useState<Connection | null>(null)
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const load = useCallback(async () => {
    try {
      setList(await listConnections())
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  const [back] = useState(() => ({ code: query.get('code') ?? '', state: query.get('state') ?? '' }))
  const started = useRef(false)
  useEffect(() => {
    if (started.current) return
    started.current = true
    // GitHub comes back with a code that works once. It must not stay in the address.
    if ([...query.keys()].length) setQuery({}, { replace: true })
    if (!back.code) {
      void load()
      return
    }
    finishGitHub(back.state, back.code).then(
      (made) => window.location.assign(made.choose_url),
      (cause) => {
        setProblem(apiError(cause))
        void load()
      },
    )
  }, [back, query, setQuery, load, apiError])

  return (
    <section className="flex flex-col gap-6">
      <header>
        <h1 className="nx-title">{t('nav.repositories')}</h1>
        <p className="text-sm text-fg-dim">{t('repositories.subtitle')}</p>
      </header>
      {problem ? <p role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm [overflow-wrap:anywhere]">{problem}</p> : null}
      {error ? <ErrorState what={t('nav.repositories')} message={error} onRetry={() => void load()} /> : null}
      {!list ? (error ? null : <LoadingRows rows={3} />) : (
        <>
          {list.length ? (
            <LayerCard flush title={t('repositories.connected')}>
              <table className="nx-table nx-table--stack">
                <thead>
                  <tr>
                    <th scope="col">{t('repositories.account')}</th>
                    <th scope="col">{t('repositories.site')}</th>
                    <th scope="col">{t('repositories.canRead')}</th>
                    <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((item) => (
                    <tr key={item.id}>
                      <td className="nx-cell-primary [overflow-wrap:anywhere]">{item.account}</td>
                      <td data-label={t('repositories.site')} className="[overflow-wrap:anywhere]">{PROVIDER_NAMES[item.provider]}{item.provider === 'github' ? '' : `, ${siteOf(item)}`}</td>
                      <td data-label={t('repositories.canRead')}>{!item.ready ? t('repositories.notChosen') : canChange ? <RepositoryCount id={item.id} /> : '—'}</td>
                      <td className="nx-cell-actions">
                        {canChange ? (
                          <div className="flex justify-end gap-2">
                            {item.choose_url ? (
                              <Button asChild size="sm" variant={item.ready ? 'outline' : 'default'}>
                                <a href={item.choose_url}>{t('repositories.choose')}<ExternalLink data-icon="inline-end" aria-hidden /></a>
                              </Button>
                            ) : null}
                            <Button type="button" size="sm" variant="outline" onClick={() => setLeaving(item)}>{t('repositories.disconnect')}</Button>
                          </div>
                        ) : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </LayerCard>
          ) : null}
          {canChange ? (
            <LayerCard title={t('repositories.connectTitle')} description={t('repositories.connectHint')}>
              <div className="flex flex-wrap gap-2">
                {PROVIDERS.map((provider) => (
                  <Button key={provider} type="button" variant={provider === 'github' && !list.length ? 'default' : 'outline'} onClick={() => setConnecting(provider)}>
                    <FolderGit2 data-icon="inline-start" aria-hidden />{t('repositories.connect', { site: PROVIDER_NAMES[provider] })}
                  </Button>
                ))}
              </div>
            </LayerCard>
          ) : list.length ? null : <p className="text-sm text-fg-dim">{t('repositories.askAdmin')}</p>}
          <LayerCard title={t('repositories.can')}>
            <ul className="flex list-disc flex-col gap-2 pl-6 text-sm">
              <li>{t('repositories.can.read')}</li>
              <li>{t('repositories.can.changes')}</li>
              <li>{t('repositories.can.comment')}</li>
            </ul>
            <p className="mt-4 text-sm text-fg-dim">{t('repositories.can.github')}</p>
            <p className="mt-2 text-sm text-fg-dim">{t('repositories.can.others')}</p>
          </LayerCard>
        </>
      )}

      <Dialog open={!!connecting} onOpenChange={(open) => { if (!open) setConnecting(null) }}>
        <DialogContent>
          {connecting ? <ConnectForm key={connecting} provider={connecting} onClose={() => setConnecting(null)} onDone={() => { setConnecting(null); void load() }} /> : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!leaving}
        onOpenChange={(open) => { if (!open) setLeaving(null) }}
        title={t('repositories.disconnectTitle', { account: leaving?.account ?? '' })}
        description={t('repositories.disconnectBody')}
        consequences={[t('repositories.disconnectPrivate')]}
        actionLabel={t('repositories.disconnect')}
        onConfirm={async () => {
          const { clean } = await disconnectAccount(leaving!.id)
          if (!clean) toast.warning(t('repositories.notClean', { site: siteOf(leaving!) }), { duration: 15_000 })
        }}
        success={t('repositories.disconnected')}
        onDone={load}
      />
    </section>
  )
}

function RepositoryCount({ id }: { id: string }) {
  const { t, apiError } = useLocale()
  const [text, setText] = useState('…')
  const [wrong, setWrong] = useState(false)
  useEffect(() => {
    let cancelled = false
    listRepositories(id).then(
      ({ total }) => { if (!cancelled) setText(t(total === 1 ? 'repositories.countOne' : 'repositories.count', { count: total })) },
      (cause) => {
        if (cancelled) return
        setWrong(true)
        setText(apiError(cause))
      },
    )
    return () => { cancelled = true }
  }, [id, t, apiError])
  return <span className={wrong ? 'text-err [overflow-wrap:anywhere]' : undefined}>{text}</span>
}

const KEY_PAGES: Record<Exclude<Provider, 'github'>, string> = { gitlab: '/-/user_settings/personal_access_tokens', gitea: '/user/settings/applications' }

function ConnectForm({ provider, onClose, onDone }: { provider: Provider; onClose: () => void; onDone: () => void }) {
  const { t, apiError } = useLocale()
  const [address, setAddress] = useState(provider === 'gitlab' ? 'https://gitlab.com' : '')
  const [key, setKey] = useState('')
  const [organization, setOrganization] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const site = PROVIDER_NAMES[provider]
  const link = provider !== 'github' && /^https?:\/\/[^\s/]+/.test(address.trim()) ? address.trim().replace(/\/+$/, '') + KEY_PAGES[provider] : ''

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      if (provider === 'github') {
        await goToGitHub(organization)
        return // The browser leaves this page.
      }
      await connectAccount(provider, address, key)
      toast.success(t('repositories.connectedNow', { site }))
      onDone()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex min-w-0 flex-col gap-4" autoComplete="off" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('repositories.connect', { site })}</DialogTitle>
        <DialogDescription>{t(provider === 'github' ? 'repositories.githubSteps' : 'repositories.keySteps')}</DialogDescription>
      </DialogHeader>
      {provider === 'github' ? (
        <FormField label={t('repositories.organization')} help={t('repositories.organizationHelp')}>
          {(field) => <Input {...field} spellCheck={false} disabled={busy} value={organization} onChange={(event) => setOrganization(event.target.value)} />}
        </FormField>
      ) : (
        <>
          <FormField label={t('repositories.address')} help={t('repositories.addressHelp')}>
            {(field) => <Input {...field} required type="url" spellCheck={false} disabled={busy} placeholder={provider === 'gitea' ? 'https://gitea.example.com' : undefined} value={address} onChange={(event) => setAddress(event.target.value)} />}
          </FormField>
          <FormField label={t('repositories.key')} help={t(provider === 'gitlab' ? 'repositories.keyGitlab' : 'repositories.keyGitea')}>
            {(field) => <Input {...field} required type="password" autoComplete="new-password" disabled={busy} value={key} onChange={(event) => setKey(event.target.value)} />}
          </FormField>
          {link ? (
            <a href={link} target="_blank" rel="noreferrer" className="inline-flex items-center gap-2 self-start text-sm font-medium text-brand-text underline underline-offset-4">
              {t('repositories.makeKey', { site })}<ExternalLink className="size-3.5" aria-hidden />
            </a>
          ) : null}
          <p className="text-sm text-fg-dim">{t('repositories.keySaved')}</p>
        </>
      )}
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>
          {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" aria-hidden /> : null}
          {t(provider === 'github' ? 'repositories.goToGithub' : 'repositories.connectNow')}
        </Button>
      </DialogFooter>
    </form>
  )
}
