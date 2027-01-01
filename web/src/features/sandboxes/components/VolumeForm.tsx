import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { SandboxVolume } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { ProjectField } from '../../../shared/ui/ProjectField'
import { createVolume } from '../services/sandboxes-api'
import { FormEnd, useSend } from './SandboxCopies'

const EXAMPLE = 'data'
const SIZES = [1, 5, 10, 20, 50]

/** A new volume, empty or with the files of `from`. */
export function VolumeForm({ projects, from, onClose, onDone }: { projects: Project[]; from?: SandboxVolume; onClose: () => void; onDone: () => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const [projectId, setProjectId] = useState(from?.projectId ?? projects[0].id)
  const [name, setName] = useState(from ? `${from.name}-2` : '')
  const [size, setSize] = useState('1')

  function submit(event: FormEvent) {
    event.preventDefault()
    void send(async () => {
      await createVolume({ projectId, name: name.trim(), ...(from ? { from: from.id } : { sizeMb: Number(size) * 1024 }) })
      toast.success(t('saved.volumeDone', { name: name.trim() }))
      onDone()
    })
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{from ? t('saved.duplicateNamed', { name: from.name }) : t('saved.newVolume')}</DialogTitle>
        <DialogDescription>{t(from ? 'saved.duplicateHint' : 'saved.newVolumeHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('ui.name')} help={t('saved.nameHelp')}>
        {(field) => <Input {...field} required autoComplete="off" autoCapitalize="none" spellCheck={false} maxLength={63} placeholder={EXAMPLE} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      {from ? null : (
        <>
          <ProjectField projects={projects} value={projectId} onChange={setProjectId} disabled={busy} />
          <FormField label={t('saved.size')} help={t('saved.sizeHelp')}>
            {(field) => <FormSelect id={field.id} className="w-full" value={size} onValueChange={setSize} disabled={busy} options={SIZES.map((gb) => ({ value: String(gb), label: `${gb} GB` }))} />}
          </FormField>
        </>
      )}
      <FormEnd busy={busy} error={error} wait={t('saved.volumeBusy')} action={t(from ? 'saved.duplicate' : 'saved.createVolume')} onClose={onClose} disabled={!name.trim()} />
    </form>
  )
}
