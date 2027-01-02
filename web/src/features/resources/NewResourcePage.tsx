import { type FormEvent, type ReactNode, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ArrowRight, Box, Boxes, CalendarClock, Database, GitBranch, LayoutTemplate, Loader2Icon, Search, type LucideIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { AppTemplate, Environment, Project } from '../../gen/v1/workload_pb'
import { useLocale } from '../../shared/i18n'
import { FormSelect } from '../../shared/ui/FormSelect'
import { PageHeader } from '../../shared/ui/PageHeader'
import { ErrorState } from '../../shared/ui/States'
import { createProject, listAppTemplates, listEnvironments, listProjects } from '../projects/services/projects-api'
import { CODE, DATABASES, detect, SERVICE_PREFIX, SERVICE_TEXT } from './catalog'
import { Steps } from './Steps'

const LAST_PROJECT = 'norix-last-project'
const ICONS: Record<string, LucideIcon> = { git: GitBranch, image: Box, compose: Boxes, job: CalendarClock }
type Show = 'databases' | 'services' | null

const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/**
 * Step 1 of creating: paste an address or choose (#321, #324, #325). It is the same page inside a project and
 * outside, where it also asks for the project. `?show=` leaves one group, for the pages of that group.
 */
export function NewResourcePage({ show: only }: { show?: Show }) {
  const { t, apiError } = useLocale()
  const { projectId: fixed = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const show = only ?? (params.get('show') as Show)
  const [projects, setProjects] = useState<Project[] | null>(null)
  const [templates, setTemplates] = useState<AppTemplate[]>([])
  const [environments, setEnvironments] = useState<Environment[]>([])
  const [chosen, setChosen] = useState('')
  const [projectName, setProjectName] = useState('')
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const projectId = fixed || chosen
  const wanted = params.get('env') ?? ''
  const environment =
    environments.find((item) => item.id === wanted || item.slug === wanted) ??
    environments.find((item) => item.slug === 'production') ??
    environments[0]

  useEffect(() => {
    let cancelled = false
    void Promise.all([listProjects(), listAppTemplates()])
      .then(([nextProjects, nextTemplates]) => {
        if (cancelled) return
        setProjects(nextProjects)
        // The catalog also has a PostgreSQL without backups: the one of Databases is better.
        setTemplates(nextTemplates.filter((item) => item.category !== 'database'))
        const last = localStorage.getItem(LAST_PROJECT)
        setChosen(nextProjects.find((item) => item.id === last)?.id ?? nextProjects[0]?.id ?? '')
      })
      .catch((cause) => {
        if (!cancelled) setError(apiError(cause))
      })
    return () => {
      cancelled = true
    }
  }, [apiError])

  useEffect(() => {
    if (!projectId) return
    let cancelled = false
    void listEnvironments(projectId)
      .then((items) => {
        if (!cancelled) setEnvironments(items)
      })
      .catch((cause) => {
        if (!cancelled) setError(apiError(cause))
      })
    return () => {
      cancelled = true
    }
  }, [projectId, apiError])

  const address = (project: string, kind: string, source = '') => {
    const query = new URLSearchParams()
    if (project === projectId && (environment || wanted)) query.set('env', environment?.slug || environment?.id || wanted)
    if (source) query.set('source', source)
    const tail = query.toString()
    return `/projects/${project}/new/${kind}${tail ? `?${tail}` : ''}`
  }

  async function open(kind: string, source = '') {
    if (projectId) {
      localStorage.setItem(LAST_PROJECT, projectId)
      navigate(address(projectId, kind, source))
      return
    }
    // The first app makes its project: nobody has to know about projects before it.
    setBusy(true)
    setError('')
    try {
      const created = await createProject(projectName.trim() || t('create.firstProject'))
      localStorage.setItem(LAST_PROJECT, created.id)
      navigate(address(created.id, kind, source))
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  const groups = useMemo(() => {
    const query = plain(text.trim())
    const all = [
      { id: 'code', title: t('create.group.code'), items: CODE.map((item) => ({ kind: item.id as string, title: t(item.title), desc: t(item.desc), icon: ICONS[item.id] })) },
      { id: 'databases', title: t('nav.databases'), items: DATABASES.map((item) => ({ kind: item.id as string, title: item.name as string, desc: t(item.desc), icon: Database })) },
      {
        id: 'services',
        title: t('create.group.services'),
        items: templates.map((item) => ({
          kind: SERVICE_PREFIX + item.id,
          title: item.name,
          desc: SERVICE_TEXT[item.id] ? t(SERVICE_TEXT[item.id].desc) : item.description,
          icon: LayoutTemplate,
        })),
      },
    ].filter((group) => !show || group.id === show)
    return all
      .map((group) => ({ ...group, items: query ? group.items.filter((item) => plain(`${item.title} ${item.desc}`).includes(query)) : group.items }))
      .filter((group) => group.items.length > 0)
  }, [show, t, templates, text])

  const found = show === 'databases' ? null : detect(text)
  const first = groups[0]?.items[0]

  // Who presses Enter before the lists arrive does not have to press it again.
  const ready = !!projects && (!projectId || !!environment)
  const entered = useRef(false)
  const form = useRef<HTMLFormElement>(null)
  useEffect(() => {
    if (!ready || !entered.current) return
    entered.current = false
    form.current?.requestSubmit()
  }, [ready])

  function onSubmit(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    if (!ready) {
      entered.current = true
      return
    }
    if (found) void open(found.id, found.source)
    else if (text.trim() && first) void open(first.kind)
  }

  const project = projects?.find((item) => item.id === projectId)
  const title = show === 'databases' ? t('databases.create') : show === 'services' ? t('shell.services') : t('create.title')

  return (
    <div>
      <Steps current={0} />
      <PageHeader
        title={title}
        description={fixed && project ? t('create.where', { project: project.name, environment: environment?.name ?? '…' }) : t(show === 'services' ? 'create.servicesDesc' : 'create.titleDesc')}
      />
      {error ? <ErrorState what={title} message={error} className="mb-6" /> : null}

      {!fixed && projects ? (
        <div className="mb-6 grid max-w-2xl gap-4 sm:grid-cols-2">
          {projects.length ? (
            <>
              <Field>
                <FieldLabel htmlFor="create-project">{t('ui.project')}</FieldLabel>
                <FormSelect id="create-project" value={chosen} onValueChange={(id) => { setChosen(id); setParams(show && !only ? { show } : {}, { replace: true }) }} options={projects.map((item) => ({ value: item.id, label: item.name }))} />
              </Field>
              {environments.length > 1 && environment ? (
                <Field>
                  <FieldLabel htmlFor="create-environment">{t('appTemplates.environment')}</FieldLabel>
                  <FormSelect
                    id="create-environment"
                    value={environment.id}
                    onValueChange={(id) => setParams((before) => { before.set('env', id); return before }, { replace: true })}
                    options={environments.map((item) => ({ value: item.id, label: item.name }))}
                  />
                </Field>
              ) : null}
            </>
          ) : (
            <Field>
              <FieldLabel htmlFor="create-first-project">{t('create.projectName')}</FieldLabel>
              <Input id="create-first-project" value={projectName} onChange={(event) => setProjectName(event.target.value)} placeholder={t('create.firstProject')} disabled={busy} />
            </Field>
          )}
        </div>
      ) : null}

      <form ref={form} onSubmit={onSubmit} className="mb-8">
        <label className="relative block">
          <span className="sr-only">{t('create.paste')}</span>
          <Search className="pointer-events-none absolute top-1/2 left-4 size-5 -translate-y-1/2 text-fg-faint" aria-hidden />
          <Input
            value={text}
            onChange={(event) => setText(event.target.value)}
            placeholder={t(show ? 'create.search' : 'create.paste')}
            autoComplete="off"
            spellCheck={false}
            className="h-(--nx-main-height) pl-12 text-base"
          />
        </label>
        <div aria-live="polite">
          {found ? (
            <div className="nx-card mt-4">
              <div className="nx-well flex flex-wrap items-center gap-3">
                <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                  <strong className="block font-[650] text-fg">{t(found.id === 'git' ? 'create.seenGit' : 'create.seenImage')}</strong>
                  <span className="text-sm text-fg-dim">{found.source}</span>
                </span>
                <Button type="submit" disabled={busy}>
                  {busy ? <Loader2Icon className="animate-spin" data-icon="inline-start" /> : null}
                  {t('create.continue')}
                </Button>
              </div>
            </div>
          ) : null}
        </div>
      </form>

      {!found && !groups.length && projects ? <p className="text-sm text-fg-dim">{t('create.nothing')}</p> : null}
      <div className="flex flex-col gap-8">
        {(found ? [] : groups).map((group) => (
          <section key={group.id} aria-labelledby={`create-${group.id}`}>
            <h2 id={`create-${group.id}`} className="mb-4 text-base font-[650] text-fg">{group.title}</h2>
            <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {group.items.map(({ kind, title: name, desc, icon: Icon }) => (
                <li key={kind}>
                  <Pick to={projectId ? address(projectId, kind) : ''} disabled={busy || !projects} onPick={() => void open(kind)}>
                    <span className="nx-tile border border-[var(--nx-divider)]">
                      <Icon aria-hidden />
                    </span>
                    <span className="min-w-0 flex-1">
                      <strong className="block font-[650] text-fg">{name}</strong>
                      <span className="mt-1 block text-sm text-fg-dim">{desc}</span>
                    </span>
                    <ArrowRight className="size-4 shrink-0 self-center text-fg-faint" aria-hidden />
                  </Pick>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </div>
  )
}

/** A link when there is a project, so it can open in another tab. Without one, a button that makes it. */
function Pick({ to, disabled, onPick, children }: { to: string; disabled: boolean; onPick: () => void; children: ReactNode }) {
  const className =
    'flex h-full w-full items-start gap-3 rounded-xl border border-[var(--nx-divider)] bg-well p-4 text-left transition-colors hover:border-[var(--nx-brand-text)] focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none disabled:opacity-60'
  return to ? (
    <Link to={to} className={className}>{children}</Link>
  ) : (
    <button type="button" className={className} disabled={disabled} onClick={onPick}>{children}</button>
  )
}
