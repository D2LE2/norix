import { useState, type ComponentProps } from 'react'
import { Input } from '@/components/ui/input'
import { useLocale } from '../i18n'

/** A password that the person can look at, and so does not have to write twice. */
export function PasswordInput(props: Omit<ComponentProps<typeof Input>, 'type'>) {
  const { t } = useLocale()
  const [shown, setShown] = useState(false)
  return (
    <div className="flex gap-2">
      <Input {...props} type={shown ? 'text' : 'password'} spellCheck={false} autoCapitalize="none" className="min-w-0 flex-1" />
      <button type="button" className="shrink-0 rounded-md px-2 text-sm font-medium text-brand-text hover:underline" onClick={() => setShown(!shown)}>
        {t(shown ? 'auth.hide' : 'auth.show')}
      </button>
    </div>
  )
}
