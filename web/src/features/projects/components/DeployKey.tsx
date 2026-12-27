import { useEffect, useState } from 'react'
import { ExternalLink } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { SecretText } from '../../../shared/ui/SecretText'
import { sessionStore } from '../../auth/services/session'
import { keyPage, toSsh, usesSsh } from '../lib/git-address'
import { createDeployKey, deleteDeployKey, getDeployKey } from '../services/deploy-key-api'

/** The key, and where to add it. `value` opens it (#328). */
export function DeployKeyDialog({ value, gitUrl, action, busy = false, onDone, onLater }: { value: string; gitUrl: string; action: string; busy?: boolean; onDone: () => void; onLater: () => void }) {
  const { t } = useLocale()
  const page = keyPage(gitUrl)
  return (
    <Dialog open={!!value} onOpenChange={(open) => { if (!open && !busy) onLater() }}>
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
          <Button type="button" variant="outline" disabled={busy} onClick={onLater}>{t('deployKey.later')}</Button>
          <Button type="button" disabled={busy} onClick={onDone}>{action}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** The key of an app that exists. `onSsh` changes its link, because a key does not work with https://. */
export function DeployKeyPanel({ owner, gitUrl, onSsh }: { owner: string; gitUrl: string; onSsh?: (url: string) => void }) {
  const { t, apiError } = useLocale()
  const [key, setKey] = useState<string | null>(null)
  const [adding, setAdding] = useState('')
  const [asking, setAsking] = useState<'' | 'replace' | 'remove'>('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const ssh = toSsh(gitUrl)
  const used = usesSsh(gitUrl)
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  useEffect(() => {
    let cancelled = false
    getDeployKey(owner).then(
      (found) => { if (!cancelled) setKey(found) },
      (cause) => { if (!cancelled) setError(apiError(cause)) },
    )
    return () => { cancelled = true }
  }, [owner, apiError])

  async function make() {
    const made = await createDeployKey(owner)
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
    if (!used && ssh) onSsh?.(ssh)
  }

  return (
    <LayerCard title={t('deployKey.title')} description={t(!key ? 'deployKey.none' : used ? 'deployKey.has' : 'deployKey.unused')}>
      <div className="flex flex-col gap-4">
        {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        {key ? (
          <SecretText value={key} testId="deploy-key-saved" variant="outline">
            {canChange ? (
              <>
                {!used && ssh && onSsh ? <Button type="button" onClick={finish}>{t('deployKey.use')}</Button> : null}
                <Button type="button" variant="outline" onClick={() => setAsking('replace')}>{t('deployKey.replace')}</Button>
                <Button type="button" variant="outline" onClick={() => setAsking('remove')}>{t('deployKey.remove')}</Button>
              </>
            ) : null}
          </SecretText>
        ) : key === '' && canChange ? (
          <Button type="button" variant="outline" className="self-start" disabled={busy || !ssh} onClick={() => void first()}>{t('deployKey.create')}</Button>
        ) : null}
        {canChange ? null : <p className="text-sm text-fg-dim">{t('deployKey.adminOnly')}</p>}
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
        onConfirm={async () => { await deleteDeployKey(owner); setKey('') }}
        success={t('deployKey.removed')}
      />
    </LayerCard>
  )
}
