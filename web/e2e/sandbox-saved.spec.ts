import { expect, test, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, fullStackEnabled, signedIn } from './helpers'
import { looksGood } from './looks'
import { answer, button, main, more, open, refuse, SANDBOX, sent, type Options } from './sandbox-page'
import { PAGES } from './sample'

/** What stays when a sandbox ends, and the form that uses it (#451, #342). */
const form = (page: Page) => page.getByRole('dialog')
const row = (page: Page, name: RegExp) => main(page).getByRole('row', { name })
const destination = (page: Page) => page.route('**/api/ops/destination', (route) => route.fulfill({ json: { source: 'panel', service: 'r2', bucket: 'b' } }))
const place = (page: Page, tiers: Record<string, object>) => page.route('**/v1.SandboxService/GetSandboxPlace', (route) => {
  const found = tiers[route.request().postDataJSON().isolation ?? '']
  return 'message' in found ? route.fulfill({ status: 400, json: { code: 'failed_precondition', ...found } }) : route.fulfill({ json: found })
})
const MICROVM = { nodeName: 'fra-1', tier: 'microvm' }
const GVISOR = { nodeName: 'fra-1', tier: 'gvisor' }
const NO_MICROVM = { message: 'no node can run a micro-VM, and this sandbox needs one: a node needs KVM and the hypervisor of Norix, or ask for require-gvisor' }
async function newSandbox(page: Page) {
  await button(page, 'New sandbox').click()
  await form(page).getByLabel('Name', { exact: true }).fill('lab')
}

test('what is saved: the state of each one, who uses it, and what can be done', async ({ page }) => {
  await open(page, PAGES.sandboxes)
  await destination(page)
  await main(page).getByRole('link', { name: 'Saved' }).click()
  await expect(row(page, /tools/)).toContainText('Preparing it, step 1 of 2')
  await expect(row(page, /web/)).toContainText('Step 2 ended with the code 1. Version 1 is still used.')
  await expect(row(page, /web/)).toContainText('node:24-slim')
  await expect(row(page, /^ready/)).toContainText('Files and programs · 1.2 GB')
  await expect(row(page, /^ready/)).toContainText('fra-1 and in Cloudflare R2, encrypted')
  await expect(row(page, /^ready/)).toContainText('In 29 days')
  await expect(row(page, /^broken/)).toContainText('It could not be made')
  await expect(row(page, /^another/).getByRole('button')).toHaveCount(0)
  await expect(row(page, /^data/)).toContainText('gVisor or container, on fra-1')
  await expect(row(page, /^data/).getByRole('link', { name: 'try-script' })).toHaveAttribute('href', '/sandboxes/sb1')
  await expect(row(page, /^data/).getByRole('button')).toHaveCount(0)
  await expect(row(page, /^old/)).toContainText('Nobody')
  await open(page, PAGES['sandboxes-saved'], { answers: { ListSandboxTemplates: {}, ListSandboxSnapshots: {}, ListSandboxVolumes: {} } })
  for (const text of ['There are no templates.', 'There are no copies.', 'There are no volumes.']) await expect(main(page)).toContainText(text)
})

test('deleting says what is lost, and a volume needs its name', async ({ page }) => {
  await open(page, PAGES['sandboxes-saved'])
  await button(page, 'Delete ready').click()
  const asks = page.getByRole('alertdialog')
  await expect(asks).toContainText('The ones that exist do not change.')
  await answer(page, 'DeleteSandboxSnapshot', {})
  const copy = sent(page, 'DeleteSandboxSnapshot')
  await asks.getByRole('button', { name: 'Delete' }).click()
  expect(await copy).toEqual({ id: 'c1' })
  await button(page, 'Delete old').click()
  await expect(asks).toContainText('All of its files are lost. It cannot be undone.')
  await expect(asks.getByRole('button', { name: 'Delete' })).toBeDisabled()
  await asks.getByRole('textbox').fill('old')
  // Somebody used it in the meantime.
  await refuse(page, 'DeleteSandboxVolume', 'the volume old is in the sandbox lab: destroy that sandbox first, and the volume stays', 'failed_precondition')
  await page.keyboard.press('Enter')
  await expect(asks.getByRole('alert')).toHaveText('old is used by lab. Delete that sandbox first: the volume stays.')
  await answer(page, 'DeleteSandboxVolume', {})
  const volume = sent(page, 'DeleteSandboxVolume')
  await asks.getByRole('button', { name: 'Delete' }).click()
  expect(await volume).toEqual({ id: 'v2' })
})

