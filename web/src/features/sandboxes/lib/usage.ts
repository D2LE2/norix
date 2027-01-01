/** 35 min, or 12.4 h. */
export function duration(locale: string, seconds: number) {
  const short = seconds < 3600
  return `${(seconds / (short ? 60 : 3600)).toLocaleString(locale, { maximumFractionDigits: 1 })} ${short ? 'min' : 'h'}`
}

/** A name that starts like a formula would run in a spreadsheet. */
function cell(value: string | number) {
  if (typeof value === 'number') return String(Math.round(value * 1000) / 1000)
  return `"${value.replace(/^[=+\-@\t\r]/, "'$&").replaceAll('"', '""')}"`
}

export const usageCsv = (rows: (string | number)[][]) => rows.map((row) => `${row.map(cell).join(',')}\r\n`).join('')
