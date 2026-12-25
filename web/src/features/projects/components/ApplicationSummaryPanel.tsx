import type { ReactNode } from 'react'
import { ExternalLink, ScrollText } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Separator } from '@/components/ui/separator'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { appUrl } from '../../../shared/lib/app-url'
import { shortId, workloadHint } from '../../../shared/lib/format'
import type { Workload } from '../../../gen/v1/workload_pb'
import { parseAutoscaleForm } from '../lib/autoscale-env'
import type { MessageKey } from '../../../shared/i18n'
import { LogViewer } from '../../../shared/ui/LogViewer'

function SummaryField({
  label,
  children,
  className,
}: {
  label: string
  children: ReactNode
  className?: string
}) {
  return (
    <div className={`flex min-w-0 flex-col gap-0.5 ${className ?? ''}`}>
      <dt className="text-xs font-medium text-muted-foreground">{label}</dt>
      <dd className="text-sm">{children}</dd>
    </div>
  )
}

function MetricCell({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-0.5 px-3 py-2">
      <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">
        {label}
      </span>
      <span className="font-semibold tabular-nums leading-tight">{value}</span>
    </div>
  )
}

export function ApplicationSummaryPanel({
  workload,
  hasOnlineNode,
  busy,
  volumeOpBusy,
  runtimeLines,
  logsLoading,
  t,
  onOpenBuildLogs,
  onOpenEdit,
  onVolumeBackup,
  onVolumeDeleteRequest,
  onDeleteRequest,
}: {
  workload: Workload
  hasOnlineNode: boolean
  busy: boolean
  volumeOpBusy: string
  runtimeLines: string[]
  logsLoading: boolean
  t: (key: MessageKey, params?: Record<string, string>) => string
  onOpenBuildLogs: () => void
  onOpenEdit: () => void
  onVolumeBackup: (name: string) => void
  onVolumeDeleteRequest: (name: string) => void
  onDeleteRequest: () => void
}) {
  const envEntries = Object.entries(workload.envVars || {})
  const autoscalerOn = parseAutoscaleForm(workload.envVars).enabled
  const hostPortLabel = workload.hostPort ? `:${workload.hostPort}` : '—'
  const ready =
    workload.ready === false || workload.status === 'unready'
      ? t('appDetail.summary.readyNo')
      : t('appDetail.summary.readyYes')
  const autoscalerLabel = autoscalerOn ? t('appDetail.summary.on') : t('appDetail.summary.off')
  const hint = workloadHint(
    workload.status,
    workload.observedGeneration,
    workload.desiredGeneration,
    hasOnlineNode,
  )

  const metrics = [
    { label: t('appDetail.field.replicas'), value: String(workload.replicaCount || 1) },
    { label: t('appDetail.field.hostPort'), value: hostPortLabel },
    {
      label: t('appDetail.field.generation'),
      value: `${String(workload.observedGeneration)}/${String(workload.desiredGeneration)}`,
    },
    { label: t('appDetail.field.region'), value: workload.preferredZone || 'default' },
    { label: t('appDetail.field.ready'), value: ready },
    { label: t('appDetail.field.autoscaler'), value: autoscalerLabel },
  ]

  return (
    <Card>
      <CardHeader className="gap-3 border-b pb-4">
        <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex min-w-0 flex-col gap-1">
            <CardTitle>{t('appDetail.summaryTitle')}</CardTitle>
            <CardDescription className="line-clamp-2">{hint}</CardDescription>
          </div>
          {workload.endpoint ? (
            <a
              className="inline-flex max-w-full items-center gap-1.5 truncate rounded-md border bg-muted/40 px-3 py-2 text-sm font-medium text-primary underline-offset-4 hover:bg-muted hover:underline"
              href={appUrl(workload.endpoint)}
              target="_blank"
              rel="noreferrer"
            >
              <span className="truncate">{appUrl(workload.endpoint)}</span>
              <ExternalLink className="size-3.5 shrink-0" aria-hidden />
            </a>
          ) : (
            <Badge variant="secondary">{t('appDetail.summary.noEndpoint')}</Badge>
          )}
        </div>
        <div className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border bg-border sm:grid-cols-3 lg:grid-cols-6">
          {metrics.map((item) => (
            <MetricCell key={item.label} label={item.label} value={item.value} />
          ))}
        </div>
      </CardHeader>

      <CardContent className="flex flex-col gap-6 pt-6">
        {workload.placements.length > 1 ? (
          <section aria-labelledby="app-summary-replicas">
            <h3 id="app-summary-replicas" className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
              {t('appDetail.field.replicas')}
            </h3>
            <ul className="divide-y rounded-lg border">
              {workload.placements.map((replica) => (
                <li key={replica.index} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2 text-sm">
                  <span className="min-w-24 font-medium">{replica.nodeName || t('appDetail.replica.noNode')}</span>
                  <StatusBadge status={replica.status} />
                  {replica.ready && replica.endpoint ? (
                    <a className="truncate font-mono text-xs text-primary underline-offset-4 hover:underline" href={appUrl(replica.endpoint)} target="_blank" rel="noreferrer">
                      {appUrl(replica.endpoint)}
                    </a>
                  ) : null}
                </li>
              ))}
            </ul>
          </section>
        ) : null}
        <section aria-labelledby="app-summary-placement">
          <h3 id="app-summary-placement" className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {t('appDetail.summary.section.placement')}
          </h3>
          <dl className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <SummaryField label={t('appDetail.field.assignedNode')}>
              <span className="font-mono text-xs">
                {workload.placements.find((replica) => replica.nodeId && replica.nodeId === workload.assignedNodeId)?.nodeName || workload.assignedNodeId || '—'}
              </span>
            </SummaryField>
            <SummaryField label={t('appDetail.field.container')}>
              <span className="font-mono text-xs">{shortId(workload.containerId, 16)}</span>
            </SummaryField>
            <SummaryField label={t('appDetail.field.source')}>
              {workload.sourceKind || 'image'}
            </SummaryField>
          </dl>
        </section>

        <Separator />

        <section aria-labelledby="app-summary-network">
          <h3 id="app-summary-network" className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {t('appDetail.summary.section.network')}
          </h3>
          <dl className="grid gap-4 sm:grid-cols-2">
            <SummaryField label={t('appDetail.field.image')} className="sm:col-span-2">
              <span className="break-all font-mono text-xs">{workload.imageOrSource || '—'}</span>
            </SummaryField>
            <SummaryField label={t('appDetail.field.ports')}>
              {t('appDetail.summary.portsMapping', {
                host: String(workload.hostPort || '—'),
                container: String(workload.containerPort || 80),
              })}
            </SummaryField>
            <SummaryField label={t('appDetail.field.containerPort')}>
              {String(workload.containerPort || 80)}
            </SummaryField>
          </dl>
        </section>

        {workload.probeStatusJson && workload.probeStatusJson !== '{}' ? (
          <p className="font-mono text-xs text-muted-foreground">
            {t('appDetail.summary.probesPrefix')} {workload.probeStatusJson}
          </p>
        ) : null}

        <section aria-labelledby="app-summary-env">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h3 id="app-summary-env" className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
              {t('appDetail.field.environment')}
            </h3>
            {envEntries.length > 0 ? (
              <Badge variant="outline" className="text-[11px]">
                {t('appDetail.summary.envCount', { count: String(envEntries.length) })}
              </Badge>
            ) : null}
          </div>
          {envEntries.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('appDetail.summary.noEnvVars')}</p>
          ) : (
            <ul className="grid gap-2 sm:grid-cols-2">
              {envEntries.slice(0, 8).map(([key, value]) => (
                <li
                  key={key}
                  className="flex min-w-0 items-baseline justify-between gap-2 rounded-md border bg-muted/30 px-2.5 py-1.5 text-sm"
                >
                  <span className="truncate font-medium">{key}</span>
                  <span className="truncate font-mono text-xs text-muted-foreground">{value}</span>
                </li>
              ))}
            </ul>
          )}
          {envEntries.length > 8 ? (
            <Button type="button" variant="link" size="sm" className="mt-2 h-auto p-0" onClick={onOpenEdit}>
              {t('appDetail.summary.viewAllEnv')}
            </Button>
          ) : envEntries.length > 0 ? (
            <Button type="button" variant="link" size="sm" className="mt-2 h-auto p-0" onClick={onOpenEdit}>
              {t('appDetail.tab.edit')}
            </Button>
          ) : null}
        </section>

        <section aria-labelledby="app-summary-volumes">
          <h3 id="app-summary-volumes" className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {t('appDetail.field.volumes')}
          </h3>
          {(workload.volumeMounts || []).length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('appDetail.summary.volumesNone')}</p>
          ) : (
            <ul className="flex flex-col gap-3">
              {workload.volumeMounts.map((mount) => (
                <li key={mount.name} className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="font-medium">{mount.name}</span>
                  <span className="font-mono text-muted-foreground">
                    {mount.mountPath}
                    {mount.readOnly ? ' (ro)' : ''}
                  </span>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!!volumeOpBusy || !!workload.volumePendingOpJson || !workload.assignedNodeId}
                    onClick={() => onVolumeBackup(mount.name)}
                  >
                    {volumeOpBusy === `backup:${mount.name}`
                      ? t('appDetail.summary.volumeBackingUp')
                      : t('appDetail.summary.volumeBackup')}
                  </Button>
                  <Button
                    type="button"
                    variant="destructive"
                    size="sm"
                    disabled={!!volumeOpBusy || !!workload.volumePendingOpJson || !workload.assignedNodeId}
                    onClick={() => onVolumeDeleteRequest(mount.name)}
                  >
                    {volumeOpBusy === `delete:${mount.name}`
                      ? t('appDetail.summary.volumeDeleting')
                      : t('common.delete')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {workload.volumePendingOpJson ? (
            <p className="mt-2 font-mono text-xs text-muted-foreground">
              {t('appDetail.summary.volumePending')}: {workload.volumePendingOpJson}
            </p>
          ) : null}
          {workload.volumeBackupsJson && workload.volumeBackupsJson !== '[]' ? (
            <p className="mt-2 font-mono text-xs text-muted-foreground">
              {t('appDetail.summary.volumeBackups')}: {workload.volumeBackupsJson}
            </p>
          ) : null}
        </section>

        <div className="flex flex-col gap-2 border-t pt-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <strong className="inline-flex items-center gap-1.5 text-sm">
              <ScrollText className="size-3.5" aria-hidden />
              {t('appDetail.recentRuntimeLogs')}
            </strong>
            <Button type="button" variant="link" size="sm" className="h-auto p-0" onClick={onOpenBuildLogs}>
              {t('appDetail.summary.buildLogsLink')}
            </Button>
          </div>
          <p className="text-sm text-muted-foreground">{t('appDetail.summary.logsRetention')}</p>
          <LogViewer
            label={t('appDetail.recentRuntimeLogs')}
            text={runtimeLines.slice(-40).join('\n')}
            loading={logsLoading && runtimeLines.length === 0}
            emptyMessage={t('appDetail.summary.logsEmpty')}
            maxHeightClass="max-h-64"
          />
        </div>

        <div className="compass-danger-zone flex flex-col gap-3 rounded-lg border border-destructive/30 bg-destructive/5 p-4 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <strong className="text-sm">{t('appDetail.deleteAppTitle')}</strong>
            <p className="text-sm text-muted-foreground">{t('appDetail.deleteAppDesc')}</p>
          </div>
          <Button type="button" variant="destructive" disabled={busy} onClick={onDeleteRequest}>
            {t('common.delete')}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}