test('a volume: new, and another with the same files', async ({ page }) => {
  await open(page, PAGES['sandboxes-saved'])
  await button(page, 'New volume').click()
  await expect(form(page)).toContainText('If you lose it, you lose its files.')
  await form(page).getByLabel('Name').fill('data')
  await refuse(page, 'CreateSandboxVolume', 'invalid sandbox: this project already has a volume called data')
  await form(page).getByRole('button', { name: 'Create' }).click()
  await expect(form(page).getByRole('alert')).toHaveText('This project already has a volume called data.')
  await form(page).getByLabel('Name').fill('more')
  await answer(page, 'CreateSandboxVolume', {})
  const made = sent(page, 'CreateSandboxVolume')
  await page.keyboard.press('Enter')
  expect(await made).toEqual({ projectId: 'p1', name: 'more', sizeMb: 1024 })
  await expect(page.getByText('The volume more is ready')).toBeVisible()
  await button(page, 'Duplicate old').click()
  const copied = sent(page, 'CreateSandboxVolume')
  await form(page).getByRole('button', { name: 'Duplicate' }).click()
  expect(await copied).toEqual({ projectId: 'p1', name: 'old-2', from: 'v2' })
})

test('a new template, and its page with the output as it comes', async ({ page }) => {
  await open(page, PAGES['sandboxes-saved'])
  await button(page, 'New template').click()
  await expect(form(page)).toContainText('Do not put keys here')
  await form(page).getByLabel('Name', { exact: true }).fill('tools')
  await form(page).getByLabel('It starts with').click()
  await page.getByRole('option', { name: 'A public image' }).click()
  await form(page).getByLabel('Name of the image').fill('python:3.13-slim')
  await form(page).getByLabel('Steps, one in each line').fill('pip install "a, b"\n\n  mkdir /x ')
  await form(page).getByText('More options').click()
  await form(page).getByLabel('A program that stays running').fill('python -m http.server')
  await answer(page, 'BuildSandboxTemplate', { template: { id: 't3' } })
  const built = sent(page, 'BuildSandboxTemplate')
  await form(page).getByRole('button', { name: 'Prepare it' }).click()
  expect(await built).toEqual({ projectId: 'p1', name: 'tools', base: 'image:python:3.13-slim', steps: ['pip install "a, b"', 'mkdir /x'], startCommand: 'python -m http.server', isolation: 'require-microvm', memoryMb: 512, diskMb: 5120 })
  await expect(page).toHaveURL(/\/sandboxes\/templates\/p1\/tools$/)
  await expect(main(page)).toContainText('Preparing it, step 1 of 2')
  await expect(main(page)).toContainText('Collecting pandas')
  await expect(button(page, 'Change')).toBeDisabled()
  const both = '$ pip install pandas\nCollecting pandas\n$ mkdir /root/work\n'
  await answer(page, 'GetSandboxTemplate', { template: { id: 't3', projectId: 'p1', name: 'tools', version: 2, state: 'building', base: 'python', steps: ['pip install pandas', 'mkdir /root/work'], log: both, createdAt: '1' } })
  await expect(main(page)).toContainText('Preparing it, step 2 of 2')
})

