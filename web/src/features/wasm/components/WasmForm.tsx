import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { ProjectField } from '../../../shared/ui/ProjectField'
import { createWasmFunction } from '../services/wasm-api'

export function WasmForm({ projects, onClose, onDone }: { projects: Project[]; onClose: () => void; onDone: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [name, setName] = useState('')
  const [address, setAddress] = useState('')
  const [projectId, setProjectId] = useState(projects[0].id)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await createWasmFunction({ projectId, name: name.trim(), imageRef: address.trim() })
      toast.success(t('wasm.created'))
      onClose()
      void onDone()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex min-w-0 flex-col gap-5" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('wasm.create')}</DialogTitle>
        <DialogDescription>{t('wasm.formHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('ui.name')}>
        {(field) => <Input {...field} required autoFocus autoComplete="off" maxLength={60} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <ProjectField projects={projects} value={projectId} onChange={setProjectId} disabled={busy} />
      <FormField label={t('wasm.file')} help={t('wasm.fileHelp')}>
        {(field) => <Input {...field} required autoComplete="off" spellCheck={false} placeholder="https://example.com/api.wasm" className="font-mono" disabled={busy} value={address} onChange={(event) => setAddress(event.target.value)} />}
      </FormField>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || !name.trim() || !address.trim()}>{t('wasm.create')}</Button>
      </DialogFooter>
    </form>
  )
}
