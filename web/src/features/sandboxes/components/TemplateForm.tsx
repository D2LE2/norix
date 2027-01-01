import { useState, type FormEvent } from 'react'
import { DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import type { SandboxTemplate } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { ProjectField } from '../../../shared/ui/ProjectField'
import { TEMPLATES } from '../lib/sandbox'
import { baseName, groupTemplates, IMAGE } from '../lib/saved'
import { buildTemplate } from '../services/sandboxes-api'
import { Choice, FormEnd, useOutside, useSend } from './SandboxCopies'

const EXAMPLES = { name: 'tools', image: 'python:3.13-slim', steps: 'pip install pandas\nmkdir /root/work', start: 'python -m http.server 8000' }
const MEMORY = [256, 512, 1024, 2048, 4096]
const DISK = [1024, 5120, 10240, 20480]
/** The value of a template that was made with the CLI can be another one. */
const withOwn = (list: number[], own: number) => [...new Set([...list, own])].sort((a, b) => a - b)
const gb = (mb: number) => (mb % 1024 ? `${mb} MB` : `${mb / 1024} GB`)

/** A new template, or the next version of `from`. */
export function TemplateForm({ projects, templates, from, onClose, onDone }: { projects: Project[]; templates: SandboxTemplate[]; from?: SandboxTemplate; onClose: () => void; onDone: (projectId: string, name: string) => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const place = useOutside()
  const [projectId, setProjectId] = useState(from?.projectId ?? projects[0].id)
  const [name, setName] = useState(from?.name ?? '')
  const [base, setBase] = useState(from?.base.startsWith(IMAGE) ? IMAGE : from?.base ?? 'python')
  const [image, setImage] = useState(from?.base.startsWith(IMAGE) ? from.base.slice(IMAGE.length) : '')
  const [steps, setSteps] = useState(from?.steps.join('\n') ?? '')
  const [memory, setMemory] = useState(from?.memoryMb || 512)
  const [disk, setDisk] = useState(from?.diskMb || 5120)
  const [start, setStart] = useState(from?.startCommand ?? '')
  const [outside, setOutside] = useState(from?.outside ?? false)
  const own = groupTemplates(templates).filter((item) => item.usable && item.newest.projectId === projectId && item.newest.name !== name).map((item) => item.newest.name)
  const bases = [...TEMPLATES.map((item) => ({ value: item.value as string, label: t(item.label) })), ...own.map((value) => ({ value, label: value })), { value: IMAGE, label: t('template.image') }]
  // One that was removed later, or with its version.
  if (!bases.some((item) => item.value === base)) bases.push({ value: base, label: baseName(t, base) })

  function submit(event: FormEvent) {
    event.preventDefault()
    void send(async () => {
      await buildTemplate({
        projectId, name: name.trim(), base: base === IMAGE ? IMAGE + image.trim() : base, steps: steps.split('\n').map((step) => step.trim()).filter(Boolean), memoryMb: memory, diskMb: disk, cpu: from?.cpu,
        startCommand: start.trim(), readyCommand: start.trim() && from?.readyCommand ? from.readyCommand : '', isolation: start.trim() ? 'require-microvm' : '', outside: outside && !!place, env: from?.env,
      })
      onDone(projectId, name.trim())
    })
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{from ? t('template.changeTitle', { name: from.name }) : t('template.new')}</DialogTitle>
        <DialogDescription>{t(from ? 'template.changeHint' : 'saved.templatesHint')}</DialogDescription>
      </DialogHeader>
      {from ? null : (
        <>
          <FormField label={t('template.name')} help={t('saved.nameHelp')}>
            {(field) => <Input {...field} required autoComplete="off" autoCapitalize="none" spellCheck={false} maxLength={63} placeholder={EXAMPLES.name} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
          </FormField>
          <ProjectField projects={projects} value={projectId} onChange={(next) => { setProjectId(next); setBase('python') }} disabled={busy} />
        </>
      )}
      <FormField label={t('sandboxes.starts')}>
        {(field) => <FormSelect id={field.id} className="w-full" value={base} onValueChange={setBase} disabled={busy} options={bases} />}
      </FormField>
      {base === IMAGE ? (
        <FormField label={t('template.imageName')}>
          {(field) => <Input {...field} required autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" placeholder={EXAMPLES.image} disabled={busy} value={image} onChange={(event) => setImage(event.target.value)} />}
        </FormField>
      ) : null}
      <FormField label={t('template.steps')} help={t('template.stepsHelp')}>
        {(field) => <Textarea {...field} rows={4} autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" placeholder={EXAMPLES.steps} disabled={busy} value={steps} onChange={(event) => setSteps(event.target.value)} />}
      </FormField>
      <p className="text-sm text-warn-text">{t('template.noKeys')}</p>
      <details>
        <summary className="cursor-pointer text-sm font-[650]">{t('sandboxes.more')}</summary>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <FormField label={t('sandboxes.memory')}>
            {(field) => <FormSelect id={field.id} className="w-full" value={String(memory)} onValueChange={(value) => setMemory(Number(value))} disabled={busy} options={withOwn(MEMORY, memory).map((mb) => ({ value: String(mb), label: `${mb} MB` }))} />}
          </FormField>
          <FormField label={t('sandboxes.disk')}>
            {(field) => <FormSelect id={field.id} className="w-full" value={String(disk)} onValueChange={(value) => setDisk(Number(value))} disabled={busy} options={withOwn(DISK, disk).map((mb) => ({ value: String(mb), label: gb(mb) }))} />}
          </FormField>
          <FormField label={t('template.start')} help={t('template.startHelp')} span>
            {(field) => <Input {...field} autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" placeholder={EXAMPLES.start} disabled={busy} value={start} onChange={(event) => setStart(event.target.value)} />}
          </FormField>
          {place ? <div className="md:col-span-full"><Choice label={t('template.outside', { place })} checked={outside} onChange={setOutside} disabled={busy} /></div> : null}
        </div>
      </details>
      <FormEnd busy={busy} error={error} wait={t('template.sending')} action={t('template.prepare')} onClose={onClose} disabled={!name.trim() || (base === IMAGE && !image.trim())} />
    </form>
  )
}
