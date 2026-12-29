import { lazy, Suspense, type ComponentProps } from 'react'
import { Skeleton } from '@/components/ui/skeleton'
import type { NodeShellPanel as Panel } from './NodeShellPanel'

const Terminal = lazy(() => import('./NodeShellPanel').then((m) => ({ default: m.NodeShellPanel })))

/** The terminal is 290 kB: it arrives when somebody opens it (#380). */
export function NodeShellPanel(props: ComponentProps<typeof Panel>) {
  return (
    <Suspense fallback={<Skeleton className="h-64 w-full" />}>
      <Terminal {...props} />
    </Suspense>
  )
}
