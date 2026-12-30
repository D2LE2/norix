import type { ReactNode } from 'react'
import { Valley } from './Valley'

/** Sign-in, the first account and the welcome: the only pages with the image (#733). */
export function Door({ children }: { children: ReactNode }) {
  return (
    <div className="relative isolate grid min-h-svh items-center px-4 py-8">
      <Valley />
      <main className="nx-door mx-auto flex w-full max-w-[26.5rem] flex-col gap-8">{children}</main>
    </div>
  )
}
