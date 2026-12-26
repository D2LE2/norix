import { Link } from 'react-router-dom'
import { FolderKanban, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useLocale } from '../../../shared/i18n'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import type { Home } from '../../dashboard/home-api'

/** The projects with what they have and how they are: in Home and in Projects (#297, #298). */
export function ProjectTable({ projects }: { projects: Home['projects'] }) {
  const { t } = useLocale()
  return (
    <table className="nx-table nx-table--stack">
      <thead>
        <tr>
          <th scope="col">{t('ui.project')}</th>
          <th scope="col">{t('home.contents')}</th>
          <th scope="col">{t('ui.state')}</th>
          <th scope="col">
            <span className="sr-only">{t('ui.actions')}</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {projects.map((project) => (
          <tr key={project.id} className="relative">
            <td className="nx-cell-primary max-sm:!min-h-12">
              <Link to={`/projects/${project.id}`} className="flex min-w-0 items-center gap-3 hover:underline max-sm:mr-12">
                <span className="nx-tile border border-[var(--nx-divider)]">
                  <FolderKanban aria-hidden />
                </span>
                <span className="min-w-0 [overflow-wrap:anywhere]">{project.name}</span>
              </Link>
            </td>
            <td data-label={t('home.contents')}>
              {t(project.environments === 1 ? 'home.environmentOne' : 'home.environments', { n: project.environments })}
              {', '}
              {t(project.resources === 1 ? 'home.resourceOne' : 'home.resources', { n: project.resources })}
            </td>
            <td data-label={t('ui.state')}>
              <ProjectState project={project} />
            </td>
            <td className="nx-cell-actions max-sm:absolute max-sm:top-2 max-sm:right-3.5 max-sm:!w-auto">
              <Button asChild variant="outline" size="icon">
                <Link to={`/projects/${project.id}/new`} aria-label={t('home.addTo', { name: project.name })} title={t('home.addTo', { name: project.name })}>
                  <Plus aria-hidden />
                </Link>
              </Button>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function ProjectState({ project }: { project: Home['projects'][number] }) {
  const { t } = useLocale()
  if (project.failing) return <StatusBadge status="failed" label={t('shell.failing', { n: project.failing })} />
  if (project.busy) return <StatusBadge status="deploying" label={t('home.busy', { n: project.busy })} />
  if (project.running) return <StatusBadge status="running" />
  return <StatusBadge status="stopped" label={project.resources ? undefined : t('home.empty')} />
}
