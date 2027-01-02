import '../../../shared/i18n/sandboxes'
import { useCallback, useState, type ReactNode } from 'react'
import { NavLink } from 'react-router-dom'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { MaturityTag } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import { listApprovals } from '../services/sandboxes-api'

export function useRole() {
  const role = sessionStore.getUser()?.role
  return { isOwner: role === Role.OWNER, isAdmin: role === Role.OWNER || role === Role.ADMIN }
}

/** The title and the tabs of Sandboxes (#451). `requests`: the page already knows how many wait for an owner. */
export function SandboxTabs({ subtitle, action, requests, children }: { subtitle: string; action?: ReactNode; requests?: number; children: ReactNode }) {
  const { t } = useLocale()
  const { isAdmin, isOwner } = useRole()
  const [found, setFound] = useState(0)
  const refresh = useCallback(async () => {
    // The tabs work without the number.
    if (isOwner) await listApprovals().then((all) => setFound(all.filter((item) => item.state === 'pending').length), () => undefined)
  }, [isOwner])
  useRefresh(refresh, 30_000)
  const waiting = requests ?? found
  const tabs: { to: string; label: string; note?: string }[] = [
    { to: '/sandboxes', label: t('sandboxes.tab.use') },
    ...(isAdmin ? [{ to: '/sandboxes/saved', label: t('sandboxes.tab.saved') }] : []),
    { to: '/sandboxes/models', label: t('sandboxes.tab.models') },
    { to: '/sandboxes/usage', label: t('sandboxes.tab.usage') },
    ...(isOwner ? [{ to: '/sandboxes/rules', label: t('sandboxes.tab.rules'), note: waiting === 1 ? t('rules.requests1') : waiting ? t('rules.requestsN', { n: waiting }) : '' }] : []),
  ]
  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="nx-title">{t('nav.sandboxes')}</h1>
            <MaturityTag level="beta" />
          </div>
          <p className="text-sm text-fg-dim">{subtitle}</p>
        </div>
        {action}
      </header>
      <nav aria-label={t('sandboxes.tabs')} className="overflow-x-auto">
        <ul className="flex min-w-max gap-1 border-b border-[var(--nx-divider)]">
          {tabs.map((tab) => (
            <li key={tab.to}>
              <NavLink to={tab.to} end className={({ isActive }) => `-mb-px flex h-10 items-center gap-2 border-b-2 px-3 text-sm font-medium whitespace-nowrap ${isActive ? 'border-[var(--nx-brand-text)] text-fg' : 'border-transparent text-fg-dim hover:text-fg'}`}>
                {tab.label}{tab.note ? <span className="text-xs text-warn-text">{tab.note}</span> : null}
              </NavLink>
            </li>
          ))}
        </ul>
      </nav>
      {children}
    </section>
  )
}
