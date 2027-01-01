import '../../../shared/i18n/sandboxes'
import type { ReactNode } from 'react'
import { NavLink } from 'react-router-dom'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { MaturityTag } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'

export function useRole() {
  const role = sessionStore.getUser()?.role
  return { isOwner: role === Role.OWNER, isAdmin: role === Role.OWNER || role === Role.ADMIN }
}

/** The title and the tabs of Sandboxes (#451). Who is not an administrator only sees what is in use. */
export function SandboxTabs({ subtitle, action, children }: { subtitle: string; action?: ReactNode; children: ReactNode }) {
  const { t } = useLocale()
  const { isAdmin } = useRole()
  const tabs = [
    { to: '/sandboxes', label: t('sandboxes.tab.use') },
    ...(isAdmin ? [{ to: '/sandboxes/saved', label: t('sandboxes.tab.saved') }] : []),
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
      {tabs.length > 1 ? (
        <nav aria-label={t('sandboxes.tabs')} className="overflow-x-auto">
          <ul className="flex min-w-max gap-1 border-b border-[var(--nx-divider)]">
            {tabs.map((tab) => (
              <li key={tab.to}>
                <NavLink to={tab.to} end className={({ isActive }) => `-mb-px flex h-10 items-center gap-2 border-b-2 px-3 text-sm font-medium whitespace-nowrap ${isActive ? 'border-[var(--nx-brand-text)] text-fg' : 'border-transparent text-fg-dim hover:text-fg'}`}>
                  {tab.label}
                </NavLink>
              </li>
            ))}
          </ul>
        </nav>
      ) : null}
      {children}
    </section>
  )
}
