import { useCallback, useEffect, useMemo, useState } from 'react'
import { Loader2Icon, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { ENV_MASK } from './EnvVarsEditor'
import { sessionStore } from '../../auth/services/session'
import {
  deleteEnvironmentSharedVariable,
  deleteProjectSharedVariable,
  listEnvironmentSharedVariables,
  listProjectSharedVariables,
  upsertEnvironmentSharedVariable,
  upsertProjectSharedVariable,
  type ScopedVariableItem,
} from '../services/projects-api'

type ScopeConfig = {
  title: string
  description: string
  readOnly: string
  /** Visual scope chip: project vs environment (#256). */
  scopeBadge: string
  list: () => Promise<ScopedVariableItem[]>
  upsert: (key: string, value: string, isSecret: boolean) => Promise<void>
  remove: (key: string) => Promise<void>
}

function canMutateOrgSettings() {
  const role = sessionStore.getUser()?.role
  return role === 1 || role === 2
}

function SharedVariablesScopeCard({ config, disabled }: { config: ScopeConfig; disabled?: boolean }) {
  const { t } = useLocale()
  const mutator = canMutateOrgSettings() && !disabled
  const [entries, setEntries] = useState<ScopedVariableItem[]>([])
  const [loading, setLoading] = useState(true)
  const [deleteKey, setDeleteKey] = useState('')
  const [busy, setBusy] = useState('')
  const [form, setForm] = useState({ key: '', value: '', isSecret: true })
  const formId = config.title.replace(/\s+/g, '-')

  const refresh = useCallback(async () => {
    if (disabled) {
      setEntries([])
      setLoading(false)
      return
    }
    try {
      const items = await config.list()
      setEntries(items)
    } catch (cause) {
      toast.error(cause instanceof Error ? cause.message : t('projectDetail.sharedVars.loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [config, disabled, t])

  useEffect(() => {
    setLoading(true)
    void refresh()
  }, [refresh])

  async function onSave() {
    const key = form.key.trim()
    const value = form.value
    if (!key) return
    if (!value.trim() && !entries.some((e) => e.key === key && form.isSecret)) {
      toast.error(t('projectDetail.sharedVars.valueRequired'))
      return
    }
    const submitValue = value.trim() ? value : ENV_MASK
    setBusy('save')
    try {
      await config.upsert(key, submitValue, form.isSecret)
      toast.success(t('projectDetail.sharedVars.saved'))
      setForm({ key: '', value: '', isSecret: true })
      await refresh()
    } catch (cause) {
      toast.error(cause instanceof Error ? cause.message : t('projectDetail.sharedVars.saveFailed'))
    } finally {
      setBusy('')
    }
  }


  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center gap-2">
          <CardTitle>{config.title}</CardTitle>
          <Badge variant="outline">{config.scopeBadge}</Badge>
        </div>
        <CardDescription>{config.description}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {loading ? (
          <div className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2Icon className="size-4 animate-spin" />
            {t('common.loading')}
          </div>
        ) : entries.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('projectDetail.sharedVars.empty')}</p>
        ) : (
          <div className="overflow-x-auto rounded-lg border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('projectDetail.sharedVars.key')}</TableHead>
                  <TableHead>{t('projectDetail.sharedVars.value')}</TableHead>
                  <TableHead>{t('projectDetail.sharedVars.type')}</TableHead>
                  {mutator ? <TableHead className="w-[80px]" /> : null}
                </TableRow>
              </TableHeader>
              <TableBody>
                {entries.map((entry) => (
                  <TableRow key={entry.key}>
                    <TableCell className="font-mono text-sm">{entry.key}</TableCell>
                    <TableCell className="font-mono text-sm">{entry.value || '—'}</TableCell>
                    <TableCell className="space-x-1">
                      <Badge variant="outline">{config.scopeBadge}</Badge>
                      <Badge variant={entry.isSecret ? 'secondary' : 'outline'}>
                        {entry.isSecret
                          ? t('projectDetail.sharedVars.badgeSecret')
                          : t('projectDetail.sharedVars.badgeConfig')}
                      </Badge>
                    </TableCell>
                    {mutator ? (
                      <TableCell>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          disabled={busy === entry.key}
                          aria-label={t('projectDetail.sharedVars.delete')}
                          onClick={() => setDeleteKey(entry.key)}
                        >
                          <Trash2 className="size-4" />
                        </Button>
                      </TableCell>
                    ) : null}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}

        {mutator ? (
          <FieldGroup className="gap-3 border-t pt-4">
            <Field>
              <FieldLabel htmlFor={`${formId}-key`}>{t('projectDetail.sharedVars.key')}</FieldLabel>
              <Input
                id={`${formId}-key`}
                value={form.key}
                onChange={(e) => setForm((prev) => ({ ...prev, key: e.target.value }))}
                placeholder="LOG_LEVEL"
                className="font-mono"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${formId}-value`}>{t('projectDetail.sharedVars.value')}</FieldLabel>
              <Input
                id={`${formId}-value`}
                type={form.isSecret ? 'password' : 'text'}
                value={form.value}
                onChange={(e) => setForm((prev) => ({ ...prev, value: e.target.value }))}
                placeholder={
                  form.isSecret ? t('projectDetail.sharedVars.secretPlaceholder') : 'info'
                }
                className="font-mono"
              />
            </Field>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={form.isSecret}
                onChange={(e) => setForm((prev) => ({ ...prev, isSecret: e.target.checked }))}
              />
              <span>{t('projectDetail.sharedVars.isSecret')}</span>
            </label>
            <p className="text-xs text-muted-foreground -mt-2">{t('projectDetail.sharedVars.secretHint')}</p>
            <Button
              type="button"
              size="sm"
              className="w-fit"
              disabled={busy === 'save' || !form.key.trim()}
              onClick={() => void onSave()}
            >
              {busy === 'save' ? '…' : t('projectDetail.sharedVars.save')}
            </Button>
          </FieldGroup>
        ) : disabled ? (
          <p className="text-sm text-muted-foreground border-t pt-4">
            {t('projectDetail.sharedVars.pickEnvironment')}
          </p>
        ) : (
          <p className="text-sm text-muted-foreground border-t pt-4">{config.readOnly}</p>
        )}
      </CardContent>
      <ConfirmDestructiveDialog
        open={!!deleteKey}
        onOpenChange={(open) => { if (!open) setDeleteKey('') }}
        title={t('destroy.variableTitle')}
        description={t('destroy.variableBody', { name: deleteKey })}
        actionLabel={t('common.delete')}
        onConfirm={() => config.remove(deleteKey)}
        success={t('projectDetail.sharedVars.deleted')}
        onDone={refresh}
      />
    </Card>
  )
}

type Props = {
  projectId: string
  environmentId: string
  environmentName: string
}

export function ProjectSharedVariablesPanel({ projectId, environmentId, environmentName }: Props) {
  const { t } = useLocale()

  const projectScope: ScopeConfig = useMemo(
    () => ({
      title: t('projectDetail.sharedVars.projectTitle'),
      description: t('projectDetail.sharedVars.projectDesc'),
      readOnly: t('projectDetail.sharedVars.readOnly'),
      scopeBadge: t('projectDetail.sharedVars.scopeProject'),
      list: () => listProjectSharedVariables(projectId),
      upsert: (key, value, isSecret) => upsertProjectSharedVariable(projectId, key, value, isSecret),
      remove: (key) => deleteProjectSharedVariable(projectId, key),
    }),
    [projectId, t],
  )

  const envScope: ScopeConfig = useMemo(
    () => ({
      title: environmentName
        ? t('projectDetail.sharedVars.environmentTitleNamed', { name: environmentName })
        : t('projectDetail.sharedVars.environmentTitle'),
      description: environmentName
        ? t('projectDetail.sharedVars.environmentDescNamed', { name: environmentName })
        : t('projectDetail.sharedVars.environmentDesc'),
      readOnly: t('projectDetail.sharedVars.readOnly'),
      scopeBadge: t('projectDetail.sharedVars.scopeEnvironment'),
      list: () => listEnvironmentSharedVariables(projectId, environmentId),
      upsert: (key, value, isSecret) =>
        upsertEnvironmentSharedVariable(projectId, environmentId, key, value, isSecret),
      remove: (key) => deleteEnvironmentSharedVariable(projectId, environmentId, key),
    }),
    [environmentId, environmentName, projectId, t],
  )

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted-foreground">{t('projectDetail.sharedVars.hierarchyHint')}</p>
      <SharedVariablesScopeCard config={projectScope} />
      <SharedVariablesScopeCard config={envScope} disabled={!environmentId} />
    </div>
  )
}