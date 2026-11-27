import { Link } from 'react-router-dom'
import {
  AppWindow,
  Database,
  FolderKanban,
  Globe,
  LayoutTemplate,
  Server,
  type LucideIcon,
} from 'lucide-react'
import { cn } from 'cn'
import { PageHeader } from '../../shared/ui/PageHeader'
import { useLocale, type MessageKey } from '../../shared/i18n'

type NewResourceOption = {
  to: string
  titleKey: MessageKey
  descKey: MessageKey
  icon: LucideIcon
}

const OPTIONS: NewResourceOption[] = [
  {
    to: '/projects',
    titleKey: 'resources.new.application',
    descKey: 'resources.new.applicationDesc',
    icon: AppWindow,
  },
  {
    to: '/databases',
    titleKey: 'resources.new.database',
    descKey: 'resources.new.databaseDesc',
    icon: Database,
  },
  {
    to: '/nodes',
    titleKey: 'resources.new.node',
    descKey: 'resources.new.nodeDesc',
    icon: Server,
  },
  {
    to: '/domains',
    titleKey: 'resources.new.domain',
    descKey: 'resources.new.domainDesc',
    icon: Globe,
  },
  {
    to: '/projects',
    titleKey: 'resources.new.project',
    descKey: 'resources.new.projectDesc',
    icon: FolderKanban,
  },
  {
    to: '/app-templates',
    titleKey: 'resources.new.template',
    descKey: 'resources.new.templateDesc',
    icon: LayoutTemplate,
  },
]

function NewResourceOptionCard({
  to,
  title,
  description,
  icon: Icon,
}: {
  to: string
  title: string
  description: string
  icon: LucideIcon
}) {
  const ariaLabel = `${title}. ${description}`
  return (
    <Link
      to={to}
      role="listitem"
      aria-label={ariaLabel}
      className={cn(
        'group flex min-h-[8.5rem] flex-col rounded-xl border border-[var(--nx-divider)] bg-well p-4 text-left',
        'transition-[border-color,transform,box-shadow] duration-100',
        'hover:border-[var(--nx-control-border)] hover:shadow-[0_2px_0_var(--nx-depth)]',
        'active:translate-y-px active:shadow-none',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background',
      )}
    >
      <span className="nx-tile mb-3 !size-11 [&_svg]:!size-5" aria-hidden>
        <Icon />
      </span>
      <span className="text-[13px] font-semibold text-fg">{title}</span>
      <span className="mt-1 text-[13px] leading-5 text-fg-faint">{description}</span>
    </Link>
  )
}

/** Coolify-style chooser for creating applications, data, infra, and templates (#321–#325). */
export function NewResourcePage() {
  const { t } = useLocale()

  return (
    <div>
      <PageHeader title={t('resources.new.title')} description={t('resources.new.summary')} />
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3" role="list">
        {OPTIONS.map((option) => (
          <NewResourceOptionCard
            key={`${option.to}-${option.titleKey}`}
            to={option.to}
            title={t(option.titleKey)}
            description={t(option.descKey)}
            icon={option.icon}
          />
        ))}
      </div>
    </div>
  )
}