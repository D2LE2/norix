import type { ReactNode } from 'react'
import { Copy } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { useLocale } from '../../../shared/i18n'

export function Fact({ name, wide, children }: { name: string; wide?: boolean; children: ReactNode }) {
  return (
    <div className={wide ? 'min-w-0 sm:col-span-full' : 'min-w-0'}>
      <dt className="text-fg-dim">{name}</dt>
      <dd className="mt-1 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  )
}

function useCopy(text: string) {
  const { t } = useLocale()
  return async () => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('nodes.new.copyFailed'))
    }
  }
}

export function Copyable({ text, label }: { text: string; label: string }) {
  const copy = useCopy(text)
  return (
    <span className="flex items-center gap-1">
      <code className="nx-mono min-w-0">{text}</code>
      <Button type="button" size="icon-sm" variant="ghost" aria-label={label} onClick={() => void copy()}><Copy aria-hidden /></Button>
    </span>
  )
}

export function CopyButton({ text, label, main }: { text: string; label: string; main?: boolean }) {
  const copy = useCopy(text)
  return <Button type="button" variant={main ? 'default' : 'outline'} onClick={() => void copy()}><Copy data-icon="inline-start" aria-hidden />{label}</Button>
}
