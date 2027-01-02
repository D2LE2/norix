import { readFileSync } from 'node:fs'
import { expect, test, type Page, type WebSocketRoute } from '@playwright/test'
import { connectPost, ensureSessionToken, fullStackEnabled, signedIn } from './helpers'
import { looksGood } from './looks'
import { answer, button, main, more, open, refuse, SANDBOX, sent, top, VM, type Options } from './sandbox-page'
import { PAGES } from './sample'

/** Sandboxes (#415) and their coding agents (#647), from the panel. */
/** The other side of the terminal, by hand. */
async function terminal(page: Page) {
  const opened: { socket: WebSocketRoute; first: string; keys: string }[] = []
  await page.routeWebSocket(/\/terminal$/, (socket) => {
    const it = { socket, first: '', keys: '' }
    opened.push(it)
    socket.onMessage((message) => {
      if (typeof message === 'string') it.first ||= message
      else it.keys += message.toString()
    })
  })
  return opened
}

test('the list says the state, the reason of a failure and what a container is not for', async ({ page }) => {
  await open(page, PAGES.sandboxes)
  await expect(page.getByRole('row', { name: /try-script/ })).toContainText('gVisor on fra-1')
  await expect(page.getByRole('row', { name: /try-script/ })).toContainText('41 min left')
  await expect(page.getByRole('row', { name: /helper/ })).toContainText('Aider')
  await expect(page.getByRole('row', { name: /report/ })).toContainText('Do not use it for code that you do not trust')
  await expect(page.getByRole('row', { name: /old/ })).toContainText('It wrote more than its disk.')
})

test('a sandbox for code is created after correcting an address, and opens its terminal', async ({ page }) => {
  await open(page, PAGES.sandboxes, { sandbox: {} })
  await button(page, 'New sandbox').click()
  const form = page.getByRole('dialog')
  await expect(form.getByRole('status')).toHaveText('It will be on fra-1, isolated with gVisor.')
  await form.getByLabel('Name').fill('lab')
  await form.getByLabel('Only these addresses').check()
  await form.getByRole('button', { name: 'Create' }).click()
  await expect(form.getByRole('alert')).toHaveText('Write at least one address.')
  await form.getByLabel('Addresses, one in each line').fill('10.0.0.1\npypi.org:443')
  await form.getByText('More options').click()
  await form.getByLabel('Secrets, one in each line').fill('TOKEN=abc=1')
  await refuse(page, 'CreateSandbox', 'invalid sandbox: 10.0.0.1 is in a private network: open one address with its port, such as 192.168.1.20:11434')
  await form.getByRole('button', { name: 'Create' }).click()
  await expect(form.getByRole('alert')).toContainText('10.0.0.1 is in a private network')
  await form.getByLabel('Addresses, one in each line').fill('pypi.org:443')
  await answer(page, 'CreateSandbox', { sandbox: SANDBOX })
  const created = sent(page, 'CreateSandbox')
  await form.getByRole('button', { name: 'Create' }).click()
  expect(await created).toEqual({ doNotAsk: true, projectId: 'p1', name: 'lab', template: 'python', ttlSeconds: 3600, cpu: 1, egressMode: 'restricted', egressAllow: ['pypi.org:443'], secrets: { TOKEN: 'abc=1' } })
  await expect(page).toHaveURL(/\/sandboxes\/sb1$/)
  await expect(page.getByTestId('sandbox-terminal')).toContainText('python main.py')
})

test('without gVisor, or without a node, it says so before creating', async ({ page }) => {
  await open(page, PAGES.sandboxes, { answers: { GetSandboxPlace: { nodeName: 'fra-1', tier: 'container' } } })
  await button(page, 'New sandbox').click()
  const form = page.getByRole('dialog')
  await expect(form.getByRole('status')).toContainText('No node has gVisor.')
  await form.getByLabel('A coding agent').check()
  await expect(form).toContainText('without gVisor it is less separate from your server')
  await expect(form).not.toContainText('It cannot touch your server')
  await page.keyboard.press('Escape')
  await refuse(page, 'GetSandboxPlace', 'no node can run sandboxes now: connect a server with Docker in Nodes, or resume one that is paused', 'failed_precondition')
  await button(page, 'New sandbox').click()
  await form.getByLabel('Name').fill('lab')
  await expect(form.getByRole('status')).toContainText('No node can run sandboxes now.')
  await expect(form.getByRole('button', { name: 'Create' })).toBeDisabled()
})

