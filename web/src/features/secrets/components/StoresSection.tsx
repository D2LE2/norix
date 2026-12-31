import '../../../shared/i18n/outside'
import { useCallback, useEffect, useState } from 'react'
import { KeyRound, Plus } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { SecretStore } from '../../../gen/v1/team_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { Back } from '../../outside/components/parts'
import { listProjects } from '../../projects/services/projects-api'
import { showReference } from '../lib/reference'
import { checkStore, disconnectStore, listStores, redeployApps } from '../services/secrets-api'
import { StoreForm } from './StoreForm'

const LIST = '/access/secrets'

/** Why each store does not answer. An empty text: it does. Without one: nobody knows yet. */
type Answers = Record<string, string | undefined>

/** The managers of secrets outside of Norix (#483). */
export function StoresSection({ canChange }: { canChange: boolean }) {
  const { t } = useLocale()
  const { item } = useParams()
  if (!canChange) return <ResourceEmpty framed icon={<KeyRound />} title={t('secrets.onlyAdmins')} description={t('secrets.onlyAdminsHint')} />
  return <Stores name={item} />
}

function Stores({ name }: { name?: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [stores, setStores] = useState<SecretStore[] | null>(null)
  const [projects, setProjects] = useState<Record<string, string>>({})
  const [answers, setAnswers] = useState<Answers>({})
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)

  const check = useCallback(async (store: string) => {
    setAnswers((known) => ({ ...known, [store]: undefined }))
    const answer = await checkStore(store).then(() => '', (cause) => apiError(cause))
    setAnswers((known) => ({ ...known, [store]: answer }))
    return answer
  }, [apiError])
  const refresh = useCallback(async () => {
    try {
      const [found, all] = await Promise.all([listStores(true), listProjects()])
      setStores(found)
      setProjects(Object.fromEntries(all.map((project) => [project.id, project.name])))
      setError('')
      for (const store of found) void check(store.name)
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError, check])
  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  const failure = error ? <ErrorState what={t('secrets.title')} message={error} onRetry={() => void refresh()} /> : null
  if (!stores) return failure ?? <LoadingRows rows={3} columns={3} />
  if (name) {
    const store = stores.find((item) => item.name === name)
    if (!store) return <ResourceEmpty framed icon={<KeyRound />} title={t('secrets.missing')} description={t('secrets.emptyHint')} actionLabel={t('secrets.see')} actionHref={LIST} />
    return <>{failure}<Store key={name} store={store} project={projects[store.projectId]} answer={answers[name]} check={() => check(name)} onGone={() => { void refresh(); navigate(LIST) }} /></>
  }

  return (
    <>
      {failure}
      {stores.length ? (
        <LayerCard flush title={t('secrets.title')} description={t('secrets.subtitle')} actions={<Button type="button" onClick={() => setAdding(true)}><Plus data-icon="inline-start" aria-hidden />{t('secrets.connect')}</Button>}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('secrets.store')}</th>
                <th scope="col">{t('ui.state')}</th>
                <th scope="col">{t('secrets.usedBy')}</th>
              </tr>
            </thead>
            <tbody>
              {stores.map((store) => (
                <tr key={store.id}>
                  <td className="nx-cell-primary">
                    <Link to={`${LIST}/${store.name}`} className="group flex items-center gap-3">
                      <span className="nx-tile" aria-hidden><KeyRound /></span>
                      <span className="min-w-0 [overflow-wrap:anywhere]">
                        <span className="block group-hover:underline">{store.name}</span>
                        <span className="block text-xs font-normal text-fg-dim">{t(`secrets.kind.${store.kind}` as MessageKey)}</span>
                      </span>
                    </Link>
                  </td>
                  <td data-label={t('ui.state')}>
                    <div>
                      <Answer value={answers[store.name]} />
                      {answers[store.name] ? <p className="mt-1 max-w-[44ch] text-xs text-err [overflow-wrap:anywhere]">{answers[store.name]}</p> : null}
                    </div>
                  </td>
                  <td data-label={t('secrets.usedBy')}>{store.apps.length === 0 ? t('secrets.noApps') : store.apps.length === 1 ? t('secrets.app') : t('secrets.apps', { n: store.apps.length })}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<KeyRound />} title={t('secrets.empty')} description={t('secrets.emptyHint')} actionLabel={t('secrets.connect')} onAction={() => setAdding(true)} />
      )}
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {adding ? <StoreForm stores={stores ?? []} onClose={() => setAdding(false)} onDone={(store) => { setAdding(false); void refresh(); navigate(`${LIST}/${store}`) }} /> : null}
        </DialogContent>
      </Dialog>
    </>
  )
}

function Answer({ value }: { value?: string }) {
  const { t } = useLocale()
  if (value === undefined) return <StatusBadge live tone="busy" label={t('secrets.state.trying')} />
  if (!value) return <StatusBadge live tone="ok" label={t('secrets.state.ok')} />
  return <StatusBadge live tone="err" label={t(value === t('error.secrets.refused') ? 'secrets.state.refused' : 'secrets.state.failed')} />
}

function Store({ store, project, answer, check, onGone }: { store: SecretStore; project?: string; answer?: string; check: () => Promise<string>; onGone: () => void }) {
  const { t, apiError } = useLocale()
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const [failed, setFailed] = useState<string[]>([])
  const names = store.apps.map((app) => app.name).join(', ')

  async function tryIt() {
    if (!(await check())) toast.success(t('secrets.works', { name: store.name }))
  }
  async function redeploy() {
    setBusy(true)
    try {
      const { deployed, failed } = await redeployApps(store.name)
      setFailed(failed)
      if (deployed.length) toast.success(t('secrets.redeployed', { apps: deployed.join(', ') }))
      else if (!failed.length) toast.info(t('secrets.redeployedNone'))
    } catch (cause) {
      toast.error(apiError(cause))
    }
    setBusy(false)
  }

  return (
    <>
      <Back to={LIST} label={t('secrets.title')} />
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-xl font-[650] [overflow-wrap:anywhere]">{store.name}</h2>
          <div className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-fg-dim">
            <Answer value={answer} />
            <span className="[overflow-wrap:anywhere]">{[t(`secrets.kind.${store.kind}` as MessageKey), store.target, project ? t('secrets.onlyProject', { name: project }) : ''].filter(Boolean).join(' · ')}</span>
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" disabled={answer === undefined} onClick={() => void tryIt()}>{t('secrets.try')}</Button>
          <Button type="button" variant="destructive" onClick={() => setAsking(true)}>{t('secrets.disconnect')}</Button>
        </div>
      </div>
      {answer ? (
        <section role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">
          <h2 className="mb-1 text-base font-[650]">{t(answer === t('error.secrets.refused') ? 'secrets.state.refused' : 'secrets.state.failed')}</h2>
          <p className="max-w-[70ch] text-fg-dim [overflow-wrap:anywhere]">{t('secrets.failedBody', { reason: answer })}</p>
        </section>
      ) : null}
      {store.apps.length ? (
        <LayerCard flush title={t('secrets.whoUses')} description={t('secrets.whoUsesHint')} actions={<Button type="button" variant="outline" disabled={busy} onClick={() => void redeploy()}>{t('secrets.redeploy')}</Button>}>
          {failed.length ? <p role="alert" className="border-b border-[var(--nx-divider)] px-(--nx-pad) py-3 text-sm text-err [overflow-wrap:anywhere]">{t('secrets.notDeployed', { apps: failed.join('; ') })}</p> : null}
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('databases.connect.app')}</th>
                <th scope="col">{t('secrets.secret')}</th>
              </tr>
            </thead>
            <tbody>
              {store.apps.map((app) => (
                <tr key={app.id}>
                  <td className="nx-cell-primary"><Link to={`/projects/${app.projectId}/workloads/${app.id}/environment-variables`} className="inline-flex min-h-6 min-w-6 items-center hover:underline [overflow-wrap:anywhere]">{app.name}</Link></td>
                  <td data-label={t('secrets.secret')}>
                    <div className="nx-mono text-xs [overflow-wrap:anywhere]">
                      {app.secrets.map((secret) => {
                        const [path, key = ''] = secret.split('#')
                        return <span key={secret} className="block">{showReference({ store: store.name, path, key })}</span>
                      })}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<KeyRound />} title={t('secrets.nobody')} description={t('secrets.nobodyHint')} />
      )}
      <ConfirmDestructiveDialog
        open={asking}
        onOpenChange={setAsking}
        title={t('secrets.disconnectTitle', { name: store.name })}
        description={names ? t('secrets.disconnectApps', { apps: names }) : t('secrets.disconnectNone')}
        actionLabel={t('secrets.disconnect')}
        onConfirm={() => disconnectStore(store.name, store.apps.length > 0)}
        success={t('secrets.disconnected', { name: store.name })}
        onDone={onGone}
      />
    </>
  )
}
