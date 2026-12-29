import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { UserPlus } from 'lucide-react'
import { Link, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { FieldGrid, FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { sessionStore } from '../../auth/services/session'
import { getPeople, type Person } from '../services/people-api'
import { addTeamMember, getTeamUsage, listTeamMembers, listTeams, setTeamQuota, type TeamItem, type TeamMemberItem, type TeamQuotaItem, type TeamUsageItem } from '../services/teams-api'
import { SharedVariables } from './SharedVariables'

type Found = { team: TeamItem; members: TeamMemberItem[]; usage: TeamUsageItem; quota: TeamQuotaItem }

const ROLE: Record<string, MessageKey> = { owner: 'access.role.owner', admin: 'access.role.admin' }

/** The four limits of the page, with what the team uses of each one. */
const LIMITS = [
  { name: 'maxCpu', used: 'cpuUsed', label: 'access.limit.cpu' },
  { name: 'maxMemoryMb', used: 'memoryMbUsed', label: 'access.limit.memory' },
  { name: 'maxWorkloads', used: 'workloadsUsed', label: 'access.limit.apps' },
  { name: 'maxReplicas', used: 'replicasUsed', label: 'access.limit.copies' },
] as const

export function TeamDetailPage() {
  const { t, apiError } = useLocale()
  const { teamId = '' } = useParams()
  const [found, setFound] = useState<Found | null>(null)
  const [missing, setMissing] = useState(false)
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)
  const user = sessionStore.getUser()
  const manages = user?.role === Role.OWNER || user?.role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      const team = (await listTeams()).find((item) => item.id === teamId)
      setMissing(!team)
      if (!team) return
      const [{ usage, quota }, members] = await Promise.all([getTeamUsage(teamId), listTeamMembers(teamId)])
      setFound({ team, members, usage, quota })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [teamId, apiError])

  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  const back = <Link to="/access/organization" className="text-sm text-fg-dim hover:underline">← {t('access.organization')}</Link>
  if (!found || missing) {
    return (
      <section className="flex flex-col items-start gap-6">
        {back}
        {missing ? <h1 className="nx-title">{t('teams.notFound')}</h1> : error ? <ErrorState what={t('teams.col.team')} message={error} onRetry={() => void refresh()} /> : <LoadingRows rows={4} className="w-full" />}
      </section>
    )
  }
  const { team, members, usage, quota } = found
  // The admins of a team can also change its variables.
  const mine = members.find((member) => member.userId === user?.id)?.role

  return (
    <section className="flex flex-col gap-6">
      <header>
        {back}
        <h1 className="nx-title mt-2 [overflow-wrap:anywhere]">{team.name}</h1>
        {team.isDefault ? <p className="text-sm text-fg-dim">{t('access.defaultTeam')}</p> : null}
      </header>
      {error ? <ErrorState what={team.name} message={error} onRetry={() => void refresh()} /> : null}

      <LayerCard
        flush
        title={t('teams.section.members')}
        actions={manages ? <Button type="button" onClick={() => setAdding(true)}><UserPlus data-icon="inline-start" aria-hidden />{t('teams.inviteMember')}</Button> : null}
      >
        {members.length ? (
          <table className="nx-table nx-table--stack">
            <thead><tr><th scope="col">{t('access.person')}</th><th scope="col">{t('teams.memberRole')}</th></tr></thead>
            <tbody>
              {members.map((member) => (
                <tr key={member.userId}>
                  <td className="nx-cell-primary [overflow-wrap:anywhere]">{member.name}<span className="block text-sm font-normal text-fg-dim">{member.email}</span></td>
                  <td data-label={t('teams.memberRole')}>{t(ROLE[member.role.toLowerCase()] ?? 'access.role.member')}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : <p className="p-(--nx-pad) text-sm text-fg-dim">{t('teams.noMembers')}</p>}
      </LayerCard>

      <Limits key={JSON.stringify(LIMITS.map((item) => String(quota[item.name])))} usage={usage} quota={quota} canChange={manages} onSaved={refresh} />
      <SharedVariables teamId={team.id} canChange={manages || mine === 'owner' || mine === 'admin'} />

      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent>{adding ? <AddMember team={team} members={members} onClose={() => setAdding(false)} onSaved={refresh} /> : null}</DialogContent>
      </Dialog>
    </section>
  )
}

function Limits({ usage, quota, canChange, onSaved }: { usage: TeamUsageItem; quota: TeamQuotaItem; canChange: boolean; onSaved: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(LIMITS.map((item) => [item.name, Number(quota[item.name]) ? String(quota[item.name]) : ''])))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      // The limits that this page does not show keep their value.
      await setTeamQuota({ ...quota, maxCpu: Number(values.maxCpu), maxMemoryMb: BigInt(values.maxMemoryMb || 0), maxWorkloads: Number(values.maxWorkloads), maxReplicas: Number(values.maxReplicas) })
      toast.success(t('teams.quotaSaved'))
      await onSaved()
    } catch (cause) {
      setError(apiError(cause))
    }
    setBusy(false)
  }

  return (
    <LayerCard title={t('access.limits')} description={t('access.limitsHint')}>
      <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
        <FieldGrid>
          {LIMITS.map((item) => (
            <FormField key={item.name} label={t(item.label)} help={t('access.limit.used', { n: String(usage[item.used]) })}>
              {(field) => <Input {...field} type="number" min={0} step={1} inputMode="numeric" disabled={!canChange} placeholder={t('access.noLimit')} value={values[item.name]} onChange={(event) => setValues({ ...values, [item.name]: event.target.value })} />}
            </FormField>
          ))}
        </FieldGrid>
        {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
        {canChange ? <Button type="submit" variant="outline" className="self-start" disabled={busy}>{t('access.save')}</Button> : null}
      </form>
    </LayerCard>
  )
}

function AddMember({ team, members, onClose, onSaved }: { team: TeamItem; members: TeamMemberItem[]; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [people, setPeople] = useState<Person[] | null>(null)
  const [email, setEmail] = useState('')
  const [role, setRole] = useState('member')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    getPeople().then(
      (found) => {
        const rest = found.people.filter((person) => !members.some((member) => member.userId === person.id))
        setPeople(rest)
        setEmail(rest[0]?.email ?? '')
      },
      (cause) => setError(apiError(cause)),
    )
  }, [members, apiError])

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    try {
      await addTeamMember(team.id, email, role)
      toast.success(t('teams.memberAdded'))
      onClose()
      await onSaved()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader><DialogTitle>{t('teams.inviteMember')}</DialogTitle><DialogDescription>{t('access.addMemberHint')}</DialogDescription></DialogHeader>
      {people?.length ? (
        <>
          <FormField label={t('access.person')}>{(field) => <FormSelect id={field.id} value={email} onValueChange={setEmail} options={people.map((person) => ({ value: person.email, label: `${person.name} (${person.email})` }))} />}</FormField>
          <FormField label={t('teams.memberRole')} help={t('access.teamRoleHint')}>{(field) => <FormSelect id={field.id} value={role} onValueChange={setRole} options={[{ value: 'member', label: t('access.role.member') }, { value: 'admin', label: t('access.role.admin') }]} />}</FormField>
        </>
      ) : people ? <p className="text-sm">{t('access.everyoneIn')} <Link to="/access" className="font-medium underline">{t('access.invite')}</Link></p> : null}
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        {people?.length ? <Button type="submit" disabled={busy}>{t('teams.inviteMember')}</Button> : null}
      </DialogFooter>
    </form>
  )
}
