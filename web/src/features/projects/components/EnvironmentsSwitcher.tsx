import { useState, type FormEvent } from 'react'
import { Plus, Trash2 } from 'lucide-react'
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
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import type { Environment } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { createEnvironment, deleteEnvironment } from '../services/projects-api'

type Props = {
  projectId: string
  environments: Environment[]
  selectedId: string
  onChange: (id: string) => void
  onRefresh: () => Promise<void>
}

export function EnvironmentsSwitcher({ projectId, environments, selectedId, onChange, onRefresh }: Props) {
  const { t, apiError } = useLocale()
  const [addOpen, setAddOpen] = useState(false)
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<Environment | null>(null)

  async function onAdd(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const created = await createEnvironment({ projectId, name })
      setAddOpen(false)
      setName('')
      await onRefresh()
      onChange(created.id)
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('projectEnvironments.createFailed'))
    } finally {
      setBusy(false)
    }
  }

  async function onDeleteConfirm() {
    if (!deleteTarget) return
    setBusy(true)
    setError('')
    try {
      await deleteEnvironment(deleteTarget.id)
      setDeleteTarget(null)
      await onRefresh()
      if (selectedId === deleteTarget.id) {
        const fallback = environments.find((e) => e.slug === 'production') ?? environments[0]
        if (fallback && fallback.id !== deleteTarget.id) onChange(fallback.id)
      }
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('projectEnvironments.deleteFailed'))
    } finally {
      setBusy(false)
    }
  }

  if (environments.length === 0) return null

  const selected = environments.find((e) => e.id === selectedId)

  return (
  <>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <Tabs value={selectedId} onValueChange={onChange} className="w-full sm:w-auto">
          <TabsList className="flex h-auto flex-wrap justify-start gap-1">
            {environments.map((env) => (
              <TabsTrigger key={env.id} value={env.id} className="gap-1">
                {env.name}
                <span className="text-muted-foreground text-xs font-normal">({env.slug})</span>
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <div className="flex items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => setAddOpen(true)}>
            <Plus className="size-4" aria-hidden />
            {t('projectEnvironments.add')}
          </Button>
          {selected && selected.slug !== 'production' && (
            <Button type="button" variant="ghost" size="sm" onClick={() => setDeleteTarget(selected)} disabled={busy}>
              <Trash2 className="size-4" aria-hidden />
              {t('projectEnvironments.delete')}
            </Button>
          )}
        </div>
      </div>
      {error ? <p className="text-destructive text-sm">{error}</p> : null}

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent>
          <form onSubmit={onAdd}>
            <DialogHeader>
              <DialogTitle>{t('projectEnvironments.addTitle')}</DialogTitle>
              <DialogDescription>{t('projectEnvironments.addDesc')}</DialogDescription>
            </DialogHeader>
            <FieldGroup className="py-4">
              <Field>
                <FieldLabel htmlFor="env-name">{t('projectEnvironments.name')}</FieldLabel>
                <Input id="env-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Staging" required />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="submit" disabled={busy || !name.trim()}>
                {t('projectEnvironments.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={!!deleteTarget} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('projectEnvironments.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('projectEnvironments.deleteBody', { name: deleteTarget?.name ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void onDeleteConfirm()} disabled={busy}>
              {t('projectEnvironments.deleteConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
  </>
  )
}