test('a coding agent: only its fields, its key, and its installation is seen and tried again', async ({ page }) => {
  await open(page, PAGES.sandboxes, { sandbox: { agent: 'aider', agentPending: true, template: 'agent:aider' } })
  const opened = await terminal(page)
  await button(page, 'New sandbox').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('A coding agent').check()
  await expect(form.getByText('It starts with')).toHaveCount(0)
  await expect(form).toContainText('0.86.2 · Apache-2.0')
  await form.getByLabel('Name').fill('helper')
  await expect(form.getByRole('combobox', { name: 'Model' })).toHaveText('Anthropic')
  await expect(form.getByLabel('Key of the model')).toHaveCount(0)
  await expect(form).toContainText('It cannot touch your server or see the key of the model.')
  await expect(form.getByLabel('It is deleted in')).toHaveText('1 day')
  await answer(page, 'CreateSandbox', { sandbox: SANDBOX })
  const created = sent(page, 'CreateSandbox')
  await form.getByRole('button', { name: 'Create and open' }).click()
  expect(await created).toEqual({ doNotAsk: true, projectId: 'p1', name: 'helper', agent: 'aider', ttlSeconds: 86400, cpu: 1, egressAllow: ['github.com:443'], modelId: 'm1' })

  await expect(main(page)).toContainText('The first time it installs the agent here.')
  await expect.poll(() => opened.length).toBe(1)
  await expect.poll(() => opened[0].first).toContain('"session":"panel-')
  opened[0].socket.send(Buffer.from('Installing Aider 0.86.2.\r\n'))
  await expect(page.getByTestId('sandbox-terminal')).toContainText('Installing Aider 0.86.2.')
  opened[0].socket.send(JSON.stringify({ error: 'Aider could not be installed (code 100). Open the terminal again to try it again', code: 'failed_precondition' }))
  await expect(main(page).getByRole('alert')).toHaveText('Aider could not be installed (code 100). What it wrote is above.')
  await expect(page.getByTestId('sandbox-terminal')).toContainText('Installing Aider 0.86.2.')
  await button(page, 'Try again').click()
  await expect.poll(() => opened.length).toBe(2)
})

test('the terminal sends keys, says when it was cut, and comes back to the same one', async ({ page }) => {
  await open(page, PAGES.projects, { sandbox: {} })
  const opened = await terminal(page)
  await page.goto('/sandboxes/sb1')
  await expect.poll(() => opened[0]?.first).toContain('session')
  opened[0].socket.send(JSON.stringify({ session: 'x', at: 0 }))
  await expect(page.getByRole('textbox', { name: 'Terminal of lab' })).toBeFocused()
  await page.keyboard.type('ls\n')
  await expect.poll(() => opened[0].keys).toBe('ls\r')
  await opened[0].socket.close()
  await expect(main(page).getByRole('alert')).toHaveText('The connection was cut. Its program goes on.')
  await button(page, 'Try again').click()
  await expect.poll(() => opened[1]?.first).toContain('session')
  expect(JSON.parse(opened[1].first).session).toBe(JSON.parse(opened[0].first).session)
  opened[1].socket.send(JSON.stringify({ session: 'x', at: 0 }))
  opened[1].socket.send(JSON.stringify({ exit: 0 }))
  await expect(main(page)).toContainText('The terminal ended.')
  await expect(button(page, 'Open it again')).toBeVisible()
})

