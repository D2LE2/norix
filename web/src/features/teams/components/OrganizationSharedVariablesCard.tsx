import { useCallback, useEffect, useState } from 'react'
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
import { ENV_MASK } from '../../projects/components/EnvVarsEditor'
import { sessionStore } from '../../auth/services/session'
import {
  deleteOrganizationSharedVariable,
  listOrganizationSharedVariables,
  upsertOrganizationSharedVariable,
  type SharedVariableItem,
} from '../services/teams-api'

function canMutateOrgSettings() {
  const role = sessionStore.getUser()?.role
  return role === 1 || role === 2
}

export function OrganizationSharedVariablesCard() {
  const { t } = useLocale()
  const mutator = canMutateOrgSettings()
  const [entries, setEntries] = useState<SharedVariableItem[]>([])
  const [loading, setLoading] = useState(true)
  const [deleteKey, setDeleteKey] = useState('')
  const [busy, setBusy] = useState('')
  const [form, setForm] = useState({ key: '', value: '', isSecret: true })

  const refresh = useCallback(async () => {
    try {
      const items = await listOrganizationSharedVariables()
      setEntries(items)
    } catch (cause) {
      toast.error(cause instanceof Error ? cause.message : t('teams.sharedVars.loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void refresh()
  }, [refresh])

  async function onSave() {
    const key = form.key.trim()
    const value = form.value
    if (!key) return
    if (!value.trim() && !entries.some((e) => e.key === key && form.isSecret)) {
      toast.error(t('teams.sharedVars.valueRequired'))
      return
    }
    const submitValue = value.trim() ? value : ENV_MASK
    setBusy('save')
    try {
      await upsertOrganizationSharedVariable(key, submitValue, form.isSecret)
      toast.success(t('teams.sharedVars.saved'))
      setForm({ key: '', value: '', isSecret: true })
      await refresh()
    } catch (cause) {
      toast.error(cause instanceof Error ? cause.message : t('teams.sharedVars.saveFailed'))
    } finally {
      setBusy('')
    }
  }


  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('teams.section.sharedVars')}</CardTitle>
        <CardDescription>{t('teams.sharedVars.desc')}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {loading ? (
          <div className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2Icon className="size-4 animate-spin" />
            {t('common.loading')}
          </div>
        ) : entries.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('teams.sharedVars.empty')}</p>
        ) : (
          <SharedVariablesTable
            entries={entries}
            mutator={mutator}
            busy={busy}
            onDelete={setDeleteKey}
          />
        )}

        {mutator ? (
          <FieldGroup className="gap-3 border-t pt-4">
            <Field>
              <FieldLabel htmlFor="org-var-key">{t('teams.sharedVars.key')}</FieldLabel>
              <Input
                id="org-var-key"
                value={form.key}
                onChange={(e) => setForm((prev) => ({ ...prev, key: e.target.value }))}
                placeholder="LOG_LEVEL"
                className="font-mono"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="org-var-value">{t('teams.sharedVars.value')}</FieldLabel>
              <Input
                id="org-var-value"
                type={form.isSecret ? 'password' : 'text'}
                value={form.value}
                onChange={(e) => setForm((prev) => ({ ...prev, value: e.target.value }))}
                placeholder={form.isSecret ? t('teams.sharedVars.secretPlaceholder') : 'info'}
                className="font-mono"
              />
            </Field>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={form.isSecret}
                onChange={(e) => setForm((prev) => ({ ...prev, isSecret: e.target.checked }))}
              />
              <span>{t('teams.sharedVars.isSecret')}</span>
            </label>
            <p className="text-xs text-muted-foreground -mt-2">{t('teams.sharedVars.secretHint')}</p>
            <Button
              type="button"
              size="sm"
              className="w-fit"
              disabled={busy === 'save' || !form.key.trim()}
              onClick={() => void onSave()}
            >
              {busy === 'save' ? '…' : t('teams.sharedVars.save')}
            </Button>
          </FieldGroup>
        ) : (
          <p className="text-sm text-muted-foreground border-t pt-4">{t('teams.sharedVars.readOnly')}</p>
        )}
      </CardContent>
      <ConfirmDestructiveDialog
        open={!!deleteKey}
        onOpenChange={(open) => { if (!open) setDeleteKey('') }}
        title={t('destroy.variableTitle')}
        description={t('destroy.variableBody', { name: deleteKey })}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteOrganizationSharedVariable(deleteKey)}
        success={t('teams.sharedVars.deleted')}
        onDone={refresh}
      />
    </Card>
  )
}

function SharedVariablesTable({
  entries,
  mutator,
  busy,
  onDelete,
}: {
  entries: SharedVariableItem[]
  mutator: boolean
  busy: string
  onDelete: (key: string) => void
}) {
  const { t } = useLocale()

  return (
    <div className="overflow-x-auto rounded-lg border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('teams.sharedVars.key')}</TableHead>
            <TableHead>{t('teams.sharedVars.value')}</TableHead>
            <TableHead>{t('teams.sharedVars.type')}</TableHead>
            {mutator ? <TableHead className="w-[80px]" /> : null}
          </TableRow>
        </TableHeader>
        <TableBody>
          {entries.map((entry) => (
            <TableRow key={entry.key}>
              <TableCell className="font-mono text-sm">{entry.key}</TableCell>
              <TableCell className="font-mono text-sm">{entry.value || '—'}</TableCell>
              <TableCell>
                <Badge variant={entry.isSecret ? 'secondary' : 'outline'}>
                  {entry.isSecret ? t('teams.sharedVars.badgeSecret') : t('teams.sharedVars.badgeConfig')}
                </Badge>
              </TableCell>
              {mutator ? (
                <TableCell>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    disabled={busy === entry.key}
                    aria-label={t('teams.sharedVars.delete')}
                    onClick={() => onDelete(entry.key)}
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
  )
}