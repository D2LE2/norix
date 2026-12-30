import { useEffect, useRef, type ReactNode } from 'react'
import { NavLink, useLocation } from 'react-router-dom'
import { cn } from 'cn'
import { useLocale } from '../i18n'
import { StatusBadge } from './StatusBadge'
import {
  useResourceChrome,
  type ResourceChrome,
} from '../../features/dashboard/resource-chrome'

/**
 * Resource page frame (Coolify resource family). Registers the chrome so the
 * sidebar shows the resource menu and the top bar shows status + actions (xl+).
 * Below xl it renders the identity/actions in-flow; below md, where the sidebar
 * is a drawer, it adds a scrollable section strip.
 */
export function ResourceWorkspace({
  chrome,
  summary,
  children,
}: {
  chrome: ResourceChrome | null
  /** Short line under the name (image, domain, node…). */
  summary?: ReactNode
  children: ReactNode
}) {
  const { t } = useLocale()
  const location = useLocation()
  useResourceChrome(chrome)
  const items = chrome?.menu?.groups.flatMap((g) => g.items) ?? []
  const strip = useRef<HTMLElement>(null)

  // On a phone the strip is longer than the screen: it starts at the section that is open (#320).
  useEffect(() => {
    const center = () => {
      const open = strip.current?.querySelector<HTMLElement>('[aria-current]')
      if (strip.current && open) strip.current.scrollLeft = open.offsetLeft - (strip.current.clientWidth - open.offsetWidth) / 2
    }
    center()
    // With the font of the panel the sections have another width.
    void document.fonts.ready.then(center)
  }, [location.pathname, items.length])

  return (
    <div className="flex min-w-0 flex-col gap-8">
      {chrome ? (
        <div className={cn('flex flex-col gap-4', !summary && 'xl:sr-only')}>
          <div className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
            <div className="min-w-0">
              {chrome.kind ? <p className="text-xs text-fg-dim xl:hidden">{chrome.kind}</p> : null}
              {/* From xl the top bar carries the identity (Coolify); keep the heading for assistive tech. */}
              <h1 className="nx-title truncate xl:sr-only">{chrome.name}</h1>
              <div className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-fg-dim">
                {chrome.status ? (
                  <span className="xl:hidden">
                    <StatusBadge status={chrome.status} label={chrome.statusLabel} />
                  </span>
                ) : null}
                {summary}
              </div>
            </div>
            {chrome.actions ? <div className="flex flex-wrap items-center gap-2 xl:hidden">{chrome.actions}</div> : null}
          </div>
          {items.length > 1 ? (
            <nav ref={strip} aria-label={t('shell.sectionNav')} className="relative -mx-4 overflow-x-auto px-4 md:hidden">
              <ul className="flex w-max gap-1 border-b border-[var(--nx-divider)]">
                {items.map((item, index) => {
                  const end = item.end ?? index === 0
                  const active = end ? location.pathname === item.to : location.pathname.startsWith(item.to)
                  return (
                    <li key={item.to}>
                      <NavLink
                        to={item.to}
                        end={end}
                        className={cn(
                          '-mb-px flex h-10 items-center gap-2 border-b-2 px-3 text-sm font-medium whitespace-nowrap',
                          active ? 'border-[var(--nx-brand-text)] text-fg' : 'border-transparent text-fg-faint hover:text-fg',
                        )}
                      >
                        <item.icon className="size-3.5" aria-hidden />
                        {item.label}
                      </NavLink>
                    </li>
                  )
                })}
              </ul>
            </nav>
          ) : null}
        </div>
      ) : null}
      {children}
    </div>
  )
}
