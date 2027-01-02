// Gives a piece of code to the kernel and shows its answer (#438). As client.py.
import fs from 'node:fs'
import net from 'node:net'
import path from 'node:path'

const [folder, name, mark] = process.argv.slice(2)
if (mark === 'stop') {
  try {
    process.kill(Number(fs.readFileSync(path.join(folder, `${name}.pid`), 'utf8')), 'SIGKILL')
  } catch { /* It is not there. */ }
  for (const end of ['.pid', '.sock']) fs.rmSync(path.join(folder, name + end), { force: true })
  process.exit(0)
}
const code = mark === 'look' ? '' : fs.readFileSync(0, 'utf8')
const write = (number, text) => {
  let data = Buffer.from(text)
  while (data.length) {
    try {
      data = data.subarray(fs.writeSync(number, data))
    } catch (error) {
      if (error.code !== 'EAGAIN') throw error
    }
  }
}
let text = ''
let files = 0
let done = false
const kernel = net.connect(path.join(folder, `${name}.sock`))
kernel.setEncoding('utf8')
kernel.on('error', () => process.exit(done ? 0 : kernel.bytesRead ? 98 : 97))
kernel.on('connect', () => mark === 'look' ? process.exit(0) : kernel.write(JSON.stringify({ code }) + '\n'))
kernel.on('data', (part) => {
  const lines = (text + part).split('\n')
  text = lines.pop()
  for (let line of lines) {
    const event = JSON.parse(line)
    if ('stdout' in event) write(1, event.stdout)
    else if ('stderr' in event) write(2, event.stderr)
    else {
      done = 'done' in event
      if (line.length > 8192) {
        files += 1
        fs.writeFileSync(path.join(folder, `${mark}-${files}`), line)
        line = JSON.stringify({ file: `${mark}-${files}` })
      }
      write(1, `\x1b]7777;${mark};${Buffer.from(line).toString('base64')}\x07`)
    }
  }
})
kernel.on('close', () => process.exit(done ? 0 : 98))
