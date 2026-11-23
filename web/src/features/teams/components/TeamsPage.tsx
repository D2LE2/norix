import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Download, KeyRound, Loader2Icon, Plus, Users } from 'lucide-react'
import { cn } from 'cn'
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
import {
  addTeamMember,
  auditExportUrl,
  createTeam,
  enableTOTP,
  getTeamUsage,
  listSSOProviders,
  listTeams,
  setTeamQuota,
  upsertSSOProvider,
  usageExportUrl,
  verifyTOTP,
  type TeamItem,
  type TeamUsageItem,
} from '../services/teams-api'
import {
  createPersonalAccessToken,
  listPersonalAccessTokens,
  revokePersonalAccessToken,
} from '../../auth/services/auth-api'
import type { PersonalAccessToken } from '../../../gen/v1/auth_pb'

function bigintInput(value: bigint) {
  const n = Number(value)
  return Number.isFinite(n) ? String(n) : '0'
}

const textareaClass =
  'flex min-h-[80px] w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50 font-mono'

export function TeamsPage() {
  const [teams, setTeams] = useState<TeamItem[]>([])
  const [selectedId, setSelectedId] = useState('')
  const [usage, setUsage] = useState<TeamUsageItem | null>(null)
  const [ssoProviders, setSsoProviders] = useState<{ id: string; name: string; kind: string; enabled: boolean }[]>([])
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [modalOpen, setModalOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [actionBusy, setActionBusy] = useState('')
  const [memberEmail, setMemberEmail] = useState('')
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
  const [quotaForm, setQuotaForm] = useState({
    maxCpu: '4',
    maxMemoryMb: '8192',
    maxSandboxes: '5',
    maxPreviews: '10',
    maxDiskGb: '50',
    maxWorkloads: '0',
    maxReplicas: '0',
  })
  const [pats, setPats] = useState<PersonalAccessToken[]>([])
  const [patError, setPatError] = useState('')
  const [patName, setPatName] = useState('cli')
  const [patPlaintext, setPatPlaintext] = useState('')
  const [revokePatId, setRevokePatId] = useState('')

  async function refresh(teamId = selectedId) {
    try {
      const [teamList, providers] = await Promise.all([listTeams(), listSSOProviders()])
      setTeams(teamList)
      setSsoProviders(providers.map((p) => ({ id: p.id, name: p.name, kind: p.kind, enabled: p.enabled })))
      try {
        const tokens = await listPersonalAccessTokens()
        setPats(tokens)
        setPatError('')
      } catch (cause) {
        setPats([])
        setPatError(cause instanceof Error ? cause.message : 'Could not load personal access tokens')
      }
      const active = teamId && teamList.some((t) => t.id === teamId)
        ? teamId
        : (teamList[0]?.id || '')
      setSelectedId(active)
      if (active) {
        const snapshot = await getTeamUsage(active)
        setUsage(snapshot.usage)
        setQuotaForm({
          maxCpu: String(snapshot.quota.maxCpu || 0),
          maxMemoryMb: bigintInput(snapshot.quota.maxMemoryMb),
          maxSandboxes: String(snapshot.quota.maxSandboxes || 0),
          maxPreviews: String(snapshot.quota.maxPreviews || 0),
          maxDiskGb: bigintInput(snapshot.quota.maxDiskGb),
          maxWorkloads: String(snapshot.quota.maxWorkloads || 0),
          maxReplicas: String(snapshot.quota.maxReplicas || 0),
        })
      } else {
        setUsage(null)
      }
      setError('')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load teams')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void refresh()
  }, [])

  async function onCreateTeam(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const name = String(form.get('name') ?? '').trim()
    if (!name) return
    setBusy(true)
    setNotice('')
    setError('')
    try {
      const created = await createTeam(name, '')
      setModalOpen(false)
      setNotice('Team created')
      await refresh(created?.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not create team')
    } finally {
      setBusy(false)
    }
  }

  async function onSaveQuota(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!selectedId) return
    setActionBusy('quota')
    setNotice('')
    setError('')
    try {
      await setTeamQuota({
        teamId: selectedId,
        maxCpu: Number(quotaForm.maxCpu) || 0,
        maxMemoryMb: BigInt(quotaForm.maxMemoryMb || '0'),
        maxDiskGb: BigInt(quotaForm.maxDiskGb || '0'),
        maxSandboxes: Number(quotaForm.maxSandboxes) || 0,
        maxPreviews: Number(quotaForm.maxPreviews) || 0,
        maxWorkloads: Number(quotaForm.maxWorkloads) || 0,
        maxReplicas: Number(quotaForm.maxReplicas) || 0,
      })
      setNotice('Quota updated')
      await refresh(selectedId)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not save quota')
    } finally {
      setActionBusy('')
    }
  }

  async function onAddMember(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!selectedId || !memberEmail.trim()) return
    setActionBusy('member')
    setNotice('')
    setError('')
    try {
      await addTeamMember(selectedId, memberEmail.trim(), 'member')
      setMemberEmail('')
      setNotice('Member added')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not add member')
    } finally {
      setActionBusy('')
    }
  }

  async function onUpsertOIDC() {
    setActionBusy('sso')
    setNotice('')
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
      setNotice('OIDC provider saved — use Sign in with SSO on the login page')
      setOidcForm((prev) => ({ ...prev, clientSecret: '' }))
      await refresh(selectedId)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update SSO')
    } finally {
      setActionBusy('')
    }
  }

  async function onUpsertSAML() {
    setActionBusy('saml')
    setNotice('')
    setError('')
    const metadataUrl = samlForm.metadataUrl.trim()
    const metadataXml = samlForm.metadataXml.trim()
    if (!metadataUrl && !metadataXml) {
      setError('SAML needs a metadata URL or pasted IdP metadata XML')
      return
    }
    try {
      const metadata: Record<string, string> = {}
      if (metadataXml) metadata.idp_metadata_xml = metadataXml
      if (metadataUrl) metadata.idp_metadata_url = metadataUrl
      const saved = await upsertSSOProvider({
        name: samlForm.name.trim() || 'SAML',
        kind: 'saml',
        issuerUrl: metadataUrl,
        clientId: '',
        enabled: true,
        metadata,
      })
      const entity = saved?.metadata?.idp_entity_id || saved?.issuerUrl || ''
      setNotice(
        entity
          ? `SAML provider saved (entity ${entity}). Register SP metadata URL from docs /auth/saml/metadata?provider_id=…`
          : 'SAML provider saved — use Sign in with SSO on the login page',
      )
      setSamlForm((prev) => ({ ...prev, metadataXml: '' }))
      await refresh(selectedId)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not save SAML provider')
    } finally {
      setActionBusy('')
    }
  }

  async function onEnableTOTP() {
    setActionBusy('totp')
    setNotice('')
    setError('')
    try {
      const result = await enableTOTP()
      setTotpSecret(result.secret)
      setNotice('Scan or copy the TOTP secret and verify with a 6-digit code')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not enable TOTP')
    } finally {
      setActionBusy('')
    }
  }

  async function onVerifyTOTP() {
    setActionBusy('verify')
    setNotice('')
    setError('')
    try {
      const result = await verifyTOTP(totpCode)
      setNotice(result.verified ? '2FA enabled' : 'Verification failed')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not verify TOTP')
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
      setNotice(`Export ${kind} (${format}) downloaded`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Export failed')
    }
  }

  async function selectTeam(id: string) {
    setSelectedId(id)
    setLoading(true)
    await refresh(id)
  }

  async function confirmRevokePat() {
    if (!revokePatId) return
    setActionBusy(`rev-${revokePatId}`)
    try {
      await revokePersonalAccessToken(revokePatId)
      setNotice('Token revoked.')
      setRevokePatId('')
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not revoke')
    } finally {
      setActionBusy('')
    }
  }

  const selected = teams.find((team) => team.id === selectedId)
  const defaults = teams.filter((team) => team.isDefault).length
  const revokePat = pats.find((t) => t.id === revokePatId)

  const tableTeams = useMemo(() => teams, [teams])

  const metrics = [
    { label: 'Teams', value: loading ? null : String(teams.length) },
    { label: 'Default', value: loading ? null : String(defaults) },
    { label: 'SSO', value: loading ? null : String(ssoProviders.length) },
    { label: 'CPU used', value: usage ? String(usage.cpuUsed) : '—' },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Teams</h1>
          <p className="text-sm text-muted-foreground">Teams, quotas, SSO, and usage export</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" type="button" onClick={() => void downloadExport('audit', 'json')}>
            <Download data-icon="inline-start" />
            Audit JSON
          </Button>
          <Button variant="outline" size="sm" type="button" onClick={() => void downloadExport('usage', 'csv')}>
            <Download data-icon="inline-start" />
            Usage CSV
          </Button>
          <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
            <Plus data-icon="inline-start" />
            New team
          </Button>
        </div>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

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

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(320px,420px)]">
        <Card>
          <CardHeader>
            <CardTitle>Teams</CardTitle>
            <CardDescription>
              {loading ? '…' : `${teams.length} result${teams.length === 1 ? '' : 's'}`}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {loading ? (
              <Skeleton className="h-24 w-full" />
            ) : teams.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><Users /></EmptyMedia>
                  <EmptyTitle>No teams</EmptyTitle>
                  <EmptyDescription>Create one to manage quotas and members.</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                    <Plus data-icon="inline-start" />
                    New team
                  </Button>
                </EmptyContent>
              </Empty>
            ) : (
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Team</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>Default</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {tableTeams.map((team) => (
                      <TableRow
                        key={team.id}
                        className={cn('cursor-pointer', selectedId === team.id && 'bg-muted')}
                        onClick={() => void selectTeam(team.id)}
                      >
                        <TableCell>
                          <div className="flex flex-col gap-0.5">
                            <span className="font-medium">{team.name}</span>
                            <span className="text-xs text-muted-foreground">{team.slug}</span>
                          </div>
                        </TableCell>
                        <TableCell><Badge variant="default">active</Badge></TableCell>
                        <TableCell>{team.isDefault ? 'yes' : '—'}</TableCell>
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
            <CardTitle className="text-base">Detail</CardTitle>
            <CardDescription>
              {selected ? selected.name : 'Select a team for quota, members, and SSO.'}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex max-h-[70vh] flex-col gap-4 overflow-y-auto">
            {!selected ? (
              <p className="text-sm text-muted-foreground">Select a team from the table.</p>
            ) : (
              <>
                <p className="text-sm text-muted-foreground">
                  {selected.slug}{selected.isDefault ? ' · default' : ''}
                </p>

                {usage ? (
                  <dl className="grid grid-cols-2 gap-2 text-sm">
                    <div><dt className="text-muted-foreground">CPU used</dt><dd>{usage.cpuUsed}</dd></div>
                    <div><dt className="text-muted-foreground">RAM MB</dt><dd>{String(usage.memoryMbUsed)}</dd></div>
                    <div><dt className="text-muted-foreground">Workloads</dt><dd>{usage.workloadsUsed}</dd></div>
                    <div><dt className="text-muted-foreground">Replicas</dt><dd>{usage.replicasUsed}</dd></div>
                    <div><dt className="text-muted-foreground">Sandboxes</dt><dd>{usage.sandboxesUsed}</dd></div>
                    <div><dt className="text-muted-foreground">Previews</dt><dd>{usage.previewsUsed}</dd></div>
                    <div><dt className="text-muted-foreground">Disk GB</dt><dd>{String(usage.diskGbUsed)}</dd></div>
                  </dl>
                ) : null}

                <form className="flex flex-col gap-3 border-t pt-4" onSubmit={(event) => void onSaveQuota(event)}>
                  <h4 className="text-sm font-medium">Quota</h4>
                  <FieldGroup className="gap-3">
                    <QuotaField id="quota-cpu" label="Max vCPU" value={quotaForm.maxCpu} onChange={(v) => setQuotaForm((s) => ({ ...s, maxCpu: v }))} />
                    <QuotaField id="quota-ram" label="Max RAM MB" value={quotaForm.maxMemoryMb} onChange={(v) => setQuotaForm((s) => ({ ...s, maxMemoryMb: v }))} />
                    <QuotaField id="quota-workloads" label="Max workloads" value={quotaForm.maxWorkloads} onChange={(v) => setQuotaForm((s) => ({ ...s, maxWorkloads: v }))} />
                    <QuotaField id="quota-replicas" label="Max replicas" value={quotaForm.maxReplicas} onChange={(v) => setQuotaForm((s) => ({ ...s, maxReplicas: v }))} />
                    <QuotaField id="quota-sandboxes" label="Max sandboxes" value={quotaForm.maxSandboxes} onChange={(v) => setQuotaForm((s) => ({ ...s, maxSandboxes: v }))} />
                    <QuotaField id="quota-previews" label="Max previews" value={quotaForm.maxPreviews} onChange={(v) => setQuotaForm((s) => ({ ...s, maxPreviews: v }))} />
                    <QuotaField id="quota-disk" label="Max disk GB" value={quotaForm.maxDiskGb} onChange={(v) => setQuotaForm((s) => ({ ...s, maxDiskGb: v }))} />
                  </FieldGroup>
                  <p className="text-xs text-muted-foreground">
                    0 = unlimited. Exceeding quota → FailedPrecondition without affecting other teams.
                  </p>
                  <Button type="submit" size="sm" disabled={actionBusy === 'quota'}>
                    {actionBusy === 'quota' ? <Loader2Icon className="size-4 animate-spin" /> : null}
                    {actionBusy === 'quota' ? 'Saving…' : 'Save quota'}
                  </Button>
                </form>

                <form className="flex flex-col gap-3 border-t pt-4" onSubmit={(event) => void onAddMember(event)}>
                  <h4 className="text-sm font-medium">Members</h4>
                  <Field>
                    <FieldLabel htmlFor="team-member">Email</FieldLabel>
                    <Input
                      id="team-member"
                      value={memberEmail}
                      onChange={(e) => setMemberEmail(e.target.value)}
                      placeholder="user@example.com"
                    />
                  </Field>
                  <Button type="submit" size="sm" disabled={actionBusy === 'member' || !memberEmail.trim()}>
                    {actionBusy === 'member' ? '…' : 'Add member'}
                  </Button>
                </form>

                <div className="flex flex-col gap-3 border-t pt-4">
                  <h4 className="text-sm font-medium">SSO and 2FA</h4>
                  <p className="text-xs text-muted-foreground">
                    Providers: {ssoProviders.length
                      ? ssoProviders.map((p) => `${p.name} (${p.kind}${p.enabled ? '' : ', off'})`).join(', ')
                      : 'none'}
                  </p>
                  <FieldGroup className="gap-3">
                    <Field>
                      <FieldLabel htmlFor="oidc-name">OIDC name</FieldLabel>
                      <Input id="oidc-name" value={oidcForm.name} onChange={(e) => setOidcForm((prev) => ({ ...prev, name: e.target.value }))} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="oidc-issuer">Issuer URL</FieldLabel>
                      <Input id="oidc-issuer" value={oidcForm.issuerUrl} onChange={(e) => setOidcForm((prev) => ({ ...prev, issuerUrl: e.target.value }))} placeholder="http://127.0.0.1:5556/dex" />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="oidc-client-id">Client ID</FieldLabel>
                      <Input id="oidc-client-id" value={oidcForm.clientId} onChange={(e) => setOidcForm((prev) => ({ ...prev, clientId: e.target.value }))} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="oidc-client-secret">Client secret</FieldLabel>
                      <Input id="oidc-client-secret" type="password" value={oidcForm.clientSecret} onChange={(e) => setOidcForm((prev) => ({ ...prev, clientSecret: e.target.value }))} placeholder="leave blank to keep existing" />
                    </Field>
                  </FieldGroup>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={actionBusy === 'sso' || !oidcForm.issuerUrl.trim() || !oidcForm.clientId.trim()}
                    onClick={() => void onUpsertOIDC()}
                  >
                    {actionBusy === 'sso' ? '…' : 'Save OIDC provider'}
                  </Button>

                  <FieldGroup className="gap-3">
                    <Field>
                      <FieldLabel htmlFor="saml-name">SAML name</FieldLabel>
                      <Input id="saml-name" value={samlForm.name} onChange={(e) => setSamlForm((prev) => ({ ...prev, name: e.target.value }))} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="saml-metadata-url">IdP metadata URL</FieldLabel>
                      <Input id="saml-metadata-url" value={samlForm.metadataUrl} onChange={(e) => setSamlForm((prev) => ({ ...prev, metadataUrl: e.target.value }))} placeholder="https://idp.example/realms/norix/protocol/saml/descriptor" />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="saml-metadata-xml">IdP metadata XML (paste)</FieldLabel>
                      <textarea
                        id="saml-metadata-xml"
                        className={textareaClass}
                        rows={4}
                        value={samlForm.metadataXml}
                        onChange={(e) => setSamlForm((prev) => ({ ...prev, metadataXml: e.target.value }))}
                        placeholder="<EntityDescriptor …>"
                      />
                    </Field>
                  </FieldGroup>
                  <p className="text-xs text-muted-foreground">
                    Import tested against Keycloak-shaped and TestShib metadata. Private metadata hosts need NORIX_GIT_SSRF_ALLOWLIST.
                  </p>
                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={actionBusy === 'saml' || (!samlForm.metadataUrl.trim() && !samlForm.metadataXml.trim())}
                      onClick={() => void onUpsertSAML()}
                    >
                      {actionBusy === 'saml' ? '…' : 'Save SAML provider'}
                    </Button>
                    <Button type="button" size="sm" variant="outline" disabled={actionBusy === 'totp'} onClick={() => void onEnableTOTP()}>
                      <KeyRound data-icon="inline-start" />
                      {actionBusy === 'totp' ? '…' : 'Enable TOTP'}
                    </Button>
                  </div>
                  {totpSecret ? (
                    <code className="block break-all rounded-lg border bg-muted/40 p-2 font-mono text-xs">{totpSecret}</code>
                  ) : null}
                  <Field>
                    <FieldLabel htmlFor="totp-code">TOTP code</FieldLabel>
                    <Input id="totp-code" value={totpCode} onChange={(e) => setTotpCode(e.target.value)} placeholder="123456" />
                  </Field>
                  <Button type="button" size="sm" variant="outline" disabled={actionBusy === 'verify' || !totpCode.trim()} onClick={() => void onVerifyTOTP()}>
                    {actionBusy === 'verify' ? '…' : 'Verify'}
                  </Button>
                </div>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Personal access tokens</CardTitle>
          <CardDescription>
            Use as <code className="rounded bg-muted px-1 text-xs">Authorization: Bearer norix_pat_…</code> for CLI/API.
            Hashed at rest; plaintext shown once.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          {patError ? (
            <Alert variant="destructive">
              <AlertDescription>{patError}</AlertDescription>
            </Alert>
          ) : null}
          <div className="flex flex-col gap-2 sm:flex-row sm:items-end">
            <Field className="flex-1">
              <FieldLabel htmlFor="pat-name">Name</FieldLabel>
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
                    setNotice('Copy the token now — it will not be shown again.')
                    await refresh()
                  } catch (cause) {
                    setError(cause instanceof Error ? cause.message : 'Could not create token')
                  } finally {
                    setActionBusy('')
                  }
                })()
              }}
            >
              {actionBusy === 'pat' ? '…' : 'Create token'}
            </Button>
          </div>
          {patPlaintext ? (
            <code className="block break-all rounded-lg border bg-muted/40 p-3 font-mono text-xs" role="status">
              {patPlaintext}
            </code>
          ) : null}
          {pats.length === 0 ? (
            <p className="text-sm text-muted-foreground">No tokens yet.</p>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Name</TableHead>
                    <TableHead>Prefix</TableHead>
                    <TableHead className="w-[100px]">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {pats.map((tok) => (
                    <TableRow key={tok.id}>
                      <TableCell className="font-medium">{tok.name}</TableCell>
                      <TableCell>
                        <span className="font-mono text-xs text-muted-foreground">{tok.tokenPrefix}…</span>
                        {tok.revokedAt ? <Badge variant="secondary" className="ml-2">revoked</Badge> : null}
                      </TableCell>
                      <TableCell>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={!!tok.revokedAt || actionBusy === `rev-${tok.id}`}
                          onClick={() => setRevokePatId(tok.id)}
                        >
                          Revoke
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateTeam(event)}>
            <DialogHeader>
              <DialogTitle>New team</DialogTitle>
              <DialogDescription>Create a team for quotas and members.</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="team-name">Name</FieldLabel>
                <Input id="team-name" name="name" required placeholder="Engineering" disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>Cancel</Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? 'Creating…' : 'Create team'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={!!revokePatId} onOpenChange={(open) => { if (!open) setRevokePatId('') }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke token?</AlertDialogTitle>
            <AlertDialogDescription>
              {revokePat ? `Revoke PAT "${revokePat.name}" (${revokePat.tokenPrefix}…)? CLI sessions using it will fail.` : 'Revoke this token.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={!!actionBusy}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={!revokePatId || !!actionBusy}
              onClick={(event) => {
                event.preventDefault()
                void confirmRevokePat()
              }}
            >
              Revoke
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}

function QuotaField({
  id,
  label,
  value,
  onChange,
}: {
  id: string
  label: string
  value: string
  onChange: (value: string) => void
}) {
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input id={id} value={value} onChange={(e) => onChange(e.target.value)} />
    </Field>
  )
}