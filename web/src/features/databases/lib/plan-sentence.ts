import type { MessageKey, useLocale } from '../../../shared/i18n'
import { weekday, type BackupPlan } from './backup-schedule'

export function planSentence(plan: BackupPlan, t: ReturnType<typeof useLocale>['t'], locale: string, off: MessageKey = 'databases.plan.offText'): string {
  switch (plan.every) {
    case 'off':
      return t(off)
    case 'hour':
      return t('databases.plan.hourText')
    case 'day':
      return t('databases.plan.dayText', { time: plan.time })
    case 'week':
      return t('databases.plan.weekText', { day: weekday(plan.day, locale), time: plan.time })
    case 'custom':
      return t('databases.plan.customText', { cron: plan.cron })
  }
}
