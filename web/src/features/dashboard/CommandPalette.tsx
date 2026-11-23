import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  Box,
  Boxes,
  Database,
  FolderKanban,
  GitPullRequest,
  Globe,
  LayoutDashboard,
  LineChart,
  Network,
  DatabaseBackup,
  Server,
  Users,
} from 'lucide-react'
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/command'
import { useLocale } from '../../shared/i18n'

const ROUTES = [
  { to: '/overview', labelKey: 'nav.overview' as const, icon: LayoutDashboard },
  { to: '/projects', labelKey: 'nav.projects' as const, icon: FolderKanban },
  { to: '/ops', labelKey: 'nav.backups' as const, icon: DatabaseBackup },
  { to: '/nodes', labelKey: 'nav.nodes' as const, icon: Server },
  { to: '/databases', labelKey: 'nav.databases' as const, icon: Database },
  { to: '/domains', labelKey: 'nav.domains' as const, icon: Globe },
  { to: '/network', labelKey: 'nav.networks' as const, icon: Network },
  { to: '/sandboxes', labelKey: 'nav.sandboxes' as const, icon: Boxes },
  { to: '/previews', labelKey: 'nav.previews' as const, icon: GitPullRequest },
  { to: '/wasm', labelKey: 'nav.runtimes' as const, icon: Box },
  { to: '/observability', labelKey: 'nav.observability' as const, icon: LineChart },
  { to: '/teams', labelKey: 'nav.access' as const, icon: Users },
]

export function CommandPalette({
  open: openProp,
  onOpenChange,
}: {
  open?: boolean
  onOpenChange?: (open: boolean) => void
} = {}) {
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false)
  const open = openProp ?? uncontrolledOpen
  const setOpen = onOpenChange ?? setUncontrolledOpen
  const navigate = useNavigate()
  const { t } = useLocale()

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setOpen(!open)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, setOpen])

  return (
    <CommandDialog open={open} onOpenChange={setOpen} title={t('command.title')} description={t('command.description')}>
      <CommandInput placeholder={t('command.placeholder')} />
      <CommandList>
        <CommandEmpty>{t('command.empty')}</CommandEmpty>
        <CommandGroup heading={t('command.navigate')}>
          {ROUTES.map((route) => {
            const Icon = route.icon
            return (
              <CommandItem
                key={route.to}
                value={`${t(route.labelKey)} ${route.to}`}
                onSelect={() => {
                  setOpen(false)
                  navigate(route.to)
                }}
              >
                <Icon />
                {t(route.labelKey)}
              </CommandItem>
            )
          })}
        </CommandGroup>
        <CommandSeparator />
        <CommandGroup heading={t('command.actions')}>
          <CommandItem
            value="new project"
            onSelect={() => {
              setOpen(false)
              navigate('/projects')
            }}
          >
            <FolderKanban />
            {t('nav.newApp')}
          </CommandItem>
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  )
}
