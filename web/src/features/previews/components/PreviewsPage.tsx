import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { ExternalLink, GitPullRequest } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { ListPreviewsResponse, PRPreview } from '../../../gen/v1/preview_pb'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { deletePreview, listPreviews } from '../services/previews-api'
import { PreviewSetup } from './PreviewSetup'

export function PreviewsPage() {
  const { t, apiError } = useLocale()
  const [data, setData] = useState<ListPreviewsResponse | null>(null)
  const [error, setError] = useState('')
  const [deleting, setDeleting] = useState<PRPreview | null>(null)

  const refresh = useCallback(async () => {
    try {
      setData(await listPreviews())
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 5000)

  return (
    <section className="flex flex-col gap-6">
      <header>
        <h1 className="nx-title">{t('nav.previews')}</h1>
        <p className="text-sm text-fg-dim">{t('previews.subtitle')}</p>
      </header>
      {error ? <ErrorState what={t('nav.previews')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : (
        <>
          {data.previews.length ? (
            <div className="nx-card">
              <div className="nx-well nx-well--flush">
                <table className="nx-table nx-table--stack">
                  <thead>
                    <tr>
                      <th scope="col">{t('previews.pull')}</th>
                      <th scope="col">{t('network.app')}</th>
                      <th scope="col">{t('previews.address')}</th>
                      <th scope="col">{t('ui.state')}</th>
                      <th scope="col"><span className="sr-only">{t('common.delete')}</span></th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.previews.map((item) => (
                      <tr key={item.id}>
                        <td className="nx-cell-primary">
                          <a href={item.pullUrl || `https://github.com/${item.repo}/pull/${item.prNumber}`} target="_blank" rel="noreferrer" className="flex items-center gap-3 hover:underline">
                            <span className="nx-tile" aria-hidden><GitPullRequest /></span>
                            <span className="min-w-0 [overflow-wrap:anywhere]">
                              #{item.prNumber}
                              <span className="block text-xs font-normal text-fg-faint">{item.repo}</span>
                            </span>
                          </a>
                        </td>
                        <td data-label={t('network.app')}>
                          {item.appId ? <Link to={`/projects/${item.projectId}/workloads/${item.appId}`} className="hover:underline">{t('previews.openApp')}</Link> : <span className="text-fg-faint">—</span>}
                        </td>
                        <td data-label={t('previews.address')}>
                          {item.previewUrl ? (
                            <a href={item.previewUrl} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1.5 hover:underline [overflow-wrap:anywhere]">
                              {item.previewUrl.replace(/^https?:\/\//, '')}
                              <ExternalLink className="size-3.5 shrink-0 text-fg-faint" aria-hidden />
                            </a>
                          ) : <span className="text-fg-faint">—</span>}
                        </td>
                        <td data-label={t('ui.state')}><StatusBadge status={item.status} /></td>
                        <td className="text-right">
                          <Button type="button" variant="outline" size="sm" aria-label={t('previews.remove', { pr: item.prNumber, repo: item.repo })} onClick={() => setDeleting(item)}>{t('common.delete')}</Button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          ) : data.configured ? (
            <ResourceEmpty framed icon={<GitPullRequest />} title={t('previews.emptyTitle')} description={t('previews.emptyDesc')} />
          ) : null}
          {data.configured ? null : <PreviewSetup organizationId={data.organizationId} />}
        </>
      )}
      <ConfirmDestructiveDialog
        open={!!deleting}
        onOpenChange={(open) => { if (!open) setDeleting(null) }}
        title={t('destroy.previewTitle')}
        description={deleting ? t('destroy.previewBody', { repo: deleting.repo, pr: deleting.prNumber }) : ''}
        actionLabel={t('common.delete')}
        onConfirm={() => deletePreview(deleting!)}
        success={t('destroy.preview')}
        onDone={refresh}
      />
    </section>
  )
}