test('a template that failed says the step, keeps the version of before, and is corrected', async ({ page }) => {
  await open(page, PAGES['sandbox-template'])
  await expect(main(page).getByRole('alert')).toContainText('Step 2 ended with the code 1. Version 1 is still used. Look at the output, correct the step and prepare it again.')
  await expect(main(page)).toContainText('error: unknown option --wrong')
  await button(page, 'Change').click()
  await expect(form(page)).toContainText('Until it is ready, the one of now is used.')
  await expect(form(page).getByLabel('Name of the image')).toHaveValue('node:24-slim')
  await form(page).getByLabel('Steps, one in each line').fill('npm install -g serve')
  await answer(page, 'BuildSandboxTemplate', {})
  const built = sent(page, 'BuildSandboxTemplate')
  await form(page).getByRole('button', { name: 'Prepare it' }).click()
  expect(await built).toEqual({ projectId: 'p1', name: 'web', base: 'image:node:24-slim', steps: ['npm install -g serve'], memoryMb: 512, diskMb: 5120, cpu: 1 })

  await expect(main(page)).toContainText('Each one uses 512 MB.')
  await expect(main(page)).toContainText('Now 1 of 2 are ready.')
  await main(page).getByLabel('How many').click()
  await page.getByRole('option', { name: 'None' }).click()
  await answer(page, 'SetSandboxPool', {})
  const pool = sent(page, 'SetSandboxPool')
  await button(page, 'Save').click()
  expect(await pool).toEqual({ pool: { projectId: 'p1', template: 'web' } })
  await button(page, 'Delete').click()
  await refuse(page, 'DeleteSandboxTemplate', 'there are sandboxes that are kept ready from the template web: set their number to 0 first', 'failed_precondition')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByRole('alertdialog').getByRole('alert')).toHaveText('You keep some of web ready. Choose “None” there first.')
  await open(page, '/sandboxes/templates/p1/none')
  await expect(main(page)).toContainText('This template does not exist')
})

test('a sandbox from a template and from a copy has the size that it had', async ({ page }) => {
  await open(page, PAGES['sandboxes-saved'])
  await button(page, 'Create a sandbox from web').click()
  await expect(form(page).getByLabel('Something saved')).toBeChecked()
  await expect(form(page).getByLabel('Which one')).toHaveText('web (template)')
  await expect(form(page).getByRole('status')).toHaveText('It will be on fra-1, in a micro-VM of its own.')
  await form(page).getByLabel('Name', { exact: true }).fill('lab')
  await form(page).getByText('More options').click()
  await expect(form(page).getByLabel('Memory')).toBeDisabled()
  await expect(form(page).getByText('Isolation')).toHaveCount(0)
  await answer(page, 'CreateSandbox', { sandbox: SANDBOX })
  let made = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Create' }).click()
  expect(await made).toEqual({ projectId: 'p1', name: 'lab', template: 'web', ttlSeconds: 3600, egressMode: 'restricted', doNotAsk: true })

  await open(page, PAGES['sandboxes-saved'])
  await button(page, 'Create a sandbox from before-the-change-of-the-database').click()
  await expect(form(page).getByRole('status')).toHaveText('It will be on fra-1, isolated with gVisor.')
  await form(page).getByLabel('Name', { exact: true }).fill('lab')
  await answer(page, 'CreateSandbox', { sandbox: SANDBOX })
  made = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Create' }).click()
  expect(await made).toEqual({ projectId: 'p1', name: 'lab', snapshotId: 'c2', ttlSeconds: 3600, egressMode: 'restricted', doNotAsk: true })
  // Closing it leaves the list alone.
  await open(page, PAGES['sandboxes-saved'])
  await button(page, 'Create a sandbox from web').click()
  await expect(form(page)).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(form(page)).toHaveCount(0)
  await page.reload()
  await expect(button(page, 'New sandbox')).toBeVisible()
  await expect(form(page)).toHaveCount(0)
})

