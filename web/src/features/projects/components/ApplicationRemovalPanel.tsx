import { useState } from 'react'
import { Loader2Icon, TriangleAlert } from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import type { Workload } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { forceDeleteWorkload } from '../services/projects-api'

/** Replaces the page of an application while it is being deleted: nothing else can be done to it. */
export function ApplicationRemovalPanel({ workload, onRemoved }: { workload: Workload; onRemoved: () => void }) {
  const { t } = useLocale()
  const [open, setOpen] = useState(false)
  const node = workload.assignedNodeId || '—'

  if (workload.status !== 'orphaned') {
    return (
      <Alert role="status">
        <Loader2Icon className="size-4 animate-spin" aria-hidden />
        <AlertTitle>{t('appRemoval.deletingTitle')}</AlertTitle>
        <AlertDescription>
          <p>{t('appRemoval.deletingBody')}</p>
          {workload.lastError ? <p className="font-mono whitespace-pre-wrap">{workload.lastError}</p> : null}
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <>
      <Alert variant="destructive">
        <TriangleAlert className="size-4" aria-hidden />
        <AlertTitle>{t('appRemoval.orphanedTitle')}</AlertTitle>
        <AlertDescription>
          <p>{t('appRemoval.orphanedBody', { node })}</p>
          <Button type="button" variant="destructive" size="sm" className="mt-2" onClick={() => setOpen(true)}>
            {t('appRemoval.force')}
          </Button>
        </AlertDescription>
      </Alert>
      <ConfirmDestructiveDialog
        open={open}
        onOpenChange={setOpen}
        title={t('appRemoval.forceTitle')}
        description={t('appRemoval.forceBody')}
        consequences={[t('appRemoval.forceContainer'), t('appRemoval.forceVolumes')]}
        confirmText={workload.name}
        actionLabel={t('appRemoval.force')}
        onConfirm={() => forceDeleteWorkload(workload.id)}
        success={t('appRemoval.forced', { name: workload.name })}
        onDone={onRemoved}
      >
        <p className="text-[13px] text-fg-dim">{t('appRemoval.forceCommand')}</p>
        <code className="nx-mono block overflow-x-auto rounded bg-hover px-2 py-1.5 text-[12px]">
          {`docker ps -a --filter label=norix.workload_id=${workload.id}`}
        </code>
      </ConfirmDestructiveDialog>
    </>
  )
}
