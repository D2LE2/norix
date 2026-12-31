import '../../shared/i18n/outside'
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { Copy } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Role } from '../../gen/v1/auth_pb'
import type { Workload, WorkloadIdentity } from '../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../shared/ui/Form'
import { LayerCard } from '../../shared/ui/LayerCard'
import { StatusBadge } from '../../shared/ui/StatusBadge'
import { sessionStore } from '../auth/services/session'
import { Options } from '../outside/components/parts'
import type { AppPatch } from '../projects/services/app-page-api'
import { AWS_VARIABLES, audienceOf, awsPolicy, cloudOf, CLOUDS, googleFile, googlePrincipal, TOKEN_FILE, validAudience, validProvider, validRole, vaultCommands, type Cloud } from './clouds'
import { getIdentity, setIdentity } from './identity-api'

type Props = { app: Workload; canDeploy: boolean; save: (patch: AppPatch, deploy: boolean) => Promise<void> }

/** The app says who it is to a cloud, instead of keeping a key (#491). */
export function IdentityCard({ app, canDeploy, save }: Props) {
  const { t, apiError } = useLocale()
  const [identity, setFound] = useState<WorkloadIdentity | null>(null)
  const [error, setError] = useState('')
  const [open, setOpen] = useState(false)
  const [stopping, setStopping] = useState(false)
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const load = useCallback(async () => {
    try {
      setFound((await getIdentity(app.id)) ?? null)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [app.id, apiError])
  useEffect(() => {
    const first = window.setTimeout(() => void load())
    return () => window.clearTimeout(first)
  }, [load])

  const noAddress = error === t('error.secrets.publicUrl')
  const cloud = identity?.audience ? cloudOf(identity.audience) : null
  const place = cloud === 'other' ? identity?.audience : cloud ? t(`identity.${cloud}` as MessageKey) : ''
  const awsVariables = cloud === 'aws' && AWS_VARIABLES.every((name) => name in app.envVars)

  return (
    <LayerCard title={t('identity.title')}>
      {cloud ? <p className="mb-2 [overflow-wrap:anywhere]"><StatusBadge tone="ok" label={t('identity.onFor', { place: place ?? '' })} /></p> : null}
      <p className="max-w-[70ch] text-sm text-fg-dim">{cloud ? t('identity.on', { name: app.name }) : t('identity.off')}</p>
      {noAddress ? (
        <p className="mt-4 max-w-[70ch] text-sm"><strong className="block font-[650]">{t('identity.needsAddress')}</strong><span className="text-fg-dim">{t('identity.needsAddressHint')}</span></p>
      ) : error ? <p role="alert" className="mt-4 text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      {canChange && identity ? (
        <div className="mt-4 flex flex-wrap gap-2">
          <Button type="button" variant="outline" onClick={() => setOpen(true)}>{t(cloud ? 'identity.change' : 'identity.activate')}</Button>
          {cloud ? <Button type="button" variant="outline" onClick={() => setStopping(true)}>{t('identity.deactivate')}</Button> : null}
        </div>
      ) : null}
      {identity ? (
        <Dialog open={open} onOpenChange={setOpen}>
          <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
            {open ? <IdentityForm app={app} identity={identity} first={cloud ?? 'aws'} canDeploy={canDeploy} save={save} onClose={() => setOpen(false)} onDone={() => { setOpen(false); void load() }} /> : null}
          </DialogContent>
        </Dialog>
      ) : null}
      <ConfirmDestructiveDialog
        open={stopping}
        onOpenChange={setStopping}
        title={t('identity.deactivateTitle', { name: app.name })}
        description={`${t('identity.deactivateBody')}${awsVariables ? ` ${t('identity.deactivateAws')}` : ''}`}
        actionLabel={t('identity.deactivate')}
        onConfirm={() => setIdentity(app.id, '')}
        success={t('identity.deactivated')}
        onDone={async () => {
          if (awsVariables) await save({ envVars: Object.fromEntries(Object.entries(app.envVars).filter(([name]) => !(AWS_VARIABLES as readonly string[]).includes(name))) }, false)
          await load()
        }}
      />
    </LayerCard>
  )
}

function IdentityForm({ app, identity, first, canDeploy, save, onClose, onDone }: Props & { identity: WorkloadIdentity; first: Cloud; onClose: () => void; onDone: () => void }) {
  const { t, apiError } = useLocale()
  const [cloud, setCloud] = useState<Cloud>(first)
  const [answers, setAnswers] = useState<Record<Cloud, string>>({
    aws: '', vault: '', other: first === 'other' ? identity.audience : '', google: first === 'google' ? identity.audience.replace('//iam.googleapis.com/', '') : '',
  })
  const [wrong, setWrong] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const answer = answers[cloud].trim()

  async function submit(event: FormEvent) {
    event.preventDefault()
    const problem: MessageKey | '' = cloud === 'aws' && !validRole(answer) ? 'identity.roleWrong' : cloud === 'google' && !validProvider(answer) ? 'identity.providerWrong' : cloud === 'other' && !validAudience(answer) ? 'identity.audienceWrong' : ''
    setWrong(problem ? t(problem) : '')
    if (problem) return
    setBusy(true)
    setError('')
    try {
      await setIdentity(app.id, audienceOf(cloud, answer))
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
      return
    }
    await save(cloud === 'aws' ? { envVars: { ...app.envVars, AWS_ROLE_ARN: answer, AWS_WEB_IDENTITY_TOKEN_FILE: TOKEN_FILE } } : {}, canDeploy)
    onDone()
  }

  const field = (label: MessageKey, example: string) => (
    <FormField label={t(label)} error={wrong}>
      {(props) => <Input {...props} className="font-mono" autoComplete="off" spellCheck={false} placeholder={example} disabled={busy} value={answers[cloud]} onChange={(event) => setAnswers({ ...answers, [cloud]: event.target.value })} />}
    </FormField>
  )
  const steps: Record<Cloud, ReactNode[]> = {
    aws: [
      <Text key="1" text={t('identity.step.awsProvider')} copy={identity.issuer} />,
      <Text key="2" text={t('identity.step.awsRole', { name: app.name })} copy={awsPolicy(identity)} />,
      <Text key="3" text={t('identity.step.awsPaste')}>{field('identity.role', 'arn:aws:iam::123456789012:role/web')}<p className="text-sm text-fg-dim">{t('identity.awsVariables')}</p></Text>,
    ],
    google: [
      <Text key="1" text={t('identity.step.googleProvider')} copy={identity.issuer} />,
      <Text key="2" text={t('identity.step.googleSubject')} copy="assertion.app_id" />,
      <Text key="3" text={t('identity.step.googlePaste')}>{field('identity.provider', 'projects/123/locations/global/workloadIdentityPools/norix/providers/norix')}{validProvider(answer) ? null : <p className="text-sm text-fg-dim">{t('identity.step.googleLater')}</p>}</Text>,
      ...(validProvider(answer) ? [
        <Text key="4" text={t('identity.step.googleAllow')} copy={googlePrincipal(answer, app.id)} />,
        <Text key="5" text={t('identity.step.googleFile')} copy={googleFile(answer)} />,
      ] : []),
    ],
    vault: [
      <Text key="1" text={t('identity.step.vault', { name: app.name })} copy={vaultCommands(identity, app.name)}><p className="text-sm text-fg-dim">{t('identity.step.vaultPolicy')}</p></Text>,
      <Text key="2" text={t('identity.step.token')} copy={TOKEN_FILE} />,
    ],
    other: [
      <Text key="1" text={t('identity.step.otherIssuer')} copy={identity.issuer} />,
      <Text key="2" text={t('identity.step.otherSubject')} copy={identity.subject} />,
      <Text key="3" text={t('identity.step.otherAudience')}>{field('identity.audience', 'https://api.example.com')}</Text>,
      <Text key="4" text={t('identity.step.token')} copy={TOKEN_FILE} />,
    ],
  }

  return (
    <form className="flex min-w-0 flex-col gap-6" noValidate onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('identity.title')}</DialogTitle>
      </DialogHeader>
      <Options name="cloud" title={t('identity.where', { name: app.name })} value={cloud} onChange={(value) => { setCloud(value as Cloud); setWrong('') }} disabled={busy} options={CLOUDS.map((item) => ({ value: item, label: t(`identity.${item}` as MessageKey) }))} />
      <ol className="flex min-w-0 list-decimal flex-col gap-6 pl-6 text-sm marker:font-[650]">{steps[cloud]}</ol>
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t(canDeploy ? 'identity.go' : 'identity.goOnly')}</Button>
      </DialogFooter>
    </form>
  )
}

/** One step, with what has to be copied. */
function Text({ text, copy, children }: { text: string; copy?: string; children?: ReactNode }) {
  const { t } = useLocale()
  return (
    <li className="min-w-0 pl-1">
      <div className="flex min-w-0 flex-col gap-3">
        <p>{text}</p>
        {copy ? (
          <div className="flex min-w-0 flex-col items-start gap-2">
            <pre className="nx-mono w-full rounded-lg bg-[var(--nx-sunk)] px-4 py-3 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">{copy}</pre>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                // Without HTTPS a browser has no clipboard; the text is on the screen.
                if (!navigator.clipboard) return void toast.error(t('nodes.new.copyFailed'))
                navigator.clipboard.writeText(copy).then(() => toast.success(t('common.copied')), () => toast.error(t('nodes.new.copyFailed')))
              }}
            >
              <Copy data-icon="inline-start" aria-hidden />{t('ui.copy')}
            </Button>
          </div>
        ) : null}
        {children}
      </div>
    </li>
  )
}
