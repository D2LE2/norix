import { useEffect, useState, type ReactNode } from 'react'
import { useLocale } from '../../../shared/i18n'
import type { Project } from '../../../gen/v1/workload_pb'
import { CopyButton } from '../../../shared/ui/CopyButton'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ProjectField } from '../../../shared/ui/ProjectField'
import { listProjects } from '../../projects/services/projects-api'

/** The steps to receive pull requests. The secret is made here and is not sent anywhere. */
export function PreviewSetup({ organizationId }: { organizationId: string }) {
  const { t } = useLocale()
  const [projects, setProjects] = useState<Project[]>([])
  const [projectId, setProjectId] = useState('')
  const [secret] = useState(() => Array.from(crypto.getRandomValues(new Uint8Array(24)), (byte) => byte.toString(16).padStart(2, '0')).join(''))

  useEffect(() => {
    void listProjects().then((found) => {
      setProjects(found)
      setProjectId((now) => now || found[0]?.id || '')
    }).catch(() => { /* the line stays without a project, and says so */ })
  }, [])

  const variables = [
    `NORIX_GITHUB_WEBHOOK_SECRET=${secret}`,
    `NORIX_PREVIEW_ORG_ID=${organizationId}`,
    `NORIX_PREVIEW_PROJECT_ID=${projectId}`,
  ].join('\n')
  const address = `${window.location.origin}/api/webhooks/github`

  return (
    <LayerCard title={t('previews.setup')} description={t('previews.setupHint')}>
      <ol className="flex flex-col gap-6 text-sm">
        <Step n={1} title={t('previews.step1')} help={t('previews.step1Help')}>
          <div className="max-w-sm"><ProjectField projects={projects} value={projectId} onChange={setProjectId} /></div>
          <Code text={variables} label={t('previews.copyVariables')} />
        </Step>
        <Step n={2} title={t('previews.step2')} help={t('previews.step2Help')}>
          <Code text={address} label={t('previews.copyAddress')} />
        </Step>
        <Step n={3} title={t('previews.step3')} help={t('previews.step3Help')} />
      </ol>
    </LayerCard>
  )
}

function Step({ n, title, help, children }: { n: number; title: string; help: string; children?: ReactNode }) {
  return (
    <li className="flex gap-3">
      <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-hover text-xs font-medium text-fg" aria-hidden>{n}</span>
      <div className="flex min-w-0 flex-1 flex-col gap-3">
        <div>
          <p className="font-medium text-fg">{title}</p>
          <p className="max-w-[70ch] text-fg-dim">{help}</p>
        </div>
        {children}
      </div>
    </li>
  )
}

function Code({ text, label }: { text: string; label: string }) {
  return (
    <div className="flex items-start gap-2 rounded-lg bg-hover p-3">
      <code className="min-w-0 flex-1 font-mono text-xs leading-6 whitespace-pre-wrap text-fg [overflow-wrap:anywhere]">{text}</code>
      <CopyButton value={text} label={label} />
    </div>
  )
}
