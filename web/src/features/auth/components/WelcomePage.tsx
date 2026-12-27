import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Box, Check, Rocket, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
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
    <section className="mx-auto flex w-full max-w-lg flex-col gap-6 py-6 sm:py-12">
      <header>
        <h1 className="nx-title">{t('welcome.title')}</h1>
        <p className="text-sm text-fg-dim">{t('welcome.subtitle')}</p>
      </header>
      <ol className="nx-card divide-y divide-[var(--nx-divider)]">
        {steps.map(({ icon: Icon, title, body }) => (
          <li key={title} className="flex items-start gap-4 px-5 py-4">
            <span className="nx-tile" aria-hidden><Icon /></span>
            <span>
              <span className="block text-sm font-medium text-fg">{title}</span>
              <span className="block text-sm text-fg-dim">{body}</span>
            </span>
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap gap-3">
        <Button asChild><Link to={connected ? '/new' : '/nodes/new'}>{t('welcome.start')}</Link></Button>
        <Button asChild variant="ghost"><Link to="/overview">{t('welcome.later')}</Link></Button>
      </div>
    </section>
  )
}
