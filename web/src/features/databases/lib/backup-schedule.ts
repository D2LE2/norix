/** The choices of the form. "custom" is any other crontab schedule, which only the API can set. */
export type BackupEvery = 'off' | 'hour' | 'day' | 'week' | 'custom'

export type BackupPlan = { every: BackupEvery; time: string; day: string; cron: string }

const two = (value: string | number) => String(value).padStart(2, '0')

/** Reads five fields of crontab in UTC. */
export function parseSchedule(cron: string): BackupPlan {
  const plan: BackupPlan = { every: 'custom', time: '03:00', day: '1', cron }
  if (!cron) return { ...plan, every: 'off' }
  if (cron === '0 * * * *') return { ...plan, every: 'hour' }
  const match = /^(\d{1,2}) (\d{1,2}) \* \* (\*|[0-7])$/.exec(cron)
  if (!match) return plan
  const time = `${two(match[2])}:${two(match[1])}`
  if (match[3] === '*') return { ...plan, every: 'day', time }
  return { ...plan, every: 'week', time, day: match[3] === '7' ? '0' : match[3] }
}

export function toSchedule({ every, time, day, cron }: BackupPlan): string {
  const [hour, minute] = time.split(':').map(Number)
  switch (every) {
    case 'off':
      return ''
    case 'hour':
      return '0 * * * *'
    case 'day':
      return `${minute} ${hour} * * *`
    case 'week':
      return `${minute} ${hour} * * ${day}`
    case 'custom':
      return cron
  }
}

/** "03:00" in UTC, as the clock of this browser shows it today. */
export function localTime(utc: string, locale: string): string {
  const [hour, minute] = utc.split(':').map(Number)
  const date = new Date()
  date.setUTCHours(hour, minute, 0, 0)
  return date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
}

/** Name of a day of the week, 0 = Sunday. */
export function weekday(day: string, locale: string): string {
  // 4 January 2026 was a Sunday.
  return new Date(Date.UTC(2026, 0, 4 + Number(day))).toLocaleDateString(locale, { weekday: 'long', timeZone: 'UTC' })
}
