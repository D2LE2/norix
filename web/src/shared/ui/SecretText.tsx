import { Copy } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { useLocale } from '../i18n'

/** Something that the panel shows only once, with a button to copy it. */
export function SecretText({ value, testId }: { value: string; testId: string }) {
  const { t } = useLocale()
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <pre data-testid={testId} className="nx-mono rounded-lg bg-[var(--nx-well)] px-4 py-3 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">{value}</pre>
      <Button
        type="button"
        className="self-start"
        onClick={() => {
          // Without HTTPS a browser has no clipboard; the text is on the screen.
          if (!navigator.clipboard) return void toast.error(t('nodes.new.copyFailed'))
          navigator.clipboard.writeText(value).then(() => toast.success(t('common.copied')), () => toast.error(t('nodes.new.copyFailed')))
        }}
      >
        <Copy data-icon="inline-start" aria-hidden />{t('ui.copy')}
      </Button>
    </div>
  )
}