test('a volume and a pause: only what its isolation can have', async ({ page }) => {
  await open(page, PAGES.sandboxes)
  await place(page, { '': GVISOR })
  await newSandbox(page)
  await form(page).getByText('More options').click()
  await form(page).getByLabel('If nobody uses it').click()
  await page.getByRole('option', { name: 'Stop it after 15 minutes' }).click()
  await form(page).getByLabel('Volume').click()
  await expect(page.getByRole('option')).toHaveText(['None', 'old']) // not the one in use, nor the one of the micro-VMs
  await page.getByRole('option', { name: 'old' }).click()
  await form(page).getByLabel('Its folder').fill('/etc')
  await refuse(page, 'CreateSandbox', 'invalid sandbox: a volume cannot be in /etc: the system of the sandbox uses it')
  const made = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Create' }).click()
  expect(await made).toMatchObject({ idleTimeoutSeconds: 900, volumes: [{ volume: 'v2', path: '/etc' }] })
  await expect(form(page).getByRole('alert')).toHaveText('The system uses /etc. Choose another folder, like /data.')

  await open(page, PAGES.sandboxes)
  await place(page, { '': MICROVM })
  await newSandbox(page)
  await form(page).getByText('More options').click()
  await form(page).getByLabel('If nobody uses it').click()
  await page.getByRole('option', { name: 'Pause it after 1 hour' }).click()
  await answer(page, 'CreateSandbox', { sandbox: SANDBOX })
  const paused = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Create' }).click()
  expect(await paused).toMatchObject({ idleTimeoutSeconds: 3600, idleAction: 'pause', isolation: 'require-microvm' })
})

test('the isolation: what each choice means, and never less in silence (#342)', async ({ page }) => {
  await open(page, PAGES.sandboxes)
  await place(page, { '': GVISOR, 'require-microvm': NO_MICROVM, 'require-gvisor': GVISOR })
  await newSandbox(page)
  await form(page).getByText('More options').click()
  await expect(form(page).getByLabel('The strongest that there is')).toBeChecked()
  await expect(form(page)).toContainText('Now: gVisor, on fra-1.')
  await form(page).getByLabel('Only in a micro-VM').check()
  await expect(form(page).getByRole('status')).toContainText('No node can run a micro-VM')
  await expect(form(page).getByRole('link', { name: 'How to prepare a server' })).toBeVisible()
  await expect(form(page).getByRole('button', { name: 'Create' })).toBeDisabled()
  await form(page).getByLabel('Micro-VM or gVisor').check()
  await expect(form(page).getByRole('status')).toHaveText('It will be on fra-1, isolated with gVisor.')
  await answer(page, 'CreateSandbox', { sandbox: SANDBOX })
  const made = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Create' }).click()
  expect(await made).toMatchObject({ isolation: 'require-gvisor' })
  // The organization asks for more, and a project for even more.
  await open(page, PAGES.sandboxes, { answers: { ListSandboxPolicies: { policies: [{ isolation: 'require-gvisor' }, { projectId: 'p2', isolation: 'require-microvm' }] } } })
  await place(page, { '': MICROVM, 'require-microvm': MICROVM, 'require-gvisor': MICROVM })
  await newSandbox(page)
  await form(page).getByText('More options').click()
  await expect(form(page).getByLabel('The strongest that there is')).toBeDisabled()
  await expect(form(page)).toContainText('Your organization asks for it')
  await expect(form(page).getByLabel('Micro-VM or gVisor')).toBeChecked()
  await form(page).getByLabel('Project').click()
  await page.getByRole('option', { name: 'Internal tools' }).click()
  await expect(form(page).getByLabel('Only in a micro-VM')).toBeChecked()
  await expect(form(page).getByLabel('Micro-VM or gVisor')).toBeDisabled()
})

