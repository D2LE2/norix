import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Plus, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Node } from '../../../gen/v1/agent_pb'
import { useLocale } from '../../../shared/i18n'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { useList } from '../../../shared/ui/useList'
import { ownNodes } from '../lib/node-state'
import { listNodes } from '../services/nodes-api'
import { NodeTable } from './NodeTable'

const REFRESH_MS = 4000

export function NodesPage() {
  const { t, apiError } = useLocale()
  const [nodes, setNodes] = useState<Node[] | null>(null)
  const [error, setError] = useState('')
  const [hosted, setHosted] = useState(false)

  const refresh = useCallback(async () => {
    try {
      setNodes(ownNodes(await listNodes()))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    void fetchControlPlaneStatus().then((status) => setHosted(!!status?.features?.hosted))
  }, [])

  useEffect(() => {
    const look = () => {
      if (!document.hidden) void refresh()
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh])

  const list = useList(nodes ?? [], (node) => `${node.name} ${node.capabilities?.hostname ?? ''}`, t('nodes.search'))

  return (
    <section className="flex flex-col gap-8">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="nx-title">{t('shell.nodes')}</h1>
          <p className="text-sm text-fg-dim">{t('nodes.subtitle')}{hosted ? ` ${t('nodes.hosted')}` : ''}</p>
        </div>
        {nodes?.length ? (
          <Button asChild size="lg">
            <Link to="/nodes/new"><Plus data-icon="inline-start" aria-hidden />{t('home.connectNode')}</Link>
          </Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('shell.nodes')} message={error} onRetry={() => void refresh()} /> : null}
      {!nodes ? (
        error ? null : <LoadingRows rows={3} columns={3} />
      ) : nodes.length ? (
        <div className="flex flex-col gap-4">
          {list.search}
          {list.nothing ?? <div className="nx-card"><div className="nx-well nx-well--flush"><NodeTable nodes={list.shown} /></div>{list.pages}</div>}
        </div>
      ) : (
        <ResourceEmpty framed icon={<Server />} title={t('nodes.empty')} description={t('nodes.emptyHint')} actionLabel={t('home.connectNode')} actionHref="/nodes/new" />
      )}
    </section>
  )
}