test('files: folders, upload, replace, download and delete', async ({ page }) => {
  await open(page, PAGES['sandbox-files'])
  const files: string[] = []
  await page.route('**/api/sandboxes/sb1/files?**', (route) => {
    const request = route.request()
    const query = new URL(request.url()).searchParams
    files.push(`${request.method()} ${query.get('path')} ${request.postData() ?? ''}${query.has('new') ? ' new' : ''}`.trim())
    if (query.get('path') === '/root/late.txt' && query.has('new')) return route.fulfill({ status: 409, json: { code: 'failed_precondition', message: '/root/late.txt: it already exists' } })
    if (query.get('path') === '/root/slow.txt') return
    expect(request.headers().authorization).toBe('Bearer sample')
    if (request.method() === 'PUT' && request.url().includes('cut')) return route.fulfill({ status: 400, json: { code: 'failed_precondition', message: '/root/cut.txt: it did not arrive complete' } })
    return request.method() === 'GET' ? route.fulfill({ body: 'print(42)' }) : route.fulfill({ status: 204 })
  })
  const pick = (name: string) => page.locator('input[type=file]').setInputFiles({ name, mimeType: 'text/plain', buffer: Buffer.from('hello') })
  await pick('new.txt')
  await expect(page.getByText('new.txt is in the sandbox')).toBeVisible()
  await pick('main.py')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Replace it' }).click()
  await expect(page.getByText('main.py is in the sandbox')).toBeVisible()
  await pick('cut.txt')
  await expect(page.getByText('/root/cut.txt did not arrive complete.')).toBeVisible()
  // The sandbox made it after the list, and nothing is lost without a question.
  await pick('late.txt')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Replace it' }).click()
  await expect(page.getByText('late.txt is in the sandbox')).toBeVisible()
  await pick('slow.txt')
  await expect(page.getByText('Uploading slow.txt…')).toBeVisible()
  await button(page, 'Cancel').click()
  await expect(page.getByText('Uploading slow.txt…')).toHaveCount(0)
  const download = page.waitForEvent('download')
  await button(page, 'Download main.py').click()
  expect((await download).suggestedFilename()).toBe('main.py')
  expect(files).toEqual(['PUT /root/new.txt hello new', 'PUT /root/main.py hello', 'PUT /root/cut.txt hello new', 'PUT /root/late.txt hello new', 'PUT /root/late.txt hello', 'PUT /root/slow.txt hello new', 'GET /root/main.py'])

  await answer(page, 'DeleteSandboxFile', {})
  await button(page, 'Delete data').click()
  await expect(page.getByRole('alertdialog')).toContainText('Everything inside is deleted too.')
  const deleted = sent(page, 'DeleteSandboxFile')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  expect(await deleted).toEqual({ id: 'sb1', path: '/root/data', recursive: true })
  const listed = page.waitForRequest((request) => /ListSandboxFiles$/.test(request.url()) && request.postDataJSON().path === '/root/data')
  await button(page, 'data').click()
  await listed
  await expect(page.getByLabel('Folder that is open')).toHaveValue('/root/data')
  await refuse(page, 'ListSandboxFiles', '/none does not exist in the sandbox', 'failed_precondition')
  await page.getByLabel('Folder that is open').fill('/none')
  await page.keyboard.press('Enter')
  await expect(main(page).getByRole('alert')).toContainText('/none is not in the sandbox any more.')
})

test('internet: applied only when the node did it, and the node that is away says so', async ({ page }) => {
  await open(page, PAGES['sandbox-internet'])
  await expect(page.getByLabel('Addresses, one in each line')).toHaveValue('pypi.org:443\nfiles.pythonhosted.org:443')
  await main(page).getByLabel('Everything').check()
  await expect(main(page)).toContainText('What is inside can be sent anywhere.')
  let done = () => {}
  const wait = new Promise<void>((resolve) => { done = resolve })
  await page.route('**/v1.SandboxService/SetSandboxEgress', async (route) => { await wait; await route.fulfill({ json: {} }) })
  const saved = sent(page, 'SetSandboxEgress')
  await button(page, 'Save').click()
  expect(await saved).toEqual({ id: 'sb1', egressMode: 'open' })
  await expect(main(page).getByText('Applying', { exact: true })).toBeVisible()
  done()
  await expect(main(page).getByText('Applied', { exact: true })).toBeVisible()
  await refuse(page, 'SetSandboxEgress', 'saved, but the node fra-1 does not answer: it changes when the node is back', 'unavailable')
  await main(page).getByLabel('Nothing').check()
  await button(page, 'Save').click()
  await expect(main(page).getByRole('alert')).toHaveText('It is saved, but fra-1 does not answer. It changes when the node comes back.')
})

