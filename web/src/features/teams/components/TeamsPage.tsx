import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Download, KeyRound, Loader2Icon, Plus, Users } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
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
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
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
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useLocale } from '../../../shared/i18n'
import {
  auditExportUrl,
  createTeam,
  enableTOTP,
  getTeamUsage,
  listSSOProviders,
  listTeams,
  upsertSSOProvider,
  usageExportUrl,
  verifyTOTP,
  type TeamItem,
} from '../services/teams-api'
import {
  createPersonalAccessToken,
  listPersonalAccessTokens,
  revokePersonalAccessToken,
} from '../../auth/services/auth-api'
import type { PersonalAccessToken } from '../../../gen/v1/auth_pb'
import { OrganizationSharedVariablesCard } from './OrganizationSharedVariablesCard'

const textareaClass =
  'flex min-h-[80px] w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50 font-mono'

export function TeamsPage() {
  const { t } = useLocale()
  const navigate = useNavigate()
  const [teams, setTeams] = useState<TeamItem[]>([])
  const [cpuUsed, setCpuUsed] = useState<string>('—')
  const [ssoProviders, setSsoProviders] = useState<{ id: string; name: string; kind: string; enabled: boolean }[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [modalOpen, setModalOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [actionBusy, setActionBusy] = useState('')
  const [totpSecret, setTotpSecret] = useState('')
  const [totpCode, setTotpCode] = useState('')
  const [oidcForm, setOidcForm] = useState({
    name: 'Local OIDC',
    issuerUrl: 'http://127.0.0.1:5556/dex',
    clientId: 'norix-local',
    clientSecret: '',
  })
  const [samlForm, setSamlForm] = useState({
    name: 'Keycloak SAML',
    metadataUrl: '',
    metadataXml: '',
  })
  const [pats, setPats] = useState<PersonalAccessToken[]>([])
  const [patError, setPatError] = useState('')
  const [patName, setPatName] = useState('cli')
  const [patPlaintext, setPatPlaintext] = useState('')
  const [revokePatId, setRevokePatId] = useState('')

  async function refresh() {
    try {
      const [teamList, providers] = await Promise.all([listTeams(), listSSOProviders()])
      setTeams(teamList)
      setSsoProviders(providers.map((p) => ({ id: p.id, name: p.name, kind: p.kind, enabled: p.enabled })))
      const active = teamList.find((item) => item.isDefault) ?? teamList[0]
      if (active) {
        try {
          const snapshot = await getTeamUsage(active.id)
          setCpuUsed(String(snapshot.usage.cpuUsed))
        } catch {
          setCpuUsed('—')
        }
      } else {
        setCpuUsed('—')
      }
      try {
        const tokens = await listPersonalAccessTokens()
        setPats(tokens)
        setPatError('')
      } catch (cause) {
        setPats([])
        setPatError(cause instanceof Error ? cause.message : t('teams.patLoadFailed'))
      }
      setError('')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.loadFailed'))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void refresh()
  }, [t])

  async function onCreateTeam(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const name = String(form.get('name') ?? '').trim()
    if (!name) return
    setBusy(true)
    setError('')
    try {
      const created = await createTeam(name, '')
      setModalOpen(false)
      toast.success(t('teams.created'))
      await refresh()
      if (created?.id) navigate(`/teams/${created.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.createFailed'))
    } finally {
      setBusy(false)
    }
  }

  async function onUpsertOIDC() {
    setActionBusy('sso')
    setError('')
    try {
      await upsertSSOProvider({
        name: oidcForm.name.trim() || 'Local OIDC',
        kind: 'oidc',
        issuerUrl: oidcForm.issuerUrl.trim(),
        clientId: oidcForm.clientId.trim(),
        clientSecret: oidcForm.clientSecret.trim() || undefined,
        enabled: true,
      })
      toast.success(t('teams.oidcSaved'))
      setOidcForm((prev) => ({ ...prev, clientSecret: '' }))
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.ssoSaveFailed'))
    } finally {
      setActionBusy('')
    }
  }

  async function onUpsertSAML() {
    setActionBusy('saml')
    setError('')
    const metadataUrl = samlForm.metadataUrl.trim()
    const metadataXml = samlForm.metadataXml.trim()
    if (!metadataUrl && !metadataXml) {
      setError(t('teams.samlNeedsMetadata'))
      return
    }
    try {
      const metadata: Record<string, string> = {}
      if (metadataXml) metadata.idp_metadata_xml = metadataXml
      if (metadataUrl) metadata.idp_metadata_url = metadataUrl
      await upsertSSOProvider({
        name: samlForm.name.trim() || 'SAML',
        kind: 'saml',
        issuerUrl: metadataUrl,
        clientId: '',
        enabled: true,
        metadata,
      })
      toast.success(t('teams.samlSaved'))
      setSamlForm((prev) => ({ ...prev, metadataXml: '' }))
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.ssoSaveFailed'))
    } finally {
      setActionBusy('')
    }
  }

  async function onEnableTOTP() {
    setActionBusy('totp')
    setError('')
    try {
      const result = await enableTOTP()
      setTotpSecret(result.secret)
      toast.message(t('teams.totpEnrollHint'))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.totpEnableFailed'))
    } finally {
      setActionBusy('')
    }
  }

  async function onVerifyTOTP() {
    setActionBusy('verify')
    setError('')
    try {
      const result = await verifyTOTP(totpCode)
      if (result.verified) toast.success(t('teams.totpVerified'))
      else setError(t('teams.totpVerifyFailed'))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.totpVerifyFailed'))
    } finally {
      setActionBusy('')
    }
  }

  async function downloadExport(kind: 'audit' | 'usage', format: 'json' | 'csv') {
    setError('')
    try {
      const meta = kind === 'audit' ? auditExportUrl(format) : usageExportUrl(format)
      const response = await fetch(meta.url, {
        headers: meta.token ? { Authorization: `Bearer ${meta.token}` } : {},
      })
      if (!response.ok) throw new Error(await response.text())
      const blob = await response.blob()
      const href = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = href
      anchor.download = `${kind}-export.${format}`
      anchor.click()
      URL.revokeObjectURL(href)
      toast.success(t('teams.exportDownloaded', { kind, format }))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.exportFailed'))
    }
  }

  async function confirmRevokePat() {
    if (!revokePatId) return
    setActionBusy(`rev-${revokePatId}`)
    try {
      await revokePersonalAccessToken(revokePatId)
      toast.success(t('teams.patRevoked'))
      setRevokePatId('')
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.patRevokeFailed'))
    } finally {
      setActionBusy('')
    }
  }

  const defaults = teams.filter((team) => team.isDefault).length
  const revokePat = pats.find((tok) => tok.id === revokePatId)
  const tableTeams = useMemo(() => teams, [teams])
  const primaryTeam = teams.find((item) => item.isDefault) ?? teams[0]

  const metrics = [
    { label: t('teams.metric.teams'), value: loading ? null : String(teams.length) },
    { label: t('teams.metric.default'), value: loading ? null : String(defaults) },
    { label: t('teams.metric.sso'), value: loading ? null : String(ssoProviders.length) },
    { label: t('teams.metric.cpuUsed'), value: loading ? null : cpuUsed },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">{t('nav.access')}</h1>
          <p className="text-sm text-muted-foreground">{t('teams.subtitle')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" type="button" onClick={() => void downloadExport('audit', 'json')}>
            <Download data-icon="inline-start" />
            {t('teams.auditJson')}
          </Button>
          <Button variant="outline" size="sm" type="button" onClick={() => void downloadExport('usage', 'csv')}>
            <Download data-icon="inline-start" />
            {t('teams.usageCsv')}
          </Button>
          <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
            <Plus data-icon="inline-start" />
            {t('teams.new')}
          </Button>
        </div>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {metrics.map((item) => (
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

      <OrganizationSharedVariablesCard />

      <Card size="sm" className="border-dashed">
        <CardContent className="py-3 text-sm text-muted-foreground">
          Access console: teams and quotas, personal access tokens, SSO, and 2FA. Open a team row for members and limits.
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t('teams.section.teams')}</CardTitle>
          <CardDescription>
            {loading ? '…' : t('teams.teamsResultCount', { count: teams.length })}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {loading ? (
            <Skeleton className="h-24 w-full" />
          ) : teams.length === 0 ? (
            <Empty className="border border-dashed py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon"><Users /></EmptyMedia>
                <EmptyTitle>{t('teams.emptyTeamsTitle')}</EmptyTitle>
                <EmptyDescription>{t('teams.emptyTeamsDesc')}</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                  <Plus data-icon="inline-start" />
                  {t('teams.new')}
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('teams.col.team')}</TableHead>
                    <TableHead>{t('teams.col.status')}</TableHead>
                    <TableHead>{t('teams.col.default')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {tableTeams.map((team) => (
                    <TableRow
                      key={team.id}
                      className="cursor-pointer"
                      onClick={() => navigate(`/teams/${team.id}`)}
                    >
                      <TableCell>
                        <div className="flex flex-col gap-0.5">
                          <span className="font-medium">{team.name}</span>
                          <span className="text-xs text-muted-foreground">{team.slug}</span>
                        </div>
                      </TableCell>
                      <TableCell><Badge variant="default">{t('teams.status.active')}</Badge></TableCell>
                      <TableCell>{team.isDefault ? t('teams.col.defaultYes') : '—'}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t('teams.section.members')}</CardTitle>
          <CardDescription>{t('teams.membersOverviewDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          {teams.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('teams.membersNeedTeam')}</p>
          ) : (
            <div className="flex flex-wrap items-center gap-3">
              <p className="text-sm text-muted-foreground flex-1 min-w-[200px]">
                {t('teams.inviteRequiresAccount')}
              </p>
              <Button type="button" size="sm" variant="outline" asChild>
                <Link to={primaryTeam ? `/teams/${primaryTeam.id}` : '/teams'}>
                  {t('teams.manageMembers')}
                </Link>
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t('teams.section.sso')}</CardTitle>
          <CardDescription>
            {ssoProviders.length
              ? ssoProviders.map((p) => `${p.name} (${p.kind}${p.enabled ? '' : ', off'})`).join(', ')
              : t('teams.ssoNone')}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <FieldGroup className="gap-3">
            <Field>
              <FieldLabel htmlFor="oidc-name">{t('teams.oidcName')}</FieldLabel>
              <Input id="oidc-name" value={oidcForm.name} onChange={(e) => setOidcForm((prev) => ({ ...prev, name: e.target.value }))} />
            </Field>
            <Field>
              <FieldLabel htmlFor="oidc-issuer">{t('teams.oidcIssuer')}</FieldLabel>
              <Input id="oidc-issuer" value={oidcForm.issuerUrl} onChange={(e) => setOidcForm((prev) => ({ ...prev, issuerUrl: e.target.value }))} placeholder="http://127.0.0.1:5556/dex" />
            </Field>
            <Field>
              <FieldLabel htmlFor="oidc-client-id">{t('teams.oidcClientId')}</FieldLabel>
              <Input id="oidc-client-id" value={oidcForm.clientId} onChange={(e) => setOidcForm((prev) => ({ ...prev, clientId: e.target.value }))} />
            </Field>
            <Field>
              <FieldLabel htmlFor="oidc-client-secret">{t('teams.oidcClientSecret')}</FieldLabel>
              <Input id="oidc-client-secret" type="password" value={oidcForm.clientSecret} onChange={(e) => setOidcForm((prev) => ({ ...prev, clientSecret: e.target.value }))} placeholder={t('teams.secretKeepBlank')} />
            </Field>
          </FieldGroup>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="w-fit"
            disabled={actionBusy === 'sso' || !oidcForm.issuerUrl.trim() || !oidcForm.clientId.trim()}
            onClick={() => void onUpsertOIDC()}
          >
            {actionBusy === 'sso' ? '…' : t('teams.saveOidc')}
          </Button>

          <FieldGroup className="gap-3 border-t pt-4">
            <Field>
              <FieldLabel htmlFor="saml-name">{t('teams.samlName')}</FieldLabel>
              <Input id="saml-name" value={samlForm.name} onChange={(e) => setSamlForm((prev) => ({ ...prev, name: e.target.value }))} />
            </Field>
            <Field>
              <FieldLabel htmlFor="saml-metadata-url">{t('teams.samlMetadataUrl')}</FieldLabel>
              <Input id="saml-metadata-url" value={samlForm.metadataUrl} onChange={(e) => setSamlForm((prev) => ({ ...prev, metadataUrl: e.target.value }))} />
            </Field>
            <Field>
              <FieldLabel htmlFor="saml-metadata-xml">{t('teams.samlMetadataXml')}</FieldLabel>
              <textarea
                id="saml-metadata-xml"
                className={textareaClass}
                rows={4}
                value={samlForm.metadataXml}
                onChange={(e) => setSamlForm((prev) => ({ ...prev, metadataXml: e.target.value }))}
              />
            </Field>
          </FieldGroup>
          <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => e.preventDefault()}>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={actionBusy === 'saml' || (!samlForm.metadataUrl.trim() && !samlForm.metadataXml.trim())}
              onClick={() => void onUpsertSAML()}
            >
              {actionBusy === 'saml' ? '…' : t('teams.saveSaml')}
            </Button>
            <Button type="button" size="sm" variant="outline" disabled={actionBusy === 'totp'} onClick={() => void onEnableTOTP()}>
              <KeyRound data-icon="inline-start" />
              {actionBusy === 'totp' ? '…' : t('teams.enableTotp')}
            </Button>
          </form>
          {totpSecret ? (
            <code className="block break-all rounded-lg border bg-muted/40 p-2 font-mono text-xs">{totpSecret}</code>
          ) : null}
          <Field>
            <FieldLabel htmlFor="totp-code">{t('teams.totpCode')}</FieldLabel>
            <Input id="totp-code" value={totpCode} onChange={(e) => setTotpCode(e.target.value)} placeholder="123456" />
          </Field>
          <Button type="button" size="sm" variant="outline" className="w-fit" disabled={actionBusy === 'verify' || !totpCode.trim()} onClick={() => void onVerifyTOTP()}>
            {actionBusy === 'verify' ? '…' : t('teams.verifyTotp')}
          </Button>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t('teams.section.pat')}</CardTitle>
          <CardDescription>{t('teams.patDesc')}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          {patError ? (
            <Alert variant="destructive">
              <AlertDescription>{patError}</AlertDescription>
            </Alert>
          ) : null}
          <div className="flex flex-col gap-2 sm:flex-row sm:items-end">
            <Field className="flex-1">
              <FieldLabel htmlFor="pat-name">{t('teams.patName')}</FieldLabel>
              <Input id="pat-name" value={patName} onChange={(e) => setPatName(e.target.value)} />
            </Field>
            <Button
              type="button"
              size="sm"
              disabled={actionBusy === 'pat' || !patName.trim()}
              onClick={() => {
                void (async () => {
                  setActionBusy('pat')
                  setError('')
                  setPatPlaintext('')
                  try {
                    const result = await createPersonalAccessToken(patName.trim())
                    setPatPlaintext(result.plaintext)
                    toast.success(t('teams.patCreatedOnce'))
                    await refresh()
                  } catch (cause) {
                    setError(cause instanceof Error ? cause.message : t('teams.patCreateFailed'))
                  } finally {
                    setActionBusy('')
                  }
                })()
              }}
            >
              {actionBusy === 'pat' ? '…' : t('teams.patCreate')}
            </Button>
          </div>
          {patPlaintext ? (
            <code className="block break-all rounded-lg border bg-muted/40 p-3 font-mono text-xs" role="status">
              {patPlaintext}
            </code>
          ) : null}
          {pats.length === 0 && !patError ? (
            <Empty className="border border-dashed py-8">
              <EmptyHeader>
                <EmptyTitle>{t('teams.patEmpty')}</EmptyTitle>
                <EmptyDescription>{t('teams.patEmptyDesc')}</EmptyDescription>
              </EmptyHeader>
            </Empty>
          ) : null}
          {pats.length > 0 ? (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('teams.patName')}</TableHead>
                    <TableHead>{t('teams.patPrefix')}</TableHead>
                    <TableHead className="w-[100px]">{t('teams.col.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {pats.map((tok) => (
                    <TableRow key={tok.id}>
                      <TableCell className="font-medium">{tok.name}</TableCell>
                      <TableCell>
                        <span className="font-mono text-xs text-muted-foreground">{tok.tokenPrefix}…</span>
                        {tok.revokedAt ? <Badge variant="secondary" className="ml-2">{t('teams.patRevokedBadge')}</Badge> : null}
                      </TableCell>
                      <TableCell>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={!!tok.revokedAt || actionBusy === `rev-${tok.id}`}
                          onClick={() => setRevokePatId(tok.id)}
                        >
                          {t('teams.patRevoke')}
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          ) : null}
        </CardContent>
      </Card>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateTeam(event)}>
            <DialogHeader>
              <DialogTitle>{t('teams.newDialogTitle')}</DialogTitle>
              <DialogDescription>{t('teams.newDialogDesc')}</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="team-name">{t('teams.teamName')}</FieldLabel>
                <Input id="team-name" name="name" required placeholder="Engineering" disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? t('teams.creating') : t('teams.new')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={!!revokePatId} onOpenChange={(open) => { if (!open) setRevokePatId('') }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('teams.patRevokeTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {revokePat ? t('teams.patRevokeConfirm', { name: revokePat.name, prefix: revokePat.tokenPrefix }) : t('teams.patRevokeGeneric')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={!!actionBusy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={!revokePatId || !!actionBusy}
              onClick={(event) => {
                event.preventDefault()
                void confirmRevokePat()
              }}
            >
              {t('teams.patRevoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}