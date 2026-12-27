import { useEffect, useState } from 'react'
import { ExternalLink } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { SecretText } from '../../../shared/ui/SecretText'
import { keyPage, toSsh, usesSsh } from '../lib/git-address'
import { createDeployKey, deleteDeployKey, getDeployKey, type KeyOwner } from '../services/deploy-key-api'

/** The key, and where to add it. `value` opens it (#328). */
export function DeployKeyDialog({ value, gitUrl, action, onDone, onLater }: { value: string; gitUrl: string; action: string; onDone: () => void; onLater: () => void }) {
  const { t } = useLocale()
  const page = keyPage(gitUrl)
  return (
    <Dialog open={!!value} onOpenChange={(open) => { if (!open) onLater() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('deployKey.addTitle')}</DialogTitle>
          <DialogDescription>{t('deployKey.addHint')}</DialogDescription>
        </DialogHeader>
        <SecretText value={value} testId="deploy-key" variant="outline">
          {page ? (
            <Button asChild variant="outline">
              <a href={page.href} target="_blank" rel="noreferrer">
                <ExternalLink data-icon="inline-start" aria-hidden />{t('deployKey.open', { site: page.site })}
              </a>
            </Button>
          ) : null}
        </SecretText>
        <p className="text-sm text-fg-dim">{t(page ? (page.site === 'GitHub' ? 'deployKey.github' : 'deployKey.gitlab') : 'deployKey.other')}</p>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onLater}>{t('deployKey.later')}</Button>
          <Button type="button" onClick={onDone}>{action}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** The key of an app that exists. `useSsh` changes its link, because a key does not work with https://. */
export function DeployKeyPanel({ kind, id, gitUrl, useSsh }: KeyOwner & { gitUrl: string; useSsh?: (url: string) => void }) {
  const { t, apiError } = useLocale()
  const [key, setKey] = useState<string | null>(null)
  const [adding, setAdding] = useState('')
  const [asking, setAsking] = useState<'' | 'replace' | 'remove'>('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const ssh = toSsh(gitUrl)
  const used = usesSsh(gitUrl)

  useEffect(() => {
    let cancelled = false
    getDeployKey({ kind, id }).then(
      (found) => { if (!cancelled) setKey(found) },
      (cause) => { if (!cancelled) setError(apiError(cause)) },
    )
    return () => { cancelled = true }
  }, [kind, id, apiError])

  async function make() {
    const made = await createDeployKey({ kind, id })
    setKey(made)
    setAdding(made)
  }
  async function first() {
    setBusy(true)
    setError('')
    try {
      await make()
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }
  function finish() {
    setAdding('')
    if (!used && ssh) useSsh?.(ssh)
  }

  return (
    <LayerCard title={t('deployKey.title')} description={t(!key ? 'deployKey.none' : used ? 'deployKey.has' : 'deployKey.unused')}>
      <div className="flex flex-col gap-4">
        {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        {key ? (
          <SecretText value={key} testId="deploy-key-saved" variant="outline">
            {!used && ssh && useSsh ? <Button type="button" onClick={finish}>{t('deployKey.use')}</Button> : null}
            <Button type="button" variant="outline" onClick={() => setAsking('replace')}>{t('deployKey.replace')}</Button>
            <Button type="button" variant="outline" onClick={() => setAsking('remove')}>{t('deployKey.remove')}</Button>
          </SecretText>
        ) : key === '' ? (
          <Button type="button" variant="outline" className="self-start" disabled={busy || !ssh} onClick={() => void first()}>{t('deployKey.create')}</Button>
        ) : null}
        {ssh ? null : <p className="text-sm text-fg-dim">{t('deployKey.needSsh')}</p>}
      </div>
      <DeployKeyDialog value={adding} gitUrl={gitUrl} action={t('deployKey.done')} onDone={finish} onLater={() => setAdding('')} />
      <ConfirmDestructiveDialog
        open={asking === 'replace'}
        onOpenChange={(open) => { if (!open) setAsking('') }}
        title={t('deployKey.replaceTitle')}
        description={t('deployKey.replaceHint')}
        actionLabel={t('deployKey.replace')}
        onConfirm={make}
        success={t('deployKey.replaced')}
      />
      <ConfirmDestructiveDialog
        open={asking === 'remove'}
        onOpenChange={(open) => { if (!open) setAsking('') }}
        title={t('deployKey.removeTitle')}
        description={t('deployKey.removeHint')}
        actionLabel={t('deployKey.remove')}
        onConfirm={async () => { await deleteDeployKey({ kind, id }); setKey('') }}
        success={t('deployKey.removed')}
      />
    </LayerCard>
  )
}