test('ports: the token is shown once', async ({ page }) => {
  await open(page, PAGES['sandbox-ports'])
  await button(page, 'Open a port').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Port').fill('99999')
  await form.getByRole('button', { name: 'Open a port' }).click()
  await expect(form.getByRole('alert')).toHaveText('Write a number between 1 and 65535.')
  await form.getByLabel('Port').fill('3000')
  await answer(page, 'ExposeSandboxPort', { port: { port: 3000, access: 'token', url: 'https://3000-sb1.sandbox.example.com', token: 'secret-token' } })
  const exposed = sent(page, 'ExposeSandboxPort')
  await form.getByLabel('Port').press('Enter')
  expect(await exposed).toEqual({ id: 'sb1', port: 3000, access: 'token' })
  await expect(page.getByTestId('port-token')).toHaveText('https://3000-sb1.sandbox.example.com/?norix_token=secret-token')
  await page.getByRole('button', { name: 'I have copied it' }).click()
  await expect(page.getByText('secret-token')).toHaveCount(0)
  await answer(page, 'CloseSandboxPort', {})
  await button(page, 'Close the port 8000').click()
  const closed = sent(page, 'CloseSandboxPort')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Close' }).click()
  expect(await closed).toEqual({ id: 'sb1', port: 8000 })
})

test('a panel without a domain for the ports asks for a name of yours', async ({ page }) => {
  await open(page, PAGES['sandbox-ports'], { sandbox: {}, ports: false })
  await button(page, 'Open a port').click()
  const form = page.getByRole('dialog')
  await expect(form.getByText('First, point its DNS to the server of the panel.')).toBeVisible()
  await expect(form.getByText('Use a name of yours')).toHaveCount(0)
  await form.getByLabel('Port').fill('3000')
  let asked = 0
  await page.route('**/v1.SandboxService/ExposeSandboxPort', (route) => { asked += 1; return route.fulfill({ json: { port: { port: 3000, access: 'private', url: 'https://demo.example.com', domain: 'demo.example.com' } } }) })
  await form.getByRole('button', { name: 'Open a port' }).click()
  await expect(form.getByRole('alert')).toHaveText('Write a name of yours. This panel has no domain for the ports.')
  await expect(form.getByLabel('Name')).toHaveAttribute('aria-invalid', 'true')
  expect(asked).toBe(0)
  await form.getByLabel('Name').fill('demo.example.com')
  const exposed = sent(page, 'ExposeSandboxPort')
  await form.getByRole('button', { name: 'Open a port' }).click()
  expect(await exposed).toMatchObject({ id: 'sb1', port: 3000, domain: 'demo.example.com' })
  await expect(form).toHaveCount(0)
})

const WAITS = { port: 3000, access: 'token', url: 'https://demo.example.com', domain: 'demo.example.com', proofName: '_norix.demo.example.com', proofValue: 'norix-verify=k7q2m9x4w1' }
test('a port with a name that is not proved does not open until the code is there (#829)', async ({ page }) => {
  await open(page, PAGES['sandbox-ports'], { sandbox: { ports: [WAITS] } })
  const row = page.getByRole('row', { name: /3000/ })
  await expect(row).toContainText('Needs the code')
  await expect(row.getByRole('link')).toHaveCount(0)
  await row.getByRole('button', { name: 'See the code' }).click()
  const window = page.getByRole('dialog', { name: 'Prove that demo.example.com is yours' })
  await expect(window).toContainText('_norix.demo.example.com')
  await expect(window).toContainText('norix-verify=k7q2m9x4w1')
  await answer(page, 'CheckSandboxPort', { port: WAITS })
  await window.getByRole('button', { name: 'I have created it' }).click()
  await expect(window.getByRole('status')).toContainText('We do not see the code yet.')
  await answer(page, 'CheckSandboxPort', { port: WAITS, dnsFailed: true })
  await window.getByRole('button', { name: 'Check again' }).click()
  await expect(window.getByRole('status')).toContainText('It could not be checked')
  // The token is shown when the port opens, and not before.
  await answer(page, 'CheckSandboxPort', { port: { ...WAITS, proofName: '', proofValue: '', token: 'secret-token' } })
  const checked = sent(page, 'CheckSandboxPort')
  await window.getByRole('button', { name: 'Check again' }).click()
  expect(await checked).toEqual({ id: 'sb1', port: 3000 })
  await expect(page.getByTestId('port-token')).toHaveText('https://demo.example.com/?norix_token=secret-token')
})

