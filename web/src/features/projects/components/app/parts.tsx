import type { ReactNode } from 'react'
import { Loader2Icon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Workload } from '../../../../gen/v1/workload_pb'
import { useLocale } from '../../../../shared/i18n'
import type { AppPatch } from '../../services/app-page-api'

/** What every section of the page of an app gets. */
export type AppSectionProps = {
  app: Workload
  projectId: string
  /** Address of the page of the app. */
  base: string
  /** There is a node that can run it, and nothing else is in progress. */
  canDeploy: boolean
  busy: boolean
  error: string
  /** Saves, and deploys when `deploy` is true. */
  save: (patch: AppPatch, deploy: boolean) => Promise<void>
}

/** The changes work from the next deployment, so one button does both things. */
export function SaveButtons({ busy, canDeploy, error }: { busy: boolean; canDeploy: boolean; error: string }) {
  const { t } = useLocale()
  return (
    <div className="mt-6">
      {error ? <p role="alert" className="mb-4 text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <div className="flex flex-row-reverse flex-wrap-reverse justify-end gap-2">
        {/* First in the document: the Enter key saves, and does not deploy. */}
        <Button type="submit" size="lg" variant="outline" value="save" disabled={busy}>{t('ui.saveChanges')}</Button>
        <Button type="submit" size="lg" value="deploy" disabled={busy || !canDeploy}>
          {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" aria-hidden /> : null}
          {t('app.saveAndDeploy')}
        </Button>
      </div>
      <p className="mt-4 text-sm text-fg-faint">{t('app.saveHint')}</p>
    </div>
  )
}

/** Which of the two buttons sent the form. */
export const wantsDeploy = (event: Event) => ((event as SubmitEvent).submitter as HTMLButtonElement | null)?.value === 'deploy'

export function Part({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
        <h2 className="nx-card-title">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  )
}
