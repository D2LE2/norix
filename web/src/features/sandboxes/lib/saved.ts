import type { SandboxTemplate } from '../../../gen/v1/sandbox_pb'
import type { TFn } from '../../../shared/i18n'
import type { StatusTone } from '../../../shared/ui/StatusBadge'
import { templateName, timeLeft } from './sandbox'

/** The versions of a template, the newest first, and the one that a sandbox starts from. */
export type Template = { key: string; newest: SandboxTemplate; usable?: SandboxTemplate; versions: SandboxTemplate[] }

export function groupTemplates(all: SandboxTemplate[]): Template[] {
  const keys = new Set(all.map((item) => `${item.projectId}/${item.name}`))
  return [...keys].map((key) => {
    const versions = all.filter((item) => `${item.projectId}/${item.name}` === key).sort((a, b) => b.version - a.version)
    return { key, versions, newest: versions[0], usable: versions.find((item) => item.state === 'ready') }
  })
}

/** Its output has each step before it runs, after a "$". 0: none has started. */
export function stepOf({ log, steps }: Pick<SandboxTemplate, 'log' | 'steps'>): number {
  let step = 0
  for (const line of log.split('\n')) {
    if (step < steps.length && line === `$ ${steps[step].split('\n')[0]}`) step++
  }
  return step
}

export function templateState(t: TFn, template: SandboxTemplate): { tone: StatusTone; label: string } {
  if (template.state === 'ready') return { tone: 'ok', label: t('saved.ready') }
  if (template.state === 'failed') return { tone: 'err', label: t('saved.failed') }
  const n = stepOf(template)
  return { tone: 'busy', label: n ? t('saved.step', { n, total: template.steps.length }) : t('saved.building') }
}

export const IMAGE = 'image:'
export const baseName = (t: TFn, base: string) => (base.startsWith(IMAGE) ? base.slice(IMAGE.length) : templateName(t, base))

/** When it is deleted: in 29 days. */
export function endsIn(t: TFn, expiresAt: bigint) {
  const { key, n } = timeLeft(expiresAt)
  return key === 'sandboxes.leftNow2' ? t('saved.in.now') : t(key === 'sandboxes.leftDays2' ? 'saved.in.days' : key === 'sandboxes.leftHours2' ? 'saved.in.h' : 'saved.in.min', { n })
}
