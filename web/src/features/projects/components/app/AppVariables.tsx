import { useEffect, useState, type FormEvent } from 'react'
import type { SecretStore } from '../../../../gen/v1/team_pb'
import { useLocale } from '../../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { listStores } from '../../../secrets/services/secrets-api'
import { AUTOSCALE_ENV_KEYS, stripAutoscaleKeys } from '../../lib/autoscale-env'
import { revealWorkloadEnv } from '../../services/projects-api'
import { ENV_MASK, EnvVarsEditor, envMapToRows, envRowsToMap } from '../EnvVarsEditor'
import { WorkloadSharedRefsPanel } from '../WorkloadSharedRefsPanel'
import { SaveButtons, wantsDeploy, type AppSectionProps } from './parts'

export function AppVariables({ app, busy, canDeploy, error, save }: AppSectionProps) {
  const { t } = useLocale()
  const [rows, setRows] = useState(() => envMapToRows(stripAutoscaleKeys(app.envVars)))
  const [shown, setShown] = useState(false)
  const [asking, setAsking] = useState(false)
  const [stores, setStores] = useState<SecretStore[]>([])
  useEffect(() => {
    // Without the list, a reference can still be written by hand.
    listStores().then((all) => setStores(all.filter((store) => !store.projectId || store.projectId === app.projectId)), () => undefined)
  }, [app.projectId])

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    // The settings of the automatic replicas are variables too, but they are changed in Settings.
    const settings = Object.fromEntries(Object.entries(app.envVars).filter(([key]) => (AUTOSCALE_ENV_KEYS as readonly string[]).includes(key)))
    void save({ envVars: { ...envRowsToMap(rows), ...settings } }, wantsDeploy(event.nativeEvent))
  }

  return (
    <>
      <LayerCard title={t('application.menu.envVars')} description={t('app.vars.hint')}>
        <form onSubmit={onSubmit}>
          <EnvVarsEditor idPrefix="edit-env" rows={rows} onChange={setRows} shown={shown} stores={stores} onReveal={shown || !Object.keys(app.envVars).length ? undefined : () => setAsking(true)} hint={t('appDetail.envHelp')} />
          <SaveButtons busy={busy} canDeploy={canDeploy} error={error} />
        </form>
      </LayerCard>
      <WorkloadSharedRefsPanel workloadId={app.id} />
      <ConfirmDestructiveDialog
        open={asking}
        onOpenChange={setAsking}
        title={t('appDetail.revealTitle')}
        description={t('appDetail.revealBody')}
        actionLabel={t('envVars.reveal')}
        onConfirm={async () => {
          const saved = stripAutoscaleKeys(await revealWorkloadEnv(app.id))
          // What the person already wrote stays.
          setRows((current) => current.map((row) => (row.value === ENV_MASK && row.key in saved ? { ...row, value: saved[row.key] } : row)))
          setShown(true)
        }}
        success={t('appDetail.revealed')}
      />
    </>
  )
}
