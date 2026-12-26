// Fails when the panel downloads too much before the first page (#380). Run it after `npm run build`.
import { readFileSync, readdirSync } from 'node:fs'
import { gzipSync } from 'node:zlib'

const MAX_FILE = 500_000 // bytes of the largest file that loads at the start
const MAX_START = 770_000 // all of them together
const LATER = ['NodeShellPanel', 'AgentMetricsChart', 'routes'] // must have their own file

const html = readFileSync('dist/index.html', 'utf8')
const start = [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.js)"/g)].map(([, file]) => file)
const sizes = start.map((file) => ({ file, bytes: readFileSync(`dist/${file}`) }))
const total = sizes.reduce((sum, { bytes }) => sum + bytes.length, 0)
const gzip = sizes.reduce((sum, { bytes }) => sum + gzipSync(bytes).length, 0)
for (const { file, bytes } of sizes) console.log(`${(bytes.length / 1000).toFixed(0).padStart(6)} kB  ${file}`)
console.log(`${(total / 1000).toFixed(0).padStart(6)} kB  at the start (${(gzip / 1000).toFixed(0)} kB compressed)`)

const files = readdirSync('dist/assets')
const problems = [
  !start.length && 'no JavaScript found in dist/index.html',
  ...sizes.filter(({ bytes }) => bytes.length > MAX_FILE).map(({ file }) => `${file} is larger than ${MAX_FILE / 1000} kB`),
  total > MAX_START && `the start is larger than ${MAX_START / 1000} kB`,
  ...LATER.filter((name) => !files.some((file) => file.startsWith(`${name}-`)) || start.some((file) => file.includes(`/${name}-`)))
    .map((name) => `${name} loads at the start: import it with lazy()`),
].filter(Boolean)
if (problems.length) {
  console.error(problems.join('\n'))
  process.exit(1)
}
