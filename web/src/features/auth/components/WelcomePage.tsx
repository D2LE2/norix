import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Box, Check, Rocket, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Door } from './Door'
import { useLocale } from '../../../shared/i18n'
import { listNodes } from '../../nodes/services/nodes-api'

/** After the first account: the three steps to an app. The server of the panel can already be a node. */
export function WelcomePage() {
  const { t } = useLocale()
  const [connected, setConnected] = useState(false)

  useEffect(() => {
    listNodes().then((nodes) => setConnected(nodes.some((node) => node.status === 'online')), () => undefined)
  }, [])

  const steps = [
    { icon: connected ? Check : Server, title: t('welcome.node'), body: t(connected ? 'welcome.nodeDone' : 'welcome.nodeBody') },
    { icon: Box, title: t('welcome.choose'), body: t('welcome.chooseBody') },
    { icon: Rocket, title: t('welcome.deploy'), body: t('welcome.deployBody') },
  ]
  return (
    <Door>
      <header>
        <h1 className="nx-title">{t('welcome.title')}</h1>
        <p className="mt-2 text-sm text-fg-dim">{t('welcome.subtitle')}</p>
      </header>
      <ol className="flex flex-col gap-6">
        {steps.map(({ icon: Icon, title, body }) => (
          <li key={title} className="flex items-start gap-4">
            <span className="nx-tile border border-[var(--nx-divider)]" aria-hidden><Icon /></span>
            <span>
              <span className="block text-sm font-[650] text-fg">{title}</span>
              <span className="block text-sm text-fg-dim">{body}</span>
            </span>
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap gap-2">
        <Button asChild size="lg"><Link to={connected ? '/new' : '/nodes/new'}>{t('welcome.start')}</Link></Button>
        <Button asChild size="lg" variant="ghost"><Link to="/overview">{t('welcome.later')}</Link></Button>
      </div>
    </Door>
  )
}