test('what the rules do not permit: change it, ask for it, or nothing', async ({ page }) => {
  const NO = 'the rules of the organization do not permit it'
  const WHY = 'bad.example.com:443 is not one of the addresses; the internet can be restricted at most'
  await open(page, PAGES.sandboxes)
  await newSandbox(page)
  await form(page).getByLabel('Everything').check()
  await refuse(page, 'CreateSandbox', `${NO}: ${WHY}. An owner can accept it, and nobody asked yet`, 'permission_denied')
  const first = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Create' }).click()
  expect(await first).toMatchObject({ doNotAsk: true })
  const alert = form(page).getByRole('alert')
  await expect(alert).toContainText('The rules do not permit going to bad.example.com:443, all of the internet. Change it, or ask an owner for permission.')
  await expect(form(page).getByLabel('Name', { exact: true })).toHaveValue('lab')
  await expect(form(page).getByRole('button', { name: 'Ask for permission' })).toBeInViewport()
  await refuse(page, 'CreateSandbox', `${NO}: ${WHY}. An owner can accept it (request 7): then ask again`, 'permission_denied')
  const asked = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Ask for permission' }).press('Enter')
  expect(await asked).not.toHaveProperty('doNotAsk')
  await expect(alert).toContainText('Asked. You can create it when an owner says yes.')
  await expect(form(page).getByRole('button', { name: 'Ask for permission' })).toHaveCount(0)
  for (const [message, text] of [[`${NO}, and an owner said no: ${WHY}`, 'An owner said no.'], [`${NO}: python is not one of the templates: node`, 'The rules do not permit starting with python. Change it to continue.']]) {
    await refuse(page, 'CreateSandbox', message, 'permission_denied')
    await form(page).getByRole('button', { name: 'Create' }).click()
    await expect(alert).toContainText(text)
    await expect(form(page).getByRole('button', { name: 'Ask for permission' })).toHaveCount(0)
  }
})

test('who is not an administrator does not see what is saved', async ({ page }) => {
  await open(page, PAGES.sandboxes, { role: 3 })
  await expect(main(page).getByRole('link', { name: 'Saved' })).toHaveCount(0)
  await open(page, PAGES['sandboxes-saved'], { role: 3 })
  await expect(page).toHaveURL(/\/sandboxes$/)
  await open(page, PAGES['sandbox-template'], { role: 3 })
  await expect(page).toHaveURL(/\/sandboxes$/)
})

test('a node says which isolation its sandboxes have', async ({ page }) => {
  await open(page, PAGES.node)
  await expect(main(page)).toContainText('gVisor and container')
  await expect(main(page)).toContainText('For a micro-VM, this server needs virtualization (KVM).')
})

const STATES: Record<string, Options & { path: string; act?: (page: Page) => Promise<unknown> }> = {
  all: { path: PAGES['sandboxes-saved'] }, none: { path: PAGES['sandboxes-saved'], answers: { ListSandboxTemplates: {}, ListSandboxSnapshots: {}, ListSandboxVolumes: {} } },
  template: { path: PAGES['sandbox-template'] },
  'template-new': { path: PAGES['sandboxes-saved'], act: async (page) => { await destination(page); await main(page).getByRole('button', { name: /^(New template|Nueva plantilla)$/ }).click(); await form(page).locator('summary').click() } },
  volume: { path: PAGES['sandboxes-saved'], act: (page) => main(page).getByRole('button', { name: /^(New volume|Nuevo volumen)$/ }).click() },
  'volume-delete': { path: PAGES['sandboxes-saved'], act: (page) => main(page).getByRole('button', { name: /^(Delete|Borrar) old$/ }).click() },
  'form-saved': { path: PAGES['sandboxes-saved'], act: async (page) => { await main(page).getByRole('button', { name: /^(Create a sandbox from|Crear un sandbox desde) ready$/ }).click(); await form(page).locator('summary').click() } },
  refused: { path: PAGES.sandboxes, act: async (page) => {
    await refuse(page, 'CreateSandbox', 'the rules of the organization do not permit it: the internet can be restricted at most. An owner can accept it, and nobody asked yet', 'permission_denied')
    await main(page).getByRole('button', { name: /^(New sandbox|Nuevo sandbox)$/ }).click()
    await form(page).getByLabel(/^(Name|Nombre)$/).fill('lab')
    await form(page).getByLabel(/^(Everything|Todo)$/).check()
    await form(page).getByRole('button', { name: /^(Create|Crear)$/ }).click()
    await expect(form(page).getByRole('button', { name: /^(Ask for permission|Pedir permiso)$/ })).toBeVisible()
  } },
}
for (const [name, { path, act, ...state }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `saved-${name}`, async (look) => {
      await open(page, path, { ...state, look })
      await act?.(page)
    })
  })
}

