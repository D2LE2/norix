export type UsagePeak = { at: number; value: number }

/** The last hour of an app or of a database (internal/db/app_usage.go). The memory is in bytes. */
export type Usage = {
  /** null: nobody measured it in the last minutes. */
  now: {
    cpu: number
    cpu_node: string
    memory: number
    /** 0: without a limit. */
    memory_limit: number
    memory_node: string
    node_memory: number
  } | null
  /** One for each minute with measures, the oldest first. */
  points: { at: number; cpu: number; memory: number }[]
  cpu_peak: UsagePeak | null
  memory_peak: UsagePeak | null
  /** A node whose agent does not measure yet. */
  old_node: { id: string; name: string } | null
  /** Only for a Compose app: each service, with all its containers. One that is stopped is not here. */
  services?: { name: string; cpu: number; memory: number; /** 0: without a limit. */ memory_limit: number }[]
  /** The node of the app with less memory that nobody reserved. */
  room: { node: string; free_mb: number } | null
}

const MB = 1024 * 1024

export function megabytes(mb: number, locale: string) {
  const [value, unit] = mb >= 1024 ? [mb / 1024, 'GB'] : [mb, 'MB']
  return `${value.toLocaleString(locale, { maximumFractionDigits: unit === 'GB' ? 1 : 0 })} ${unit}`
}

export const bytes = (value: number, locale: string) => megabytes(value / MB, locale)

/** An app at rest uses less than 1 %, and that is not a zero. */
export const percent = (value: number, locale: string) => `${value.toLocaleString(locale, { maximumFractionDigits: value < 10 ? 1 : 0 })} %`

/** The top of the graph of the processor: the first one where the line fits. */
export const cpuScale = (highest: number) => [5, 10, 25, 50].find((top) => highest <= top) ?? 100

/** From here it can reach the limit at any moment. An app without a limit has none to reach. */
export const memoryLow = (used: number, limit: number) => limit > 0 && used >= limit * 0.9

const SIZES = [128, 256, 512, 768, 1024, 1536, 2048, 3072, 4096, 6144, 8192, 12288, 16384, 24576, 32768, 49152, 65536]

const DATABASE_SIZES = [0, 256, 512, 768, 1024, 2048, 4096]

/** For a database, in MB. 0: without a limit. It can have another one, from the API. */
export const databaseSizes = (current: number) => [...new Set([...DATABASE_SIZES, current])].sort((a, b) => a - b)

/** With less than a tenth free it would start again. The panel has the same rule. */
export const fitsIn = (mb: number, used: number) => !mb || mb * MB >= used * 1.1

/** The first size that is larger than its limit, and where what it uses fits. 0: none. */
export const firstDatabaseSize = (limit: number, used: number) => DATABASE_SIZES.find((mb) => mb > limit && fitsIn(mb, used)) ?? 0

/** The sizes after the one that it has, in MB. The first one is the proposal. */
export function nextSizes(mb: number) {
  const larger = SIZES.filter((size) => size > mb).slice(0, 6)
  return larger.length ? larger : [mb * 2]
}
