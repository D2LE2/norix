import { useCallback, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import '../../../shared/i18n/requests'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { opsFetch } from '../../ops/services/ops-api'
import { requests, type ExampleApp, type Request } from '../lib/requests'

/** What to ask an assistant, ready to copy (#822). `canChange`: one of them can change things. */
export function Requests({ canChange }: { canChange: boolean }) {
  const { t } = useLocale()
  const [apps, setApps] = useState<ExampleApp[] | null>(null)
  const refresh = useCallback(async () => {
    // Without the names there are still questions.
    await opsFetch<{ apps: ExampleApp[] }>('/assistants/examples').then((found) => setApps(found.apps), () => setApps((before) => before ?? []))
  }, [])
  useRefresh(refresh, 30_000)
  if (!apps) return null
  const { look, change } = requests(apps)
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <List title={t('requests.look')} hint={t('requests.lookHint')} items={look} />
      {change.length ? <List title={t('requests.change')} hint={t(canChange ? 'requests.changeHint' : 'requests.changeNeeds')} items={change} /> : null}
    </div>
  )
}

function List({ title, hint, items }: { title: string; hint: string; items: Request[] }) {
  const { t } = useLocale()
  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('requests.cannotCopy'))
    }
  }
  return (
    <LayerCard flush title={title} description={hint}>
      <ul className="divide-y divide-[var(--nx-divider)]">
        {items.map((item) => {
          const text = t(item.text, { name: item.app ?? '' })
          return (
            <li key={item.text} className="flex items-center justify-between gap-4 px-(--nx-pad) py-3 text-sm">
              <span className="min-w-0 [overflow-wrap:anywhere]">{text}</span>
              <Button type="button" size="sm" variant="outline" aria-label={t('requests.copy', { text })} onClick={() => void copy(text)}>{t('ui.copy')}</Button>
            </li>
          )
        })}
      </ul>
    </LayerCard>
  )
}