test('with a real node: a volume, a copy, a sandbox from it, and what happened', async ({ page }) => {
  test.skip(!fullStackEnabled(), 'Set NORIX_E2E_FULL=1 with a control plane and an agent')
  test.setTimeout(240_000)
  const token = await ensureSessionToken(page.request)
  const id = Date.now()
  await connectPost(page.request, '/v1.ProjectService/CreateProject', { name: `saved-${id}` }, token)
  await signedIn(page)
  const choose = async (label: string, option: string) => {
    const field = form(page).getByLabel(label)
    if (!(await field.count())) return // There is only one project.
    await field.click()
    await page.getByRole('option', { name: option }).click()
  }
  await page.goto('/sandboxes/saved')
  await button(page, 'New volume').click()
  await form(page).getByLabel('Name').fill(`data-${id}`)
  await choose('Project', `saved-${id}`)
  await form(page).getByRole('button', { name: 'Create' }).click()
  await expect(row(page, new RegExp(`data-${id}`))).toContainText('Nobody', { timeout: 60_000 })

  const first = `first-${id}`
  await page.goto('/sandboxes')
  await button(page, 'New sandbox').click()
  await form(page).getByLabel('Name', { exact: true }).fill(first)
  await choose('Project', `saved-${id}`)
  await form(page).getByLabel('Empty (Linux)').check()
  await form(page).getByText('More options').click()
  await choose('Volume', `data-${id}`)
  await form(page).getByRole('button', { name: 'Create' }).click()
  const shell = page.getByTestId('sandbox-terminal')
  await expect(shell).toContainText('#', { timeout: 120_000 })
  await page.getByRole('textbox', { name: `Terminal of ${first}` }).focus()
  await page.keyboard.type('echo in-the-copy > /root/made.txt; echo stays > /data/stays.txt; cat /data/stays.txt\n')
  await expect(shell).toContainText('stays')

  await more(page, 'Make a copy')
  await expect(form(page)).toContainText('Only in a micro-VM.')
  await form(page).getByLabel('Name').fill(`copy-${id}`)
  await form(page).getByRole('button', { name: 'Make a copy' }).click()
  await expect(page.getByText(`The copy copy-${id} is ready`)).toBeVisible({ timeout: 90_000 })
  await page.getByRole('link', { name: 'Activity' }).first().click()
  await expect(main(page).getByRole('row', { name: /Running/ })).toBeVisible()
  await page.goto('/sandboxes/saved')
  await expect(row(page, new RegExp(`data-${id}`)).getByRole('link', { name: first })).toBeVisible()

  await button(page, `Create a sandbox from copy-${id}`).click()
  await form(page).getByLabel('Name', { exact: true }).fill(`second-${id}`)
  await form(page).getByRole('button', { name: 'Create' }).click()
  await expect(page).toHaveURL(/\/sandboxes\/[0-9a-f-]{36}$/, { timeout: 120_000 })
  await page.getByRole('link', { name: 'Files' }).first().click()
  await expect(row(page, /made\.txt/)).toBeVisible({ timeout: 30_000 })
  for (const name of [`second-${id}`, first]) {
    await page.goto('/sandboxes')
    await main(page).getByRole('link', { name }).click()
    await more(page, 'Delete')
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(page).toHaveURL(/\/sandboxes$/)
  }
  await page.goto('/sandboxes/saved')
  await button(page, `Delete copy-${id}`).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  await expect(row(page, new RegExp(`copy-${id}`))).toHaveCount(0)
  // Its sandbox ended, and the volume is there until somebody deletes it.
  await expect(row(page, new RegExp(`data-${id}`))).toContainText('Nobody', { timeout: 30_000 })
  await button(page, `Delete data-${id}`).click()
  await page.getByRole('alertdialog').getByRole('textbox').fill(`data-${id}`)
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  await expect(row(page, new RegExp(`data-${id}`))).toHaveCount(0)
})
