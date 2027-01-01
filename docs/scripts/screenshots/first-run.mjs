// Exercise first-run pages the signed-in demo cannot visit. Both databases and
// the encrypted backup belong to this run. See README.md for prerequisites.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { join } from 'node:path'
import { parseArgs } from 'node:util'
import { admin, client, defaultChrome, log, repoDir, run, setupStage, sleep } from './stage.mjs'

const { values } = parseArgs({
  options: {
    polyfin: { type: 'string', default: process.env.POLYFIN_BIN ?? join(repoDir, 'bin/polyfin') },
    'database-url': { type: 'string', default: process.env.SCREENSHOTS_DATABASE_URL },
    chrome: { type: 'string', default: process.env.CHROME_PATH ?? defaultChrome() },
  },
})

async function submit(page, endpoint, expected) {
  const [response] = await Promise.all([
    page.waitForResponse(
      (r) =>
        r.request().method() === 'POST' && new URL(r.url()).pathname === '/admin/api/' + endpoint,
    ),
    page.locator('form button[type="submit"]').click(),
  ])
  assert.equal(response.status(), expected, endpoint)
  return response
}

async function makeBackup(server, passphrase) {
  const api = client(server.url)
  await api.signIn(admin)
  const settings = await api.put('/admin/api/settings', {
    language: 'en',
    serverName: 'First run',
    quickConnectEnabled: true,
    backups: true,
    backupPassphrase: passphrase,
  })
  assert.equal(settings.backupPassphraseSet, true)
  const tasks = await api.get('/admin/api/tasks')
  const task = tasks.find((t) => t.key === 'BackUpDatabase')
  assert.ok(task, 'The backup task is available')
  await api.post('/admin/api/tasks/' + task.id + '/run')
  for (let i = 0; i < 300; i++) {
    const { folder } = await api.get('/admin/api/backup/files')
    if (folder.length) {
      assert.equal(folder.length, 1)
      assert.equal(folder[0].encrypted, true)
      return join(settings.backupFolderDefault, folder[0].name)
    }
    await sleep(200)
  }
  throw new Error('The server did not finish its backup')
}

async function firstRun(browser, server, width) {
  const context = await browser.createBrowserContext()
  const page = await context.newPage()
  await page.setViewport({ width, height: 844 })
  await page.goto(server.url + '/admin/', { waitUntil: 'load' })
  await page.locator('[placeholder="XXXX-XXXX"]').fill(server.setupCode)
  return page
}

async function checkWidth(page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
  assert.ok(overflow <= 0, `Setup scrolls sideways by ${overflow}px`)
}

await run(async () => {
  const databaseUrl = values['database-url']
  if (!databaseUrl) throw new Error('Set SCREENSHOTS_DATABASE_URL or give --database-url')
  const { browser, freshServer } = await setupStage({ ...values, databaseUrl })
  const original = await freshServer()
  const setup = await firstRun(browser, original, 1366)
  await setup.locator('input[autocomplete="username"]').fill(admin.name)
  const fields = await setup.$$('input[autocomplete="new-password"]')
  assert.equal(fields.length, 2)
  for (const field of fields) await field.type(admin.password)
  await checkWidth(setup)
  await submit(setup, 'setup', 201)
  await setup.waitForSelector('form input[autocomplete="new-password"]', { hidden: true })
  await setup.browserContext().close()
  log('Created the first administrator in Chrome')
  const passphrase = randomBytes(18).toString('hex')
  const file = await makeBackup(original, passphrase)
  const restored = await freshServer()
  const page = await firstRun(browser, restored, 390)
  await page.locator('::-p-aria(Restore a backup instead)').click()
  const upload = await page.waitForSelector('input[type="file"]')
  await upload.uploadFile(file)
  await submit(page, 'setup/restore/upload', 200)
  const field = page.locator('form input[type="password"]')
  await field.fill('incorrect passphrase')
  const rejected = await submit(page, 'setup/restore/unlock', 400)
  assert.equal((await rejected.json()).error, 'wrong_passphrase')
  await page.waitForSelector('form input[type="password"][aria-invalid="true"]:enabled')
  await checkWidth(page)
  await page.setViewport({ width: 844, height: 390 })
  await checkWidth(page)
  await field.fill(passphrase)
  await submit(page, 'setup/restore/unlock', 200)
  await page.waitForSelector('form input[type="password"]', { hidden: true })
  await page.setViewport({ width: 390, height: 844 })
  await checkWidth(page)
  await submit(page, 'setup/restore', 202)
  log('Restoring an encrypted backup after correcting the passphrase')
  await page.waitForSelector('input[autocomplete="current-password"]', { timeout: 90000 })
  await page.locator('input[autocomplete="username"]').fill(admin.name)
  await page.locator('input[autocomplete="current-password"]').fill(admin.password)
  await submit(page, 'session', 200)
  await page.waitForSelector('input[autocomplete="current-password"]', { hidden: true })
  const settings = await page.evaluate(async () => {
    const response = await fetch('/admin/api/settings')
    const data = await response.json()
    return { status: response.status, name: data.serverName }
  })
  assert.deepEqual(settings, { status: 200, name: 'First run' })
  log('Signed in on the restored server and verified its settings')
})
