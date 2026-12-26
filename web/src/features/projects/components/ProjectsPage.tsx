import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { FolderKanban, Loader2Icon, Plus, Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { PageHeader } from '../../../shared/ui/PageHeader'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { getHome, type Home } from '../../dashboard/home-api'
import { createProject } from '../services/projects-api'
import { ProjectTable } from './ProjectTable'

const REFRESH_MS = 5000
/** With fewer projects, the search only takes room. */
const SEARCH_FROM = 6

const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** Every project, with the same table as Home and the same single request (#298). */
export function ProjectsPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [projects, setProjects] = useState<Home['projects'] | null>(null)
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  const [formError, setFormError] = useState('')
  const [creating, setCreating] = useState(false)
  const [params, setParams] = useSearchParams()
  // Home links here to create a project.
  const [open, setOpen] = useState(params.has('new'))

  useEffect(() => {
    if (params.has('new')) setParams({}, { replace: true })
  }, [params, setParams])

  const refresh = useCallback(async () => {
    try {
      setProjects((await getHome()).projects)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    const look = () => {
      if (!document.hidden) void refresh()
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    const unsubscribe = changes.subscribe(look)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
      unsubscribe()
    }
  }, [refresh])

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setCreating(true)
    setFormError('')
    try {
      const created = await createProject(String(new FormData(event.currentTarget).get('name') ?? '').trim())
      navigate(`/projects/${created.id}`)
    } catch (cause) {
      setFormError(apiError(cause))
      setCreating(false)
    }
  }

  const wanted = plain(query.trim())
  const shown = projects?.filter((project) => plain(project.name).includes(wanted)) ?? []

  return (
    <div aria-busy={!projects && !error}>
      <PageHeader
        title={t('projects.title')}
        description={t('projects.subtitle')}
        actions={
          <Button type="button" onClick={() => setOpen(true)}>
            <Plus data-icon="inline-start" aria-hidden />
            {t('projects.new')}
          </Button>
        }
      />
      {error ? <ErrorState what={t('projects.title')} message={error} onRetry={() => void refresh()} className="mb-6" /> : null}

      {!projects ? (
        error ? null : <LoadingRows rows={4} />
      ) : projects.length === 0 ? (
        <ResourceEmpty
          icon={<FolderKanban />}
          title={t('projects.emptyTitle')}
          description={t('projects.empty')}
          actionLabel={t('projects.emptyCta')}
          onAction={() => setOpen(true)}
        />
      ) : (
        <>
          {projects.length >= SEARCH_FROM ? (
            <label className="relative mb-4 block max-w-md">
              <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-fg-faint" aria-hidden />
              <Input className="pl-9" value={query} onChange={(event) => setQuery(event.target.value)} aria-label={t('projects.search')} placeholder={t('projects.search')} />
            </label>
          ) : null}
          {shown.length ? (
            <div className="nx-card">
              <div className="nx-well nx-well--flush">
                <ProjectTable projects={shown} />
              </div>
            </div>
          ) : (
            <p className="text-sm text-fg-dim" role="status">
              {t('projects.noResults')}
            </p>
          )}
        </>
      )}

      <Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          setFormError('')
        }}
      >
        <DialogContent>
          <form className="flex flex-col gap-5" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>{t('projects.new')}</DialogTitle>
              <DialogDescription>{t('projects.createHint')}</DialogDescription>
            </DialogHeader>
            <Field>
              <FieldLabel htmlFor="project-name">{t('projects.name')}</FieldLabel>
              <Input id="project-name" name="name" required autoFocus autoComplete="off" disabled={creating} />
            </Field>
            {formError ? <p role="alert" className="text-sm text-err">{formError}</p> : null}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={creating}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating}>
                {creating ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {t('projects.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
