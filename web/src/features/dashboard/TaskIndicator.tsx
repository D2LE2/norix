import { useEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { Check, TriangleAlert } from 'lucide-react'
import { toast } from 'sonner'
import { cn } from 'cn'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { useLocale } from '../../shared/i18n'
import { changes } from '../../shared/lib/changes'
import { StatusBadge } from '../../shared/ui/StatusBadge'
import { listTasks, taskPath, taskPlace, taskStep, taskTitle, type Task } from './tasks'

const SEEN = 'norix-seen-tasks'
const DONE_MS = 5000

function readSeen(): string[] {
  try {
    const value: unknown = JSON.parse(window.localStorage.getItem(SEEN) ?? '[]')
    return Array.isArray(value) ? value.filter((id): id is string => typeof id === 'string') : []
  } catch {
    return []
  }
}

/** A build and its deployment have different ids, but they are one task for a person. */
const target = (task: Task) => task.target_id || task.kind
/** The page of the task, without the section. */
const page = (task: Task) => taskPath(task).replace(/\/(deployments|replica)$/, '')
const isOpen = (task: Task, pathname: string) => pathname === page(task) || pathname.startsWith(`${page(task)}/`)

/** Everything that is running, on every page (#626). It turns red when something fails, until somebody looks. */
export function TaskIndicator() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const [tasks, setTasks] = useState<Task[]>([])
  const [seen, setSeen] = useState(readSeen)
  const [done, setDone] = useState(false)
  const [open, setOpen] = useState(false)
  const latest = useRef({ t, apiError, navigate, pathname })
  useEffect(() => {
    latest.current = { t, apiError, navigate, pathname }
  })

  useEffect(() => {
    let timer: number | undefined
    let doneTimer: number | undefined
    let stopped = false
    let asking = false
    let again = false
    let before: Task[] | null = null

    function compare(now: Task[]) {
      const { t, apiError, navigate, pathname } = latest.current
      const active = new Set(now.filter((task) => !task.failed).map(target))
      const known = new Set(before?.map((task) => `${task.id} ${task.failed}`))
      const ended = (before ?? []).filter((task) => !task.failed && !active.has(target(task)))
      const failures = before ? now.filter((task) => task.failed && !known.has(`${task.id} true`)) : []
      before = now
      const failed = new Set(failures.map(target))
      const say = (task: Task, ok: boolean) => {
        if (isOpen(task, pathname)) return
        const path = taskPath(task)
        const action = task.kind === 'delete' ? undefined : { label: t('tasks.see'), onClick: () => navigate(path) }
        if (ok) toast.success(t('tasks.finished', { task: taskTitle(t, task) }), { action })
        else toast.error(t('tasks.failedToast', { task: taskTitle(t, task) }), { description: taskStep(t, task, apiError), action })
      }
      for (const task of failures) say(task, false)
      const good = ended.filter((task) => !failed.has(target(task)))
      for (const task of good) say(task, true)
      if (good.length) {
        setDone(true)
        window.clearTimeout(doneTimer)
        doneTimer = window.setTimeout(() => setDone(false), DONE_MS)
      }
    }

    async function look() {
      window.clearTimeout(timer)
      if (asking) {
        again = true
        return
      }
      asking = true
      if (!document.hidden) {
        try {
          const now = await listTasks()
          if (stopped) return
          compare(now)
          setTasks(now)
          // What failed before and is gone from the list may fail again.
          setSeen((ids) => {
            const kept = ids.filter((id) => now.some((task) => task.failed && task.id === id))
            return kept.length === ids.length ? ids : kept
          })
        } catch {
          // The page shows its own errors. Here the last list stays.
        }
      }
      asking = false
      if (stopped) return
      timer = window.setTimeout(() => void look(), again ? 0 : before?.some((task) => !task.failed) ? 3000 : 10000)
      again = false
    }

    void look()
    const now = () => void look()
    const unsubscribe = changes.subscribe(now)
    document.addEventListener('visibilitychange', now)
    return () => {
      stopped = true
      window.clearTimeout(timer)
      window.clearTimeout(doneTimer)
      unsubscribe()
      document.removeEventListener('visibilitychange', now)
    }
  }, [])

  // To open the page of a task that failed is to see it.
  const visited = tasks.filter((task) => task.failed && !seen.includes(task.id) && isOpen(task, pathname)).map((task) => task.id)
  if (visited.length) setSeen([...seen, ...visited])
  useEffect(() => {
    try {
      window.localStorage.setItem(SEEN, JSON.stringify(seen))
    } catch {
      /* storage unavailable */
    }
  }, [seen])

  const running = tasks.filter((task) => !task.failed)
  const failed = tasks.filter((task) => task.failed && !seen.includes(task.id))
  const list = [...running, ...failed]
  if (!list.length && !done && !open) return null

  const label = running.length
    ? [t(running.length === 1 ? 'tasks.runningOne' : 'tasks.running', { n: running.length }), failed.length ? t('tasks.withFailed', { n: failed.length }) : ''].join('')
    : failed.length
      ? t(failed.length === 1 ? 'tasks.failedOne' : 'tasks.failed', { n: failed.length })
      : t('tasks.allDone')
  const state = running.length ? 'running' : failed.length ? 'failed' : 'done'

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label={label}
          title={label}
          data-state-of-tasks={state}
          className={cn(
            'flex h-(--nx-control-height) shrink-0 items-center gap-2 rounded-full border border-[var(--nx-control-border)] bg-[var(--nx-control)] px-3 text-sm font-[650] text-fg hover:bg-accent',
            state === 'failed' && 'border-err text-err',
            state === 'done' && 'text-ok',
          )}
        >
          {state === 'running' ? <span className="nx-ring" aria-hidden /> : state === 'failed' ? <TriangleAlert className="size-4" aria-hidden /> : <Check className="size-4" aria-hidden />}
          <span className="tabular-nums">{state === 'done' ? t('tasks.done') : list.length}</span>
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" collisionPadding={16} className="max-h-[70vh] w-[min(368px,calc(100vw-32px))]">
        {list.length === 0 ? <p className="p-2 text-sm text-fg-dim">{t('tasks.allDone')}</p> : null}
        {list.map((task) => (
          <DropdownMenuItem key={task.id} asChild>
            <Link to={taskPath(task)} className="flex items-start gap-3">
              <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                <strong className="block text-sm font-[650] text-fg">{taskTitle(t, task)}</strong>
                {taskPlace(t, task) ? <span className="block text-xs text-fg-dim">{taskPlace(t, task)}</span> : null}
                <span className="line-clamp-3 text-xs text-fg-dim">{taskStep(t, task, apiError)}</span>
              </span>
              <StatusBadge
                status={task.failed ? 'failed' : 'running'}
                tone={task.failed ? 'err' : task.step === 'waiting' || task.step === 'node_offline' ? 'idle' : 'busy'}
                label={t(task.failed ? 'ui.status.failed' : task.step === 'waiting' || task.step === 'node_offline' ? 'tasks.queued' : 'tasks.now')}
              />
            </Link>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
