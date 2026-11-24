import { useEffect, useState, type FormEvent } from 'react'
import { ChevronRight, Loader2Icon, UserPlus, Users } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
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
  addTeamMember,
  getTeamUsage,
  listTeamMembers,
  listTeams,
  setTeamQuota,
  type TeamItem,
  type TeamMemberItem,
  type TeamUsageItem,
} from '../services/teams-api'
import { TeamSharedVariablesCard } from './TeamSharedVariablesCard'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function bigintInput(value: bigint) {
  const n = Number(value)
  return Number.isFinite(n) ? String(n) : '0'
}

function memberRoleVariant(role: string): 'default' | 'secondary' | 'outline' {
  const key = role.toLowerCase()
  if (key === 'owner' || key === 'admin') return 'default'
  return 'secondary'
}

function roleLabel(role: string, t: (key: import('../../../shared/i18n').MessageKey) => string) {
  const key = role.toLowerCase()
  if (key === 'owner') return t('teams.role.owner')
  if (key === 'admin') return t('teams.role.admin')
  return t('teams.role.member')
}

export function TeamDetailPage() {
  const { t } = useLocale()
  const { teamId = '' } = useParams()
  const navigate = useNavigate()
  const [team, setTeam] = useState<TeamItem | null>(null)
  const [members, setMembers] = useState<TeamMemberItem[]>([])
  const [usage, setUsage] = useState<TeamUsageItem | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [actionBusy, setActionBusy] = useState('')
  const [inviteOpen, setInviteOpen] = useState(false)
  const [inviteEmail, setInviteEmail] = useState('')
  const [inviteRole, setInviteRole] = useState('member')
  const [inviteError, setInviteError] = useState('')
  const [quotaForm, setQuotaForm] = useState({
    maxCpu: '4',
    maxMemoryMb: '8192',
    maxSandboxes: '5',
    maxPreviews: '10',
    maxDiskGb: '50',
    maxWorkloads: '0',
    maxReplicas: '0',
  })

  async function refreshMembers(id: string) {
    const items = await listTeamMembers(id)
    setMembers(items)
  }

  async function refreshTeam() {
    if (!teamId) return
    const teamList = await listTeams()
    const found = teamList.find((item) => item.id === teamId) ?? null
    setTeam(found)
    if (!found) return
    const [snapshot, memberList] = await Promise.all([
      getTeamUsage(teamId),
      listTeamMembers(teamId),
    ])
    setUsage(snapshot.usage)
    setMembers(memberList)
    setQuotaForm({
      maxCpu: String(snapshot.quota.maxCpu || 0),
      maxMemoryMb: bigintInput(snapshot.quota.maxMemoryMb),
      maxSandboxes: String(snapshot.quota.maxSandboxes || 0),
      maxPreviews: String(snapshot.quota.maxPreviews || 0),
      maxDiskGb: bigintInput(snapshot.quota.maxDiskGb),
      maxWorkloads: String(snapshot.quota.maxWorkloads || 0),
      maxReplicas: String(snapshot.quota.maxReplicas || 0),
    })
    return found
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const found = await refreshTeam()
        if (!cancelled && !found) setError(t('teams.notFound'))
      } catch (cause) {
        if (!cancelled) {
          setError(cause instanceof Error ? cause.message : t('teams.loadFailed'))
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [teamId, t])

  async function onSaveQuota(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!teamId) return
    setActionBusy('quota')
    setError('')
    try {
      await setTeamQuota({
        teamId,
        maxCpu: Number(quotaForm.maxCpu) || 0,
        maxMemoryMb: BigInt(quotaForm.maxMemoryMb || '0'),
        maxDiskGb: BigInt(quotaForm.maxDiskGb || '0'),
        maxSandboxes: Number(quotaForm.maxSandboxes) || 0,
        maxPreviews: Number(quotaForm.maxPreviews) || 0,
        maxWorkloads: Number(quotaForm.maxWorkloads) || 0,
        maxReplicas: Number(quotaForm.maxReplicas) || 0,
      })
      toast.success(t('teams.quotaSaved'))
      await refreshTeam()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('teams.quotaSaveFailed'))
    } finally {
      setActionBusy('')
    }
  }

  async function onInviteMember(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!teamId || !inviteEmail.trim()) return
    setActionBusy('invite')
    setInviteError('')
    try {
      await addTeamMember(teamId, inviteEmail.trim(), inviteRole)
      toast.success(t('teams.memberAdded'))
      setInviteOpen(false)
      setInviteEmail('')
      setInviteRole('member')
      await refreshMembers(teamId)
    } catch (cause) {
      setInviteError(cause instanceof Error ? cause.message : t('teams.addMemberFailed'))
    } finally {
      setActionBusy('')
    }
  }

  if (loading) {
    return (
      <section className="flex flex-col gap-4">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-40 w-full" />
      </section>
    )
  }

  if (!team) {
    return (
      <section className="flex flex-col gap-4">
        <nav className="flex items-center gap-1 text-sm text-muted-foreground">
          <Link to="/teams" className="hover:text-foreground">
            {t('nav.access')}
          </Link>
          <ChevronRight className="size-4" />
          <span>{t('teams.notFound')}</span>
        </nav>
        <Alert variant="destructive">
          <AlertDescription>{error || t('teams.notFound')}</AlertDescription>
        </Alert>
        <Button type="button" variant="outline" size="sm" onClick={() => navigate('/teams')}>
          {t('teams.backToAccess')}
        </Button>
      </section>
    )
  }

  return (
    <section className="flex flex-col gap-4">
      <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground">
        <Link to="/teams" className="hover:text-foreground">
          {t('nav.access')}
        </Link>
        <ChevronRight className="size-4" />
        <span className="text-foreground">{team.name}</span>
      </nav>

      <header className="flex flex-col gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">{team.name}</h1>
        <p className="text-sm text-muted-foreground">
          {team.slug}
          {team.isDefault ? ` · ${t('teams.metric.default').toLowerCase()}` : ''}
        </p>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {usage ? (
        <Card size="sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">{t('teams.usageTitle')}</CardTitle>
          </CardHeader>
          <CardContent>
            <dl className="grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
              <UsageStat label={t('teams.metric.cpuUsed')} value={String(usage.cpuUsed)} />
              <UsageStat label="RAM MB" value={String(usage.memoryMbUsed)} />
              <UsageStat label={t('teams.usage.workloads')} value={String(usage.workloadsUsed)} />
              <UsageStat label={t('teams.usage.replicas')} value={String(usage.replicasUsed)} />
            </dl>
          </CardContent>
        </Card>
      ) : null}

      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t('teams.quotaTitle')}</CardTitle>
          <CardDescription>{t('teams.quotaHint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="flex flex-col gap-3" onSubmit={(event) => void onSaveQuota(event)}>
            <FieldGroup className="gap-3 sm:grid sm:grid-cols-2">
              <QuotaField id="quota-cpu" label={t('teams.quota.maxCpu')} value={quotaForm.maxCpu} onChange={(v) => setQuotaForm((s) => ({ ...s, maxCpu: v }))} />
              <QuotaField id="quota-ram" label={t('teams.quota.maxRam')} value={quotaForm.maxMemoryMb} onChange={(v) => setQuotaForm((s) => ({ ...s, maxMemoryMb: v }))} />
              <QuotaField id="quota-workloads" label={t('teams.quota.maxWorkloads')} value={quotaForm.maxWorkloads} onChange={(v) => setQuotaForm((s) => ({ ...s, maxWorkloads: v }))} />
              <QuotaField id="quota-replicas" label={t('teams.quota.maxReplicas')} value={quotaForm.maxReplicas} onChange={(v) => setQuotaForm((s) => ({ ...s, maxReplicas: v }))} />
            </FieldGroup>
            <Button type="submit" size="sm" className="w-fit" disabled={actionBusy === 'quota'}>
              {actionBusy === 'quota' ? <Loader2Icon className="size-4 animate-spin" /> : null}
              {actionBusy === 'quota' ? t('teams.quotaSaving') : t('teams.quotaSave')}
            </Button>
          </form>
        </CardContent>
      </Card>

      <TeamSharedVariablesCard teamId={teamId} members={members} />

      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-2">
          <div className="flex flex-col gap-1">
            <CardTitle className="text-base">{t('teams.section.members')}</CardTitle>
            <CardDescription>{t('teams.inviteRequiresAccount')}</CardDescription>
          </div>
          <Button type="button" size="sm" onClick={() => { setInviteError(''); setInviteOpen(true) }}>
            <UserPlus data-icon="inline-start" />
            {t('teams.inviteMember')}
          </Button>
        </CardHeader>
        <CardContent>
          {members.length === 0 ? (
            <Empty className="border border-dashed py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon"><Users /></EmptyMedia>
                <EmptyTitle>{t('teams.noMembers')}</EmptyTitle>
                <EmptyDescription>{t('teams.membersEmptyDesc')}</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button type="button" size="sm" onClick={() => setInviteOpen(true)}>
                  <UserPlus data-icon="inline-start" />
                  {t('teams.inviteMember')}
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('teams.memberName')}</TableHead>
                    <TableHead>{t('teams.memberEmail')}</TableHead>
                    <TableHead>{t('teams.memberRoleCol')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {members.map((member) => (
                    <TableRow key={member.userId}>
                      <TableCell className="font-medium">{member.name || '—'}</TableCell>
                      <TableCell>{member.email}</TableCell>
                      <TableCell>
                        <Badge variant={memberRoleVariant(member.role)}>{roleLabel(member.role, t)}</Badge>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={inviteOpen} onOpenChange={setInviteOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onInviteMember(event)}>
            <DialogHeader>
              <DialogTitle>{t('teams.inviteDialogTitle')}</DialogTitle>
              <DialogDescription>{t('teams.inviteDialogDesc')}</DialogDescription>
            </DialogHeader>
            {inviteError ? (
              <Alert variant="destructive">
                <AlertDescription>{inviteError}</AlertDescription>
              </Alert>
            ) : null}
            <FieldGroup className="gap-3">
              <Field>
                <FieldLabel htmlFor="invite-email">{t('teams.memberEmail')}</FieldLabel>
                <Input
                  id="invite-email"
                  type="email"
                  required
                  value={inviteEmail}
                  onChange={(e) => setInviteEmail(e.target.value)}
                  placeholder="user@example.com"
                  disabled={actionBusy === 'invite'}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="invite-role">{t('teams.memberRole')}</FieldLabel>
                <select
                  id="invite-role"
                  className={selectClass}
                  value={inviteRole}
                  onChange={(e) => setInviteRole(e.target.value)}
                  disabled={actionBusy === 'invite'}
                >
                  <option value="member">{t('teams.role.member')}</option>
                  <option value="admin">{t('teams.role.admin')}</option>
                </select>
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setInviteOpen(false)} disabled={actionBusy === 'invite'}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={actionBusy === 'invite' || !inviteEmail.trim()}>
                {actionBusy === 'invite' ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {actionBusy === 'invite' ? t('teams.inviteSending') : t('teams.inviteMember')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}

function UsageStat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="font-medium tabular-nums">{value}</dd>
    </div>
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