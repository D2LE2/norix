import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { sessionStore } from '../../auth/services/session'
import { PROVIDER_NAMES, saveGitLink, type GitLink } from '../services/git-api'
import { WhenFields } from './WhenFields'

/** For an app that comes from a connected account: what happens with its changes (#327). */
export function GitLinkPanel({ app, link }: { app: string; link: GitLink }) {
  const { t, apiError } = useLocale()
  const [when, setWhen] = useState({ push: link.on_push, pull: link.on_pull_request })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await saveGitLink(app, { connection_id: link.connection_id, repository_id: link.repository_id, on_push: when.push, on_pull_request: when.pull })
      toast.success(t('appDetail.saved'))
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  return (
    <LayerCard title={t('repositories.changes')} description={t('repositories.from', { repository: link.repository, account: link.account, site: PROVIDER_NAMES[link.provider] })}>
      <form className="flex max-w-3xl flex-col gap-6" onSubmit={(event) => void submit(event)}>
        <WhenFields value={when} onChange={setWhen} disabled={busy || !canChange} />
        {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        {canChange ? <Button type="submit" className="self-start" disabled={busy}>{t('ui.saveChanges')}</Button> : null}
      </form>
    </LayerCard>
  )
}
