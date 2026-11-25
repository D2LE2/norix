import { useEffect, useState } from 'react'
import { Bell } from 'lucide-react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { useLocale } from '../../../shared/i18n'
import { listProjects } from '../../projects/services/projects-api'
import { NotificationsPanel } from '../../projects/components/NotificationsPanel'
import type { Project } from '../../../gen/v1/workload_pb'

/** System Settings home for project notification channels (#226). */
export function NotificationsSettingsPage() {
  const { t } = useLocale()
  const [projects, setProjects] = useState<Project[]>([])
  const [projectId, setProjectId] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    void listProjects()
      .then((items) => {
        setProjects(items)
        setProjectId((prev) => prev || items[0]?.id || '')
      })
      .catch((cause) => setError(cause instanceof Error ? cause.message : 'Could not load projects'))
  }, [])

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
          <Bell className="size-6" aria-hidden />
          {t('settings.notificationsTitle')}
        </h1>
        <p className="text-sm text-muted-foreground">{t('settings.notificationsDesc')}</p>
      </div>

      <Card size="sm">
        <CardHeader className="pb-2">
          <CardTitle className="text-base">{t('settings.notificationsProject')}</CardTitle>
          <CardDescription>{t('settings.notificationsProjectDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          <Field>
            <FieldLabel htmlFor="settings-notify-project">{t('nav.projects')}</FieldLabel>
            <FormSelect
              id="settings-notify-project"
              value={projectId || '__none__'}
              onValueChange={(value) => setProjectId(value === '__none__' ? '' : value)}
              options={
                projects.length
                  ? projects.map((p) => ({ value: p.id, label: p.name }))
                  : [{ value: '__none__', label: t('common.loading') }]
              }
            />
          </Field>
          {error ? <p className="mt-2 text-sm text-destructive">{error}</p> : null}
        </CardContent>
      </Card>

      {projectId ? <NotificationsPanel projectId={projectId} /> : null}
    </div>
  )
}