test('stop, start, more time and delete', async ({ page }) => {
  await open(page, '/sandboxes/sb1/summary', { sandbox: {} })
  await answer(page, 'StopSandbox', {})
  await top(page, 'Stop').click()
  await expect(page.getByRole('alertdialog')).toContainText('Its files stay')
  await answer(page, 'GetSandbox', { sandbox: { ...SANDBOX, state: 'SANDBOX_STATE_STOPPED' } })
  const stopped = sent(page, 'StopSandbox')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Stop' }).click()
  expect(await stopped).toEqual({ id: 'sb1' })
  await expect(top(page, 'Start')).toBeVisible()
  await page.goto('/sandboxes/sb1')
  await expect(main(page)).toContainText('It is not running')
  await answer(page, 'StartSandbox', {})
  const started = sent(page, 'StartSandbox')
  await top(page, 'Start').click()
  await started
  await answer(page, 'ExtendSandbox', {})
  await top(page, 'More actions').click()
  await page.getByRole('menuitem', { name: 'Give more time' }).click()
  const extended = sent(page, 'ExtendSandbox')
  await page.getByRole('dialog').getByRole('button', { name: 'Give more time' }).click()
  expect(await extended).toEqual({ id: 'sb1', ttlSeconds: 86400 })
})

test('a member sees the list and the summary, and nothing to press', async ({ page }) => {
  await open(page, PAGES.sandboxes, { role: 3 })
  await expect(page.getByRole('row', { name: /try-script/ })).toBeVisible()
  await expect(button(page, 'New sandbox')).toHaveCount(0)
  await open(page, PAGES.sandbox, { role: 3 })
  await expect(main(page)).toContainText('What it has')
  await expect(page.getByTestId('sandbox-terminal')).toHaveCount(0)
  await expect(main(page).getByRole('button')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0)
})

test('one on the server of the panel only promises commands', async ({ page }) => {
  await open(page, '/sandboxes/sb1', { sandbox: { nodeId: '', nodeName: '', tier: 'container' } })
  await expect(main(page)).toContainText('where only commands work')
  await expect(page.getByTestId('sandbox-terminal')).toHaveCount(0)
  await expect(main(page)).toContainText('norix sandbox exec --id sb1')
  await expect(main(page)).not.toContainText('norix sandbox shell')
})


