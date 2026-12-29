/** The choices of the form. "other" is any crontab schedule. */
export type Every = 'quarter' | 'hour' | 'day' | 'week' | 'other'
export type Schedule = { every: Every; time: string; day: string; cron: string }

const two = (value: string) => value.padStart(2, '0')

export function readSchedule(cron: string): Schedule {
  const schedule: Schedule = { every: 'other', time: '03:00', day: '1', cron }
  if (!cron) return { ...schedule, every: 'day' }
  if (cron === '*/15 * * * *') return { ...schedule, every: 'quarter' }
  if (cron === '0 * * * *') return { ...schedule, every: 'hour' }
  const match = /^(\d{1,2}) (\d{1,2}) \* \* (\*|[0-7])$/.exec(cron)
  if (!match) return schedule
  const time = `${two(match[2])}:${two(match[1])}`
  if (match[3] === '*') return { ...schedule, every: 'day', time }
  return { ...schedule, every: 'week', time, day: match[3] === '7' ? '0' : match[3] }
}

export function writeSchedule({ every, time, day, cron }: Schedule): string {
  const [hour, minute] = time.split(':').map(Number)
  switch (every) {
    case 'quarter':
      return '*/15 * * * *'
    case 'hour':
      return '0 * * * *'
    case 'day':
      return time ? `${minute} ${hour} * * *` : ''
    case 'week':
      return time ? `${minute} ${hour} * * ${day}` : ''
    case 'other':
      return cron.trim()
  }
}

/** The time zone of this browser. */
export const hereZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'

export function timeIn(zone: string, value: string, locale: string): string {
  return new Date(value).toLocaleString(locale, { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', timeZone: zone })
}
