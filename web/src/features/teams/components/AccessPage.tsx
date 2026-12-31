import { useEffect, useRef } from 'react'
import { NavLink, useParams } from 'react-router-dom'
import { cn } from 'cn'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { sessionStore } from '../../auth/services/session'
import { KeysSection } from '../../identity/KeysSection'
import { StoresSection } from '../../secrets/components/StoresSection'
import { AccountSection } from './AccountSection'
import { OrganizationSection } from './OrganizationSection'
import { PeopleSection } from './PeopleSection'

const TABS = [
  { path: '/access', label: 'access.people' },
  { path: '/access/account', label: 'access.account' },
  { path: '/access/organization', label: 'access.organization' },
  { path: '/access/secrets', label: 'secrets.title', admin: true },
  { path: '/access/identity', label: 'identity.keys', owner: true },
] as const

/** Who can enter, what is only yours, and what is of the whole organization (#305). */
export function AccessPage() {
  const { t } = useLocale()
  const { section } = useParams()
  const role = sessionStore.getUser()?.role
  // On a phone the sections are wider than the screen.
  const strip = useRef<HTMLElement>(null)
  useEffect(() => {
    const open = strip.current?.querySelector<HTMLElement>('[aria-current]')
    if (strip.current && open) strip.current.scrollLeft = open.offsetLeft - (strip.current.clientWidth - open.offsetWidth) / 2
  }, [section])
  const canChange = role === Role.OWNER || role === Role.ADMIN

  return (
    <section className="flex flex-col gap-6">
      <header>
        <h1 className="nx-title">{t('shell.teamAccess')}</h1>
        <p className="text-sm text-fg-dim">{t('teams.subtitle')}</p>
      </header>
      <nav ref={strip} aria-label={t('shell.sectionNav')} className="relative -mx-4 overflow-x-auto px-4">
        <ul className="flex w-max min-w-full gap-1 border-b border-[var(--nx-divider)]">
          {TABS.filter((tab) => (canChange || !('admin' in tab)) && (role === Role.OWNER || !('owner' in tab))).map((tab) => (
            <li key={tab.path}>
              <NavLink
                to={tab.path}
                end={tab.path === '/access'}
                className={({ isActive }) =>
                  cn('-mb-px flex h-10 items-center border-b-2 px-3 text-sm font-medium whitespace-nowrap', isActive ? 'border-[var(--nx-brand-text)] text-fg' : 'border-transparent text-fg-faint hover:text-fg')}
              >
                {t(tab.label)}
              </NavLink>
            </li>
          ))}
        </ul>
      </nav>
      {section === 'account' ? <AccountSection /> : section === 'organization' ? <OrganizationSection canChange={canChange} /> : section === 'secrets' ? <StoresSection canChange={canChange} /> : section === 'identity' ? <KeysSection owner={role === Role.OWNER} /> : <PeopleSection canChange={canChange} />}
    </section>
  )
}
