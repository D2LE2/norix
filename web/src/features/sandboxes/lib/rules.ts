import type { SandboxPolicy } from '../../../gen/v1/sandbox_pb'
import type { MessageKey, TFn } from '../../../shared/i18n'
import { templateName } from './sandbox'

/** What the rules of the organization said no to (control-plane/internal/db/sandbox_policies.go). */
export type RuleProblem = { what: string; state: 'askable' | 'asked' | 'refused' | 'closed' }

function partText(t: TFn, part: string): string {
  if (part.startsWith('the isolation')) return t('rule.isolation')
  if (/^the internet can be deny/.test(part)) return t('rule.none')
  if (part.startsWith('the internet can be') || part.includes('is most of the internet')) return t('rule.all')
  const template = / is not one of the templates/.exec(part)
  if (template) return t('rule.template', { name: part.slice(0, template.index) })
  const address = /^(\S+) is not one of the addresses/.exec(part)
  return address ? t('rule.address', { name: address[1] }) : t('rule.other')
}

/** `null`: the error is about something else. */
export function ruleProblem(t: TFn, cause: unknown): RuleProblem | null {
  const text = (cause instanceof Error ? cause.message : '').replace(/^\[[a-z_]+\] /, '')
  const found = /^the rules of the organization do not permit it(, and an owner said no)?: (.*?)(?:\. An owner can accept it(.*))?$/.exec(text)
  if (!found) return null
  const [, no, parts, can] = found
  return {
    what: [...new Set(parts.split('; ').map((part) => partText(t, part)))].join(', '),
    state: no ? 'refused' : can === undefined ? 'closed' : can.startsWith(' (request') ? 'asked' : 'askable',
  }
}

const LEVELS: Record<string, MessageKey> = { 'require-microvm': 'sandboxes.iso.microvm', 'require-gvisor': 'sandboxes.iso.gvisor', 'best-available': 'sandboxes.iso.best', 'allow-container': 'sandboxes.tier.container' }

/** A request says "python, require-gvisor, internet restricted pypi.org:443". */
export function wantsText(t: TFn, wants: string): string {
  const [, template, isolation, mode, addresses] = /^(.*), (\S+), internet (\S+) ?(.*)$/.exec(wants) ?? []
  if (!template) return wants
  const internet = mode === 'open' ? t('rules.wants.all') : addresses ? t('rules.wants.some', { addresses }) : t('rules.wants.nothing')
  return [templateName(t, template), LEVELS[isolation] ? t(LEVELS[isolation]) : isolation, internet].join(' · ')
}

/** The least isolation for a project: the rules of everybody count, and its own too. */
export function leastIsolation(policies: SandboxPolicy[], projectId: string) {
  const asked = policies.filter((item) => !item.projectId || item.projectId === projectId).map((item) => item.isolation)
  return ['require-microvm', 'require-gvisor'].find((item) => asked.includes(item)) ?? ''
}
