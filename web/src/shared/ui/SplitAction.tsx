import type { ReactNode } from 'react'
import { ChevronDown, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useLocale } from '../i18n'

export type SplitActionItem = {
  label: string
  onSelect: () => void
  icon?: ReactNode
  description?: string
  disabled?: boolean
  /** Destructive items render last, in the error colour, after a separator. */
  destructive?: boolean
}

/**
 * Primary state-dependent action + caret menu (Coolify split action, Render's
 * explicit deploy menu). Stop/Delete go last in red.
 */
export function SplitAction({
  label,
  onClick,
  icon,
  busy = false,
  disabled = false,
  items,
  variant = 'default',
}: {
  label: string
  onClick: () => void
  icon?: ReactNode
  busy?: boolean
  disabled?: boolean
  items: SplitActionItem[]
  variant?: 'default' | 'outline'
}) {
  const { t } = useLocale()
  const safe = items.filter((item) => !item.destructive)
  const danger = items.filter((item) => item.destructive)
  return (
    <div className="inline-flex items-stretch" data-slot="button-group">
      <Button
        type="button"
        size="sm"
        variant={variant}
        className="rounded-r-none"
        onClick={onClick}
        disabled={disabled || busy}
      >
        {busy ? <Loader2 className="animate-spin" data-icon="inline-start" aria-hidden /> : icon}
        {label}
      </Button>
      {items.length > 0 ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              type="button"
              size="icon-sm"
              variant={variant}
              className="rounded-l-none border-l border-l-black/15"
              aria-label={t('ui.moreActions')}
            >
              <ChevronDown aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-56">
            {safe.map((item) => (
              <DropdownMenuItem key={item.label} disabled={item.disabled} onSelect={item.onSelect}>
                {item.icon}
                <div className="flex flex-col">
                  <span>{item.label}</span>
                  {item.description ? <span className="text-xs text-fg-faint">{item.description}</span> : null}
                </div>
              </DropdownMenuItem>
            ))}
            {danger.length > 0 && safe.length > 0 ? <DropdownMenuSeparator /> : null}
            {danger.map((item) => (
              <DropdownMenuItem key={item.label} variant="destructive" disabled={item.disabled} onSelect={item.onSelect}>
                {item.icon}
                {item.label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  )
}
