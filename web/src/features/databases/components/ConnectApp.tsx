import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { ManagedDatabaseEngine, type ManagedDatabase } from '../../../gen/v1/database_pb'
import type { Workload } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { isRemoving } from '../../projects/lib/removal'
import { deployApp, patchApp } from '../../projects/services/app-page-api'
import { listEnvironments, listWorkloads } from '../../projects/services/projects-api'
import { revealManagedDatabaseUri } from '../services/databases-api'

/** Saves the address and the password of a database in a variable of an app, and deploys the app (#303). */
export function ConnectApp({ database, nodeName, open, onOpenChange }: { database: ManagedDatabase; nodeName: string; open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>{open ? <ConnectForm database={database} nodeName={nodeName} onClose={() => onOpenChange(false)} /> : null}</DialogContent>
    </Dialog>
  )
}

function ConnectForm({ database, nodeName, onClose }: { database: ManagedDatabase; nodeName: string; onClose: () => void }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [apps, setApps] = useState<Workload[] | null>(null)
  const [appId, setAppId] = useState('')
  const [name, setName] = useState(database.engine === ManagedDatabaseEngine.REDIS ? 'REDIS_URL' : 'DATABASE_URL')
  const [wrong, setWrong] = useState('')
  const [busy, setBusy] = useState(false)
  const { projectId, nodeId, environmentId } = database

  useEffect(() => {
    let left = false
    Promise.all([listWorkloads(projectId), listEnvironments(projectId)]).then(
      ([items, environments]) => {
        if (left) return
        // Only the apps in the network of the database: its environment, or the ones that share the project's (#616).
        const shared = environments.filter((item) => !item.isolated).map((item) => item.id)
        const reach = shared.includes(environmentId) ? shared : [environmentId]
        const all = items.filter((item) => !isRemoving(item.status) && reach.includes(item.environmentId))
        setApps(all)
        setAppId(all[0]?.id ?? '')
      },
      (cause) => {
        if (!left) setWrong(apiError(cause))
      },
    )
    return () => { left = true }
  }, [projectId, environmentId, apiError])

  const app = apps?.find((item) => item.id === appId)
  // Only the apps on the same node reach the database.
  const elsewhere = !!app && !!app.assignedNodeId && app.assignedNodeId !== nodeId
  const stuck = elsewhere && app.volumeMounts.length > 0
  const replaces = !!app && Object.hasOwn(app.envVars, name.trim())

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    if (!app || stuck) return
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name.trim())) {
      setWrong(t('databases.connect.badName'))
      return
    }
    setBusy(true)
    setWrong('')
    try {
      const uri = await revealManagedDatabaseUri(database.id)
      // The app may have changed since the window opened.
      const current = (await listWorkloads(projectId)).find((item) => item.id === app.id) ?? app
      const saved = await patchApp(current, { envVars: { ...current.envVars, [name.trim()]: uri }, preferredNodeId: nodeId })
      await deployApp(saved)
    } catch (cause) {
      setWrong(apiError(cause))
      setBusy(false)
      return
    }
    changes.emit()
    toast.success(t('databases.connect.done', { database: database.name, app: app.name }))
    navigate(`/projects/${projectId}/workloads/${app.id}`)
  }

  return (
    <form className="flex flex-col gap-6" noValidate onSubmit={(event) => void onSubmit(event)}>
      <DialogHeader>
        <DialogTitle>{t('databases.connect')}</DialogTitle>
        <DialogDescription>{t('databases.connect.hint')}</DialogDescription>
      </DialogHeader>
      {apps && !apps.length ? <p className="text-sm">{t('databases.connect.none')}</p> : null}
      {apps?.length ? (
        <>
          <FormField label={t('databases.connect.app')}>
            {(field) => <FormSelect id={field.id} className="w-full" value={appId} onValueChange={setAppId} options={apps.map((item) => ({ value: item.id, label: item.name }))} />}
          </FormField>
          <FormField label={t('databases.connect.variable')} help={t('databases.connect.variableHelp')}>
            {(field) => <Input {...field} autoComplete="off" spellCheck={false} value={name} onChange={(event) => setName(event.target.value)} />}
          </FormField>
          {stuck ? (
            <p role="alert" className="text-sm text-err">{t('databases.connect.stuck', { app: app.name, node: nodeName })}</p>
          ) : (
            <p className="text-sm text-fg-dim">
              {t(elsewhere ? 'databases.connect.moves' : 'databases.connect.deploys', { app: app?.name ?? '', node: nodeName })}
              {replaces ? ` ${t('databases.connect.replaces', { name: name.trim() })}` : ''}
            </p>
          )}
        </>
      ) : null}
      {wrong ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{wrong}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        {apps && !apps.length ? (
          <Button asChild><Link to={`/projects/${projectId}/new?env=${environmentId}`}>{t('nodes.new.publish')}</Link></Button>
        ) : (
          <Button type="submit" disabled={busy || !app || stuck}>{t('databases.connect.go')}</Button>
        )}
      </DialogFooter>
    </form>
  )
}
