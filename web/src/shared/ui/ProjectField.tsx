import type { Project } from '../../gen/v1/workload_pb'
import { useLocale } from '../i18n'
import { FormField } from './Form'
import { FormSelect } from './FormSelect'

/** Asks for the project only when there is something to choose. */
export function ProjectField({ projects, value, onChange, disabled }: { projects: Project[]; value: string; onChange: (id: string) => void; disabled?: boolean }) {
  const { t } = useLocale()
  if (projects.length < 2) return null
  return (
    <FormField label={t('ui.project')}>
      {(field) => <FormSelect id={field.id} value={value} onValueChange={onChange} disabled={disabled} className="w-full" options={projects.map((project) => ({ value: project.id, label: project.name }))} />}
    </FormField>
  )
}
