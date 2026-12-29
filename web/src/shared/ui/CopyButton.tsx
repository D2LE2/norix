import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useLocale } from '../i18n'

export function CopyButton({ value, label }: { value: string; label?: string }) {
  const { t } = useLocale()
  const [done, setDone] = useState(false)
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-xs"
      aria-label={done ? t('ui.copied') : label ?? t('ui.copy')}
      title={done ? t('ui.copied') : label ?? t('ui.copy')}
      onClick={() => {
        void navigator.clipboard?.writeText(value).then(() => {
          setDone(true)
          window.setTimeout(() => setDone(false), 1500)
        })
      }}
    >
      {done ? <Check className="text-ok" aria-hidden /> : <Copy aria-hidden />}
    </Button>
  )
}
