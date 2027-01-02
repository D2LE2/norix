// Runs pieces of JavaScript one after the other, with the variables of before (#438). Norix puts it in a sandbox.
//
// node --expose-internals kernel.mjs <folder> <name>: as kernel.py. The socket is in another thread, so a loop without
// end can be stopped.
import fs from 'node:fs'
import net from 'node:net'
import path from 'node:path'
import { createRequire } from 'node:module'
import { PassThrough } from 'node:stream'
import util from 'node:util'
import vm from 'node:vm'
import { Worker, isMainThread, parentPort, workerData } from 'node:worker_threads'

const [folder, name] = process.argv.slice(2)
const socket = path.join(folder, `${name}.sock`)
const LARGEST = 5 << 20

if (!isMainThread) {
  // One at a time: the others wait.
  const waiting = []
  let now = null
  const next = () => {
    if (now || !waiting.length) return
    now = waiting.shift()
    if (now.connection.destroyed) {
      now = null
      return next()
    }
    parentPort.postMessage({ code: now.code })
  }
  parentPort.on('message', (event) => {
    if (!now) return
    now.connection.write(JSON.stringify(event) + '\n')
    if (!event.done) return
    now.ended = true
    now.connection.end()
    now = null
    next()
  })
  const serve = () => {
    const server = net.createServer((connection) => {
      let text = ''
      const mine = { connection, code: '', ended: false }
      connection.setEncoding('utf8')
      connection.on('error', () => {})
      connection.on('data', (part) => {
        text += part
        const end = text.indexOf('\n')
        if (end < 0 || mine.code) return
        try {
          mine.code = JSON.parse(text.slice(0, end)).code || ' '
        } catch {
          return connection.destroy()
        }
        waiting.push(mine)
        next()
      })
      connection.on('close', () => {
        if (now !== mine || mine.ended) return
        process.kill(process.pid, 'SIGINT')
        // It does not listen. The next piece of code starts again, and says so.
        setTimeout(() => { if (now === mine) process.kill(process.pid, 'SIGKILL') }, 5000)
      })
    })
    server.listen(socket, () => {
      fs.chmodSync(socket, 0o600)
      fs.writeFileSync(path.join(folder, `${name}.pid`), String(process.pid))
    })
  }
  const other = net.connect(socket)
  other.on('connect', () => process.kill(process.pid, 'SIGKILL')) // Another one was faster.
  other.on('error', () => { fs.rmSync(socket, { force: true }); serve() })
  void workerData
} else {
  const worker = new Worker(new URL(import.meta.url), { argv: process.argv.slice(2) })
  const say = (event) => worker.postMessage(event)
  for (const [stream, kind] of [[process.stdout, 'stdout'], [process.stderr, 'stderr']]) {
    const decoder = new TextDecoder()
    stream.write = (part, encoding, done) => {
      say({ [kind]: typeof part === 'string' ? part : decoder.decode(part, { stream: true }) })
      const callback = typeof encoding === 'function' ? encoding : done
      if (callback) process.nextTick(callback)
      return true
    }
  }
  process.on('uncaughtException', (error) => say({ stderr: util.inspect(error) + '\n' }))
  process.on('unhandledRejection', (error) => say({ stderr: util.inspect(error) + '\n' }))
  let interrupt = () => {}
  process.on('SIGINT', () => interrupt())

  const describe = (value) => {
    const data = { 'text/plain': util.inspect(value, { maxArrayLength: 1000, maxStringLength: 100000 }) }
    if (typeof value === 'object' && value !== null) {
      try {
        const text = JSON.stringify(value)
        if (text && text.length <= LARGEST) data['application/json'] = text
      } catch { /* It has itself inside. */ }
    }
    return data
  }
  const table = (value) => {
    if (!Array.isArray(value) || !value.length || !value.every((row) => row && typeof row === 'object' && !Array.isArray(row))) return null
    const columns = [...new Set(value.slice(0, 1000).flatMap((row) => Object.keys(row)))].slice(0, 200)
    const plain = (cell) => (cell === undefined || cell === null ? null : ['string', 'boolean'].includes(typeof cell) || Number.isFinite(cell) ? cell : util.inspect(cell))
    return { columns, rows: value.slice(0, 1000).map((row) => columns.map((column) => plain(row[column]))), index: [], totalRows: value.length, totalColumns: columns.length }
  }
  // display(value), or display({ 'image/png': buffer }).
  const display = (value) => {
    const formats = value && typeof value === 'object' && Object.keys(value).length && Object.keys(value).every((key) => /^(image|text|application)\/[\w.+-]+$/.test(key))
    const data = formats ? Object.fromEntries(Object.entries(value).map(([key, it]) => [key, typeof it === 'string' ? it : it instanceof Uint8Array ? Buffer.from(it).toString('base64') : JSON.stringify(it)])) : describe(value)
    say({ output: { data, table: formats ? null : table(value), result: false } })
  }

  globalThis.display = display
  globalThis.require = createRequire(path.join(process.cwd(), 'code.js'))

  // `await` outside of a function, as the console of Node does it.
  let withAwait = () => null
  try {
    withAwait = globalThis.require('internal/repl/await').processTopLevelAwait
  } catch { /* Another version of Node, without it. */ }
  const evaluate = async (code, filename) => {
    const run = (text) => new vm.Script(text, { filename, importModuleDynamically: vm.constants?.USE_MAIN_CONTEXT_DEFAULT_LOADER }).runInThisContext({ breakOnSigint: true })
    const waits = /\bawait\b/.test(code) ? withAwait(code) : null
    if (!waits) return run(code)
    const answer = await run(waits)
    return answer && typeof answer === 'object' && 'value' in answer ? answer.value : answer
  }

  // What a module can do and a line of the REPL cannot.
  const translate = (code) => code
    .replace(/^import\s+\*\s+as\s+(\w+)\s+from\s+(['"][^'"]+['"]);?/gm, 'var $1 = await import($2)')
    .replace(/^import\s+(\w+)\s*,\s*\{([^}]*)\}\s+from\s+(['"][^'"]+['"]);?/gm, (_, one, names, from) => `var {default: ${one}, ${names.replace(/\bas\b/g, ':')}} = await import(${from})`)
    .replace(/^import\s+\{([^}]*)\}\s+from\s+(['"][^'"]+['"]);?/gm, (_, names, from) => `var {${names.replace(/\s+as\s+/g, ': ')}} = await import(${from})`)
    .replace(/^import\s+(\w+)\s+from\s+(['"][^'"]+['"]);?/gm, 'var {default: $1} = await import($2)')
    .replace(/^import\s+(['"][^'"]+['"]);?/gm, 'await import($1)')
    // The same piece can run twice.
    .replace(/^(const|let)\s/gm, 'var ')

  let count = 0
  worker.on('message', ({ code }) => {
    const started = performance.now()
    let ended = false
    const end = (error, value) => {
      if (ended) return
      ended = true
      interrupt = () => {}
      if (error) {
        const stack = String(error?.stack ?? '').split('\n').filter((line) => !/node:|kernel\.mjs/.test(line)).join('\n')
        say({ error: { name: error?.name ?? 'Error', value: String(error?.message ?? util.inspect(error)), traceback: stack } })
      } else if (value !== undefined && !code.trimEnd().endsWith(';')) {
        say({ output: { data: describe(value), table: table(value), result: true } })
      }
      say({ done: { count, milliseconds: Math.round(performance.now() - started) } })
    }
    count += 1
    interrupt = () => end(Object.assign(new Error('it was interrupted'), { name: 'Interrupted', stack: '' }))
    evaluate(translate(code), `code-${count}`).then((value) => end(null, value), (error) => end(error ?? new Error('undefined')))
  })
}
