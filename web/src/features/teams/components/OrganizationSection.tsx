import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Download, Plus } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { SSOProvider } from '../../../gen/v1/team_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { auditExportUrl, createTeam, listSSOProviders, listTeams, upsertSSOProvider, usageExportUrl, type TeamItem } from '../services/teams-api'
import { SharedVariables } from './SharedVariables'

export function OrganizationSection({ canChange }: { canChange: boolean }) {
  const { t, apiError } = useLocale()
  const [found, setFound] = useState<{ teams: TeamItem[]; providers: SSOProvider[] } | null>(null)
  const [error, setError] = useState('')
  const [addingTeam, setAddingTeam] = useState(false)
  const [provider, setProvider] = useState<SSOProvider | 'new' | null>(null)

  const refresh = useCallback(async () => {
    try {
      const [teams, providers] = await Promise.all([listTeams(), listSSOProviders()])
      setFound({ teams, providers })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  async function download(kind: 'audit' | 'usage', format: 'json' | 'csv') {
    try {
      const { url, token } = kind === 'audit' ? auditExportUrl(format) : usageExportUrl(format)
      const response = await fetch(url, { headers: token ? { Authorization: `Bearer ${token}` } : {} })
      if (!response.ok) throw new Error(await response.text())
      const href = URL.createObjectURL(await response.blob())
      const anchor = document.createElement('a')
      anchor.href = href
      anchor.download = `${kind}.${format}`
      anchor.click()
      URL.revokeObjectURL(href)
    } catch (cause) {
      toast.error(apiError(cause))
    }
  }

  return (
    <>
      {error ? <ErrorState what={t('access.organization')} message={error} onRetry={() => void refresh()} /> : null}
      {!found ? (error ? null : <LoadingRows rows={3} />) : (
        <>
          <LayerCard
            flush
            title={t('teams.section.teams')}
            description={t('access.teamsHint')}
            actions={canChange ? <Button type="button" variant="outline" onClick={() => setAddingTeam(true)}><Plus data-icon="inline-start" aria-hidden />{t('teams.new')}</Button> : null}
          >
            <ul>
              {found.teams.map((team) => (
                <li key={team.id} className="border-b border-[var(--nx-divider)] last:border-b-0">
                  <Link to={`/teams/${team.id}`} className="flex flex-wrap items-center justify-between gap-2 px-(--nx-pad) py-4 hover:underline">
                    <span className="font-[600] [overflow-wrap:anywhere]">{team.name}</span>
                    {team.isDefault ? <span className="text-sm text-fg-dim">{t('access.defaultTeam')}</span> : null}
                  </Link>
                </li>
              ))}
            </ul>
          </LayerCard>

          <LayerCard
            flush={found.providers.length > 0}
            title={t('access.company')}
            description={t('access.companyHint')}
            actions={canChange ? <Button type="button" variant="outline" onClick={() => setProvider('new')}><Plus data-icon="inline-start" aria-hidden />{t('access.addCompany')}</Button> : null}
          >
            {found.providers.length ? (
              <ul>
                {found.providers.map((item) => (
                  <li key={item.id} className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--nx-divider)] px-(--nx-pad) py-4 last:border-b-0">
                    <span className="min-w-0 [overflow-wrap:anywhere]">
                      <span className="block font-[600]">{item.name}</span>
                      <span className="block text-sm text-fg-dim">{item.kind.toUpperCase()} · {item.issuerUrl}</span>
                    </span>
                    <span className="flex items-center gap-3">
                      <StatusBadge status={item.enabled ? 'ok' : 'off'} label={t(item.enabled ? 'access.on' : 'access.off')} />
                      {canChange ? <Button type="button" size="sm" variant="outline" onClick={() => setProvider(item)}>{t('access.edit')}</Button> : null}
                    </span>
                  </li>
                ))}
              </ul>
            ) : <p className="text-sm text-fg-dim">{t('teams.ssoNone')}</p>}
          </LayerCard>
        </>
      )}

      <SharedVariables canChange={canChange} />

      {canChange ? (
        <LayerCard title={t('access.records')} description={t('access.recordsHint')}>
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" onClick={() => void download('audit', 'csv')}><Download data-icon="inline-start" aria-hidden />{t('access.audit')}</Button>
            <Button type="button" variant="outline" onClick={() => void download('usage', 'csv')}><Download data-icon="inline-start" aria-hidden />{t('access.usage')}</Button>
          </div>
        </LayerCard>
      ) : null}

      <Dialog open={addingTeam} onOpenChange={setAddingTeam}>
        <DialogContent>{addingTeam ? <TeamForm onClose={() => setAddingTeam(false)} /> : null}</DialogContent>
      </Dialog>
      <Dialog open={!!provider} onOpenChange={(open) => { if (!open) setProvider(null) }}>
        <DialogContent>{provider ? <ProviderForm current={provider === 'new' ? null : provider} onClose={() => setProvider(null)} onSaved={refresh} /> : null}</DialogContent>
      </Dialog>
    </>
  )
}

function TeamForm({ onClose }: { onClose: () => void }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    try {
      const team = await createTeam(name.trim(), '')
      toast.success(t('teams.created'))
      navigate(`/teams/${team?.id ?? ''}`)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }
  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader><DialogTitle>{t('teams.new')}</DialogTitle><DialogDescription>{t('access.teamsHint')}</DialogDescription></DialogHeader>
      <FormField label={t('teams.teamName')} error={error}>
        {(field) => <Input {...field} required autoFocus autoComplete="off" value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || !name.trim()}>{t('teams.new')}</Button>
      </DialogFooter>
    </form>
  )
}

