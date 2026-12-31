import { useEffect, useId, useState, type ReactNode } from 'react'
import { Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useLocale } from '../i18n'

/**
 * Destructive confirmation (Vercel/Heroku pattern): lists consequences and, when
 * `confirmText` is set, requires typing it. Focus starts in the input; the action
 * stays disabled until it matches.
 *
 * Every destructive action goes through here, so all of them keep the same contract (#292):
 * `onConfirm` only calls the API and lets it throw. An error is shown inside the dialog, which
 * stays open: behind it nobody can read it. On success it shows `success`, closes, and only
 * then runs `onDone` to navigate or reload.
 */
export function ConfirmDestructiveDialog({
  open,
  onOpenChange,
  title,
  description,
  consequences,
  confirmText,
  actionLabel,
  busyLabel,
  ready = true,
  onConfirm,
  success,
  onDone,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description?: ReactNode
  consequences?: string[]
  /** Resource name the user must type. Omit for low-risk confirmations. */
  confirmText?: string
  actionLabel: string
  busyLabel?: string
  /** False while something in `children` still has to be accepted. */
  ready?: boolean
  onConfirm: () => Promise<unknown>
  /** Say what really happened: many deletes are only accepted here and finish later. */
  success: string
  onDone?: () => Promise<unknown> | void
  children?: ReactNode
}) {
  const { t, apiError } = useLocale()
  const inputId = useId()
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!open) {
      setTyped('')
      setBusy(false)
      setError('')
    }
  }, [open])

  const matches = !confirmText || typed.trim() === confirmText
  const canRun = matches && ready && !busy
  async function run() {
    if (!canRun) return
    setBusy(true)
    setError('')
    try {
      await onConfirm()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
      return
    }
    toast.success(success)
    setBusy(false)
    onOpenChange(false)
    try {
      await onDone?.()
    } catch (cause) {
      // The action worked; only the reload failed. Do not report it as a failed delete.
      toast.error(apiError(cause))
    }
  }

  return (
    <AlertDialog open={open} onOpenChange={(next) => !busy && onOpenChange(next)}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          {description ? <AlertDialogDescription>{description}</AlertDialogDescription> : null}
        </AlertDialogHeader>
        {consequences && consequences.length > 0 ? (
          <div className="text-sm text-fg-dim">
            <p className="mb-1 font-medium text-fg">{t('ui.confirm.consequences')}</p>
            <ul className="list-disc space-y-1 pl-5">
              {consequences.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </div>
        ) : null}
        {children}
        {confirmText ? (
          <form
            className="flex flex-col gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              void run()
            }}
          >
            <label htmlFor={inputId} className="text-sm text-fg-dim">
              {(() => {
                const [before, after = ''] = t('ui.confirm.typeToConfirm').split('{name}')
                return (
                  <>
                    {before}
                    <code className="nx-mono rounded bg-hover px-1 py-1 text-fg">{confirmText}</code>
                    {after}
                  </>
                )
              })()}
            </label>
            <Input
              id={inputId}
              autoFocus
              autoComplete="off"
              spellCheck={false}
              value={typed}
              onChange={(event) => setTyped(event.target.value)}
              aria-invalid={typed.length > 0 && !matches}
            />
          </form>
        ) : null}
        {error ? (
          <p role="alert" className="rounded-lg bg-[color-mix(in_srgb,var(--nx-err)_10%,transparent)] px-3 py-2 text-sm text-err">
            {error}
          </p>
        ) : null}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>{t('ui.cancel')}</AlertDialogCancel>
          <Button type="button" variant="destructive" disabled={!canRun} onClick={() => void run()}>
            {busy ? <Loader2 className="animate-spin" data-icon="inline-start" aria-hidden /> : null}
            {busy && busyLabel ? busyLabel : actionLabel}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
