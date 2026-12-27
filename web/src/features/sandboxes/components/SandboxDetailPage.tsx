import { useCallback, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Boxes, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Sandbox } from '../../../gen/v1/sandbox_pb'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { CopyButton } from '../../../shared/ui/CopyButton'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { EXAMPLES, templateLabel, timeLeft } from '../lib/sandbox'
import { destroySandbox, listSandboxes } from '../services/sandboxes-api'

export function SandboxDetailPage() {
  const { t, apiError } = useLocale()
  const { sandboxId = '' } = useParams()
  const navigate = useNavigate()
  /** `null`: it does not exist, or its time ended. */
  const [sandbox, setSandbox] = useState<Sandbox | null | undefined>()
  const [error, setError] = useState('')
  const [deleting, setDeleting] = useState(false)

  const refresh = useCallback(async () => {
    try {
      setSandbox((await listSandboxes()).sandboxes.find((item) => item.id === sandboxId) ?? null)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError, sandboxId])
  useRefresh(refresh, 5000)

  if (!sandbox) {
    if (error) return <ErrorState what={t('nav.sandboxes')} message={error} onRetry={() => void refresh()} />
    if (sandbox === undefined) return <LoadingRows rows={3} columns={2} />
    return <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.missing')} description={t('sandboxes.missingDesc')} actionLabel={t('sandboxes.all')} actionHref="/sandboxes" />
  }

  const left = timeLeft(sandbox.expiresAt)
  const command = `norix sandbox exec --id ${sandbox.id} -- ${EXAMPLES[sandbox.template] ?? EXAMPLES.blank}`
  const facts = [
    [t('sandboxes.startsWith'), t(templateLabel(sandbox.template))],
    [t('ui.memory'), `${sandbox.memoryMb} MB`],
    [t('network.internet'), t(sandbox.egressMode === 'open' ? 'sandboxes.net.open' : 'sandboxes.net.closed')],
  ]
  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="nx-title [overflow-wrap:anywhere]">{sandbox.name}</h1>
          <p className="text-sm text-fg-dim">{t(left.key, { n: left.n })}</p>
        </div>
        <Button type="button" variant="outline" onClick={() => setDeleting(true)}><Trash2 data-icon="inline-start" aria-hidden />{t('common.delete')}</Button>
      </header>
      {error ? <ErrorState what={t('nav.sandboxes')} message={error} onRetry={() => void refresh()} /> : null}
      <LayerCard title={t('sandboxes.use')} description={t('sandboxes.useHint')}>
        <div className="flex items-start gap-2 rounded-lg bg-hover p-3">
          <code className="min-w-0 flex-1 font-mono text-xs leading-6 text-fg [overflow-wrap:anywhere]">{command}</code>
          <CopyButton value={command} label={t('sandboxes.copyCommand')} />
        </div>
      </LayerCard>
      <LayerCard title={t('sandboxes.about')}>
        <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
          {facts.map(([label, value]) => (
            <div key={label}>
              <dt className="text-fg-faint">{label}</dt>
              <dd className="text-fg">{value}</dd>
            </div>
          ))}
        </dl>
      </LayerCard>
      <ConfirmDestructiveDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={t('destroy.sandboxTitle')}
        description={t('destroy.sandboxBody', { name: sandbox.name })}
        actionLabel={t('common.delete')}
        onConfirm={() => destroySandbox(sandbox.id)}
        success={t('destroy.sandbox', { name: sandbox.name })}
        onDone={() => navigate('/sandboxes')}
      />
    </section>
  )
}