/** The server knows a provider by its name, so the name cannot change later. */
function ProviderForm({ current, onClose, onSaved }: { current: SSOProvider | null; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [kind, setKind] = useState(current?.kind || 'oidc')
  const [enabled, setEnabled] = useState(current?.enabled ?? true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const text = (name: string) => String(form.get(name) ?? '').trim()
    const url = text('url')
    const xml = text('xml')
    const saml = kind === 'saml'
    if (saml && !url && !xml && !current) return setError(t('teams.samlNeedsMetadata'))
    setBusy(true)
    setError('')
    try {
      await upsertSSOProvider({
        name: current?.name ?? text('name'),
        kind,
        issuerUrl: saml ? url || current?.issuerUrl || '' : url,
        clientId: saml ? '' : text('client'),
        clientSecret: saml ? '' : text('secret'),
        enabled,
        metadata: saml ? { ...current?.metadata, ...(xml ? { idp_metadata_xml: xml } : {}), ...(url ? { idp_metadata_url: url } : {}) } : {},
      })
      toast.success(t('access.companySaved'))
      onClose()
      await onSaved()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader><DialogTitle>{current?.name ?? t('access.addCompany')}</DialogTitle><DialogDescription>{t('access.companyForm')}</DialogDescription></DialogHeader>
      {current ? null : (
        <>
          <FormField label={t('teams.teamName')} help={t('access.companyName')}>{(field) => <Input {...field} name="name" required autoFocus autoComplete="off" />}</FormField>
          <FormField label={t('access.protocol')}>
            {(field) => <FormSelect id={field.id} value={kind} onValueChange={setKind} options={[{ value: 'oidc', label: 'OIDC' }, { value: 'saml', label: 'SAML' }]} />}
          </FormField>
        </>
      )}
      {kind === 'oidc' ? (
        <>
          <FormField label={t('teams.oidcIssuer')}>{(field) => <Input {...field} name="url" type="url" required defaultValue={current?.issuerUrl} placeholder="https://accounts.google.com" />}</FormField>
          <FormField label={t('teams.oidcClientId')}>{(field) => <Input {...field} name="client" required autoComplete="off" defaultValue={current?.clientId} />}</FormField>
          <FormField label={t('teams.oidcClientSecret')} help={current ? t('teams.secretKeepBlank') : undefined}>{(field) => <Input {...field} name="secret" type="password" autoComplete="new-password" />}</FormField>
        </>
      ) : (
        <>
          <FormField label={t('teams.samlMetadataUrl')}>{(field) => <Input {...field} name="url" type="url" defaultValue={current?.metadata.idp_metadata_url} />}</FormField>
          <FormField label={t('teams.samlMetadataXml')}>{(field) => <textarea {...field} name="xml" rows={4} className="nx-mono w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm" />}</FormField>
        </>
      )}
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" className="size-4 accent-primary" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} />
        {t('access.companyOn')}
      </label>
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('access.save')}</Button>
      </DialogFooter>
    </form>
  )
}