test('a micro-VM pauses without a question, and goes on where it was', async ({ page }) => {
  await open(page, '/sandboxes/sb1', { sandbox: VM })
  await refuse(page, 'PauseSandbox', 'it could not be paused, and it goes on: the hypervisor does not answer', 'failed_precondition')
  await top(page, 'Pause').click()
  await expect(page.getByText('It could not be paused, and it goes on.')).toBeVisible()
  await page.route('**/v1.SandboxService/PauseSandbox', async (route) => {
    await answer(page, 'GetSandbox', { sandbox: { ...SANDBOX, ...VM, state: 'SANDBOX_STATE_PAUSED' } })
    await route.fulfill({ json: {} })
  })
  const paused = sent(page, 'PauseSandbox')
  await top(page, 'Pause').press('Enter')
  expect(await paused).toEqual({ id: 'sb1' })
  await expect(page.getByRole('alertdialog')).toHaveCount(0)
  await expect(main(page)).toContainText('Its programs are where you left them, and they use no memory. Its time goes on.')
  await answer(page, 'StartSandbox', {})
  const started = sent(page, 'StartSandbox')
  await top(page, 'Continue').click()
  expect(await started).toEqual({ id: 'sb1' })
  await answer(page, 'GetSandbox', { sandbox: { ...SANDBOX, ...VM } })
  await page.reload()
  await more(page, 'Stop')
  await expect(page.getByRole('alertdialog')).toContainText('Its programs end. Its files stay.')
  // Another isolation cannot pause.
  await open(page, '/sandboxes/sb1', { sandbox: {} })
  await expect(top(page, 'Stop')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Pause' })).toHaveCount(0)
})

test('a copy: what it has, where it is kept and when it is deleted', async ({ page }) => {
  await open(page, '/sandboxes/sb1/summary', { sandbox: VM })
  await page.route('**/api/ops/destination', (route) => route.fulfill({ json: { source: 'panel', service: 'r2', bucket: 'my-backups' } }))
  await more(page, 'Make a copy')
  const form = page.getByRole('dialog')
  await form.getByLabel('Name').fill('ready')
  await form.getByLabel('Also its programs').check()
  await form.getByLabel('Keep it in Cloudflare R2 too').check()
  await expect(form.getByLabel('It is deleted in')).toHaveText('30 days')
  await refuse(page, 'SnapshotSandbox', 'invalid sandbox: this project already has a copy called ready')
  await form.getByRole('button', { name: 'Make a copy' }).click()
  await expect(form.getByRole('alert')).toHaveText('This project already has a copy called ready.')
  await form.getByLabel('Name').fill('ready-2')
  await answer(page, 'SnapshotSandbox', { snapshotId: 'c1' })
  const copied = sent(page, 'SnapshotSandbox')
  await page.keyboard.press('Enter')
  expect(await copied).toEqual({ id: 'sb1', name: 'ready-2', memory: true, outside: true, ttlSeconds: 2592000 })
  await expect(page.getByText('The copy ready-2 is ready')).toBeVisible()
})

test('a copy without its programs says why, and without a place outside there is no choice', async ({ page }) => {
  for (const [sandbox, why] of [
    [{}, 'Only in a micro-VM.'], [{ ...VM, secretNames: ['API_KEY'] }, 'it has secrets, and they would be in its memory.'],
    [{ ...VM, volumes: [{ volume: 'data', path: '/data' }] }, 'it has a volume.'], [{ ...VM, state: 'SANDBOX_STATE_STOPPED' }, 'it is not running.'],
  ] as const) {
    await open(page, '/sandboxes/sb1/summary', { sandbox })
    await page.route('**/api/ops/destination', (route) => route.fulfill({ json: { source: '' } }))
    await more(page, 'Make a copy')
    const form = page.getByRole('dialog')
    await expect(form.getByRole('checkbox')).toHaveCount(1)
    await expect(form.getByLabel('Also its programs')).toBeDisabled()
    await expect(form).toContainText(why)
    await expect(form.getByText('What is in the volume data is not in the copy.')).toHaveCount('volumes' in sandbox ? 1 : 0)
    await page.keyboard.press('Escape')
    await more(page, 'Duplicate')
    await expect(form.getByLabel('Its files and programs')).toBeDisabled()
    await expect(form.getByLabel('Only its files')).toBeChecked()
    await expect(form).toContainText(why)
  }
})

test('duplicate: how many, with its programs, and then the list', async ({ page }) => {
  await open(page, '/sandboxes/sb1/summary', { sandbox: VM })
  await more(page, 'Duplicate')
  const form = page.getByRole('dialog')
  await form.getByLabel('How many, from 1 to 10').fill('11')
  await form.getByRole('button', { name: 'Duplicate' }).click()
  await expect(form.getByRole('alert')).toHaveText('Write a number between 1 and 10.')
  await form.getByLabel('How many, from 1 to 10').fill('3')
  await answer(page, 'ForkSandbox', {})
  const forked = sent(page, 'ForkSandbox')
  await form.getByRole('button', { name: 'Duplicate' }).click()
  expect(await forked).toEqual({ id: 'sb1', count: 3 })
  await expect(page).toHaveURL(/\/sandboxes$/)
  await expect(page.getByText('There are 3 more sandboxes')).toBeVisible()
})

test('a recorded one says so, and its activity too', async ({ page }) => {
  await open(page, PAGES['sandbox-activity'], { sandbox: { record: true } })
  await expect(main(page)).toContainText('This sandbox is recorded: Norix saves what its commands and its terminals show')
  await expect(main(page)).toContainText('It is kept for 30 days.')
  await expect(main(page)).not.toContainText('Norix does not keep')
})

test('activity: the newest first, where it went, and how long it is kept', async ({ page }) => {
  await open(page, PAGES['sandbox-activity'])
  const rows = main(page).getByRole('row')
  await expect(rows.nth(1)).toContainText('python ran: it ended well')
  await expect(rows.nth(2)).toContainText('It went to pypi.org:443 · 12 times')
  await expect(rows.nth(2)).toContainText('Allowed')
  await expect(main(page)).toContainText('pytest ran: it ended with the code 1')
  await expect(main(page)).toContainText('It tried too many different addresses')
  await expect(main(page)).toContainText('It is kept for 30 days. Norix does not keep what is written in the terminal')
  await main(page).getByLabel('Only internet').check()
  await expect(rows).toHaveCount(3)
  await expect(rows.nth(2)).toContainText('Closed')
  // Also when it is not running, and with the days of the panel.
  await open(page, PAGES['sandbox-activity'], { sandbox: { state: 'SANDBOX_STATE_STOPPED' }, answers: { ListSandboxEvents: { days: 7 }, ListSandboxDestinations: {} } })
  await expect(main(page)).toContainText('Nothing happened yet')
  await expect(main(page)).toContainText('It is kept for 7 days.')
})

test('the summary has what it uses now, and deleting keeps the volume', async ({ page }) => {
  await open(page, PAGES['sandbox-summary'], { sandbox: { ...VM, diskMb: 5120, volumes: [{ volume: 'data', path: '/data' }] } })
  await expect(main(page)).toContainText('38 %')
  await expect(main(page)).toContainText('61 %')
  await expect(main(page)).toContainText('21.0 MB')
  await expect(main(page)).toContainText('data in /data')
  await more(page, 'Delete')
  await expect(page.getByRole('alertdialog')).toContainText('What is in the volume data stays.')
  await open(page, PAGES['sandbox-summary'], { sandbox: VM, answers: { GetSandboxMetrics: { metrics: {} } } })
  await expect(main(page)).toContainText('The node says it every 15 seconds.')
})

test('a port with a name of yours', async ({ page }) => {
  await open(page, PAGES['sandbox-ports'])
  await button(page, 'Open a port').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Port').fill('3000')
  await form.getByLabel('Everybody').check()
  await expect(form.getByLabel('Name')).toBeHidden()
  await form.getByText('Use a name of yours').click()
  await expect(form).toContainText('First, point its DNS to the server of the panel.')
  await form.getByLabel('Name').fill('shop.example.com')
  await refuse(page, 'ExposeSandboxPort', 'shop.example.com is the domain of the app "shop": remove it there first')
  await form.getByRole('button', { name: 'Open a port' }).click()
  await expect(form.getByRole('alert')).toHaveText('The app shop already uses it. Remove it there first.')
  await expect(form.getByLabel('Name')).toHaveAttribute('aria-invalid', 'true')
  await form.getByLabel('Name').fill('demo.example.com')
  await answer(page, 'ExposeSandboxPort', { port: { port: 3000, access: 'public', url: 'https://demo.example.com', domain: 'demo.example.com' } })
  const exposed = sent(page, 'ExposeSandboxPort')
  await form.getByRole('button', { name: 'Open a port' }).click()
  expect(await exposed).toEqual({ id: 'sb1', port: 3000, access: 'public', domain: 'demo.example.com' })
})

const NEW = /^(New sandbox|Nuevo sandbox)$/
const create = (page: Page) => main(page).getByRole('button', { name: NEW }).click()
const STATES: Record<string, Options & { path: string; act?: (page: Page) => Promise<unknown> }> = {
  list: { path: PAGES.sandboxes }, empty: { path: PAGES.sandboxes, answers: { ListSandboxes: { available: true } } }, 'no-node': { path: PAGES.sandboxes, answers: { ListSandboxes: {} } },
  terminal: { path: PAGES.sandbox }, files: { path: PAGES['sandbox-files'] }, internet: { path: PAGES['sandbox-internet'] }, ports: { path: PAGES['sandbox-ports'] }, summary: { path: PAGES['sandbox-summary'] },
  'no-domain': { path: PAGES['sandbox-ports'], sandbox: {}, ports: false, act: async (page) => { await main(page).getByRole('button', { name: /^(Open a port|Abrir un puerto)$/ }).click() } },
  'port-proof': { path: PAGES['sandbox-ports'], sandbox: { ports: [WAITS] }, act: async (page) => { await main(page).getByRole('button', { name: /^(See the code|Ver el código)$/ }).click() } }, failed: { path: PAGES.sandbox, sandbox: { state: 'SANDBOX_STATE_FAILED', stateMessage: 'it wrote more than its disk' } }, container: { path: PAGES.sandbox, sandbox: { tier: 'container', state: 'SANDBOX_STATE_STOPPED' } },
  member: { path: PAGES.sandbox, role: 3 },
  create: { path: PAGES.sandboxes, act: async (page) => { await create(page); await page.getByRole('dialog').getByLabel(/^(Only these addresses|Solo estas direcciones)$/).check(); await page.getByRole('dialog').locator('summary').click() } },
  agent: { path: PAGES.sandboxes, act: async (page) => { await create(page); await page.getByRole('dialog').getByLabel(/^(A coding agent|Un agente de programación)$/).check() } },
  port: { path: PAGES['sandbox-ports'], act: async (page) => { await main(page).getByRole('button', { name: /^(Open a port|Abrir un puerto)$/ }).click(); await page.getByRole('dialog').locator('summary').click() } },
  activity: { path: PAGES['sandbox-activity'] }, paused: { path: PAGES.sandbox, sandbox: { ...VM, state: 'SANDBOX_STATE_PAUSED' } },
  copy: { path: PAGES['sandbox-summary'], sandbox: { ...VM, secretNames: ['API_KEY'], volumes: [{ volume: 'data', path: '/data' }] }, act: (page) => more(page, /^(Make a copy|Hacer una copia)$/) },
  duplicate: { path: PAGES['sandbox-summary'], sandbox: VM, act: (page) => more(page, /^(Duplicate|Duplicar)$/) },
}
for (const [name, { path, act, ...state }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `sandbox-${name}`, async (look) => {
      await open(page, path, { ...state, look })
      await act?.(page)
    })
  })
}

test('with a real node: create, terminal, upload, stop, start and delete', async ({ page }) => {
  test.skip(!fullStackEnabled(), 'Set NORIX_E2E_FULL=1 with a control plane and an agent')
  test.setTimeout(240_000)
  const token = await ensureSessionToken(page.request)
  await connectPost(page.request, '/v1.ProjectService/CreateProject', { name: `boxes-${Date.now()}` }, token)
  await signedIn(page)
  await page.goto('/sandboxes')
  await expect(button(page, 'New sandbox')).toBeVisible({ timeout: 30_000 })
  await button(page, 'New sandbox').click()
  const form = page.getByRole('dialog')
  await expect(form.getByRole('status')).toContainText('browser')
  const name = `lab-${Date.now()}`
  await form.getByLabel('Name').fill(name)
  await form.getByLabel('Empty (Linux)').check()
  await form.getByRole('button', { name: 'Create' }).click()
  const shell = page.getByTestId('sandbox-terminal')
  await expect(shell).toContainText('#', { timeout: 120_000 })
  await page.getByRole('textbox', { name: `Terminal of ${name}` }).focus()
  await page.keyboard.type('echo norix-$((40+2)) > made.txt; cat made.txt\n')
  await expect(shell).toContainText('norix-42')
  await page.reload()
  await expect(shell).toContainText('norix-42', { timeout: 20_000 }) // the same terminal

  await page.getByRole('link', { name: 'Files' }).first().click()
  await expect(page.getByRole('row', { name: /made\.txt/ })).toBeVisible()
  await page.locator('input[type=file]').setInputFiles({ name: 'sent.txt', mimeType: 'text/plain', buffer: Buffer.from('from the panel') })
  await expect(page.getByRole('row', { name: /sent\.txt/ })).toContainText('14 B')
  const download = page.waitForEvent('download')
  await button(page, 'Download sent.txt').click()
  expect(readFileSync(await (await download).path(), 'utf8')).toBe('from the panel')

  await top(page, 'Stop').click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Stop' }).click()
  await top(page, 'Start').click({ timeout: 40_000 })
  await expect(page.getByRole('row', { name: /sent\.txt/ })).toBeVisible({ timeout: 60_000 })
  await top(page, 'More actions').click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  await expect(page).toHaveURL(/\/sandboxes$/)
  await expect(page.getByRole('row', { name: new RegExp(name) })).toHaveCount(0)
})
