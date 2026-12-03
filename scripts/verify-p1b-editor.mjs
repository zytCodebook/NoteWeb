import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { once } from 'node:events'
import { mkdir, mkdtemp, readFile, realpath, rm, writeFile } from 'node:fs/promises'
import { basename, dirname, isAbsolute, join, relative, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'
import { setTimeout as pause } from 'node:timers/promises'

import { openMySQLFixture } from './p1-mysql-fixture.mjs'

const repo = await realpath(fileURLToPath(new URL('../', import.meta.url)))
const state = await realpath(join(repo, '.devknowledge'))
assert.equal(dirname(state), repo)
const scratch = await mkdtemp(join(state, 'p1b-editor-'))
const binary = process.env.P1_RELEASE_BINARY ? await realpath(process.env.P1_RELEASE_BINARY) : join(scratch, 'devknowledge.exe')
const mysqlDirectory = join(scratch, 'mysql')
const workspace = join(scratch, 'Editor Fixture')
const other = join(scratch, 'Second Fixture')
const edgePath = process.env.P1B_EDGE ?? 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const config = join(scratch, 'app.toml')
let database, app, edge, cdp
const checks = []

function run(file, args, options = {}) {
  const child = spawnSync(file, args, { cwd: repo, encoding: 'utf8', windowsHide: true, timeout: 60000, ...options })
  if (child.status !== 0) throw new Error(`${basename(file)} exited unsuccessfully (${child.status ?? child.error?.code ?? 'signal'})`)
  return child.stdout
}

function start(file, args, options = {}) {
  return spawn(file, args, { cwd: scratch, windowsHide: true, stdio: ['ignore', 'ignore', 'ignore'], ...options })
}

async function stop(child) {
  if (!child || child.exitCode !== null || child.signalCode) return
  const closed = once(child, 'close')
  if (child.kill()) await closed
}

async function until(check, description, timeout = 12500) {
  const deadline = Date.now() + timeout
  do {
    const value = await check()
    if (value) return value
    await pause(60)
  } while (Date.now() < deadline)
  throw new Error('Timed out: ' + description)
}

async function devTools(url) {
  const ws = new WebSocket(url)
  await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject })
  let id = 0
  const pending = new Map()
  const external = []
  ws.onmessage = ({ data }) => {
    const reply = JSON.parse(data)
    if (reply.method === 'Network.requestWillBeSent' && reply.params.request.url.includes('invalid.example')) external.push(reply.params.request.url)
    if (!pending.has(reply.id)) return
    const { resolve, reject, timeout } = pending.get(reply.id)
    clearTimeout(timeout)
    pending.delete(reply.id)
    if (reply.error) reject(new Error(reply.error.message)); else resolve(reply.result)
  }
  ws.onclose = () => {
    for (const { reject, timeout, method } of pending.values()) { clearTimeout(timeout); reject(new Error('DevTools closed during ' + method)) }
    pending.clear()
  }
  function send(method, params = {}) {
    return new Promise((resolve, reject) => {
      const sequence = ++id
      const timeout = setTimeout(() => { pending.delete(sequence); reject(new Error('DevTools command timed out: ' + method)) }, 10000)
      pending.set(sequence, { resolve, reject, timeout, method })
      ws.send(JSON.stringify({ id: sequence, method, params }))
    })
  }
  async function evaluate(expression) {
    const response = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })
    if (response.exceptionDetails) throw new Error(response.exceptionDetails.exception?.description ?? 'Browser evaluation failed')
    return response.result.value
  }
  async function key(key, code, windowsVirtualKeyCode, modifiers = 0) {
    await send('Input.dispatchKeyEvent', { type: 'rawKeyDown', key, code, windowsVirtualKeyCode, modifiers })
    await send('Input.dispatchKeyEvent', { type: 'keyUp', key, code, windowsVirtualKeyCode, modifiers })
  }
  return { send, evaluate, key, external, close: () => ws.close() }
}

async function readWhilePublishing(path, encoding) {
  try { return await readFile(path, encoding) }
  catch (error) { if (error.code !== 'ENOENT') throw error }
}

const fixtureNote = `# Opening\n\n${'Reading paragraph.\n\n'.repeat(44)}## Ending\n\n${'More reading.\n\n'.repeat(24)}`
const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2ioAAAAASUVORK5CYII='

try {
  await Promise.all([mkdir(workspace), mkdir(other)])
  await writeFile(join(workspace, 'Read.md'), fixtureNote)
  await writeFile(join(other, 'Other.md'), '# Different workspace\n')
  await writeFile(config, '[server]\nport = 0\n')
  if (!process.env.P1_RELEASE_BINARY) run('go', ['build', '-o', binary, './cmd/devknowledge'])
  database = await openMySQLFixture({ directory: mysqlDirectory })
  const appEnv = { ...process.env, MODE: 'local', DEVKNOWLEDGE_CONFIG: config,
    DEVKNOWLEDGE_APP_DATA: join(scratch, 'private'), DEVKNOWLEDGE_MYSQL_DSN: database.dsn }
  run(binary, ['migrate', 'up'], { env: appEnv })

  async function startApp() {
    app = start(binary, ['serve'], { env: appEnv, stdio: ['ignore', 'ignore', 'pipe'] })
    const lines = createInterface({ input: app.stderr })
    const first = await Promise.race([once(lines, 'line'), pause(12000).then(() => { throw new Error('Application startup timed out') })])
    const status = JSON.parse(first[0])
    assert.equal(status.status, 'ok')
    assert(Number.isInteger(status.port))
    return `http://127.0.0.1:${status.port}`
  }
  let base = await startApp()
  const profile = join(scratch, 'edge-profile')
  const runnerFlags = process.env.P1B_EDGE_RESTRICTED_RUNNER === '1'
    ? ['--no-sandbox', '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'] : []
  edge = start(edgePath, ['--headless=new', '--no-first-run', '--disable-gpu', '--in-process-gpu', '--disable-background-networking',
    '--disable-component-update', '--no-default-browser-check', '--disable-crash-reporter', '--no-proxy-server',
    '--remote-debugging-port=0', '--user-data-dir=' + profile, ...runnerFlags, 'about:blank'])
  const devPort = await until(async () => (await readFile(join(profile, 'DevToolsActivePort'), 'utf8').catch(() => '')).split(/\r?\n/)[0], 'Edge DevTools startup')
  const pages = await (await fetch(`http://127.0.0.1:${devPort}/json/list`)).json()
  cdp = await devTools(pages.find(page => page.type === 'page').webSocketDebuggerUrl)
  await cdp.send('Network.enable')
  await cdp.send('Page.enable')
  const js = expression => cdp.evaluate(expression)
  const wait = (expression, label) => until(async () => {
    try { return await js(expression) }
    catch (error) { if (!/context.*(destroyed|not found)|find context/i.test(error.message)) throw error }
  }, label)
  const q = JSON.stringify
  const go = async url => { await cdp.send('Page.navigate', { url: base + url }); await wait('document.querySelector(".app-header") !== null', 'application mount') }
  const click = async (text, selector = 'button, a') => {
    const expression = `Array.from(document.querySelectorAll(${q(selector)})).find(el => el.offsetWidth && !el.disabled && el.textContent.trim() === ${q(text)})`
    await wait(`!!(${expression})`, text)
    await js(`(${expression}).click(); true`)
  }
  const clickSelector = async selector => {
    await wait(`!!document.querySelector(${q(selector)})`, selector)
    await js(`document.querySelector(${q(selector)}).click(); true`)
  }
  const fill = (selector, value) => js(`(() => { const field=document.querySelector(${q(selector)}); field.focus(); field.value=${q(value)}; field.dispatchEvent(new Event('input',{bubbles:true})); return true })()`)
  const hotkey = which => cdp.key(which, 'Key' + which.toUpperCase(), which.toUpperCase().charCodeAt(0), 2)
  const esc = () => cdp.key('Escape', 'Escape', 27)
  const resize = async width => { await cdp.send('Emulation.setDeviceMetricsOverride', { width, height: 900, deviceScaleFactor: 1, mobile: false }); await wait(`window.innerWidth===${width}`, 'viewport width') }
  const apiBody = (method, route, body) => js(`(async()=>{
    const auth=await (await fetch('/api/session')).json(); const response=await fetch(${q(route)}, { method:${q(method)},
    headers:{'Content-Type':'application/json','X-DevKnowledge-CSRF':auth.csrf},${body === undefined ? '' : `body:${q(JSON.stringify(body))},`} });
    return {status:response.status, body:await response.json()}; })()`)
  const checked = label => { checks.push(label); console.log('PASS ' + label) }

  await resize(1440)
  await go('/')
  const validPNG = await js(`(() => { const canvas=document.createElement('canvas'); canvas.width=canvas.height=1; return canvas.toDataURL('image/png').split(',')[1] })()`)
  const first = await apiBody('POST', '/api/workspaces', { rootPath: workspace, accessMode: 'read_write' })
  const second = await apiBody('POST', '/api/workspaces', { rootPath: other, accessMode: 'read_only' })
  assert.equal(first.status, 201)
  assert.equal(second.status, 201)
  const id = first.body.workspaceId
  const knowledge = '/knowledge/' + id
  const endpoint = '/api/workspaces/' + id
  await click('New Note')
  await click('Editor Fixture')
  await wait('!!document.querySelector("#note-destination")', 'new note name')
  await fill('#note-destination', 'Created.md')
  await click('Create Note')
  await wait('!!document.querySelector(".editor-source")', 'source mode after creation')
  assert.equal(await readFile(join(workspace, 'Created.md'), 'utf8'), '')
  assert.equal(await js('document.querySelector(".editor-panes").dataset.layout'), 'source')
  checked('Workbench New Note and blank canonical file')

  const authored = '---\ntags: [smoke, editor]\n---\n\n# Editor acceptance\n\n[Read](Read.md) [Missing](Missing.md) [Section](#second)\n\n<script>globalThis.executed=true</script>\n\n<svg id="authored-svg"><circle r="5"/></svg>\n\n![remote](https://invalid.example/remote.png)\n\n```go\npackage main\n```\n\n```mermaid\nflowchart TD\nA-->B\n```\n\n```mermaid\nflowchart TD\nA--invalid syntax\n```\n\n## Second\n\n'
  await fill('.editor-source', authored)
  const upload = async (fileName, type, bytes, oversized = false, event = 'paste') => js(`(() => {
    const area = document.querySelector('.editor-source'); area.setSelectionRange(area.value.length,area.value.length);
    area.dispatchEvent(new Event('select')); const transfer=new DataTransfer();
    const data=${oversized ? 'new Uint8Array(10*1024*1024+1)' : `Uint8Array.from(atob(${q(bytes)}), c=>c.charCodeAt(0))`};
    transfer.items.add(new File([data], ${q(fileName)}, {type:${q(type)}}));
    if (${q(event)}==='paste') area.dispatchEvent(new ClipboardEvent('paste',{clipboardData:transfer,bubbles:true,cancelable:true}));
    else area.dispatchEvent(new DragEvent('drop',{dataTransfer:transfer,bubbles:true,cancelable:true})); return true;
  })()`)
  await upload('too-big.png', 'image/png', '', true)
  await wait('document.querySelector(".reader-content").innerText.includes("10 MiB")', 'oversized image rejected')
  await upload('invalid.png', 'image/png', png, false, 'drop')
  await wait('document.querySelector(".reader-content").innerText.includes("10 MiB")', 'malformed image rejected by server')
  await upload('pixel.png', 'image/png', validPNG)
  await wait('document.querySelector(".editor-source").value.includes("assets/image-")', 'staged image inserted')
  await click('Preview')
  await wait('document.querySelector(".editor-panes").dataset.layout === "right"', 'right preview default')
  await wait('!!document.querySelector(".editor-preview .hljs-keyword") && !!document.querySelector(".editor-preview .reader-diagram svg") && !!document.querySelector(".editor-preview .diagram-fallback")', 'shared code and diagram rendering')
  await wait('document.querySelector(".editor-preview img[src*=staged-images]")?.naturalWidth === 1', 'staged image shown in preview')
  assert.equal(await js('window.executed === true || !!document.querySelector(".editor-preview script, .editor-preview #authored-svg")'), false)
  assert.equal(cdp.external.length, 0)
  const savedSource = await js('document.querySelector(".editor-source").value')
  await js(`document.querySelector('.editor-source').focus(); true`)
  await hotkey('s')
  await until(async () => (await readWhilePublishing(join(workspace, 'Created.md'), 'utf8')) === savedSource, 'Ctrl+S writes Markdown')
  const published = join(workspace, savedSource.match(/assets\/image-[\w]+\.png/)[0])
  await until(async () => (await readWhilePublishing(published))?.toString('base64') === validPNG, 'published relative asset')
  await wait('document.querySelector(".reader-content").innerText.includes("Index pending")', 'saved and pending index state')
  await click('Refresh Index Status')
  checked('AC-02 source, safe preview, Mermaid fallback, image limits, staged image and published assets')

  await click('Full Preview')
  await wait('document.querySelector(".editor-panes").dataset.layout === "full"', 'selected full preview')
  await click('Return to Source')
  await click('Preview')
  await click('Side by Side')
  await wait('document.querySelector(".editor-panes").dataset.layout === "split"', 'side-by-side layout')
  await resize(1090)
  await wait('document.querySelector(".editor-panes").dataset.layout === "full"', 'split fallback below 880 usable pixels')
  const usableWidth = () => js(`(() => { const node=document.querySelector('.reader-content'); const style=getComputedStyle(node); return Math.round(node.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight)); })()`)
  const splitBoundary = 1090 + 880 - await usableWidth()
  await resize(splitBoundary)
  await wait('document.querySelector(".editor-panes").dataset.layout === "split"', '880 usable pixels allows split')
  assert.equal(await usableWidth(), 880)
  await resize(1440)
  await wait('document.querySelector(".editor-panes").dataset.layout === "split"', 'split choice restored')
  await click('Close Preview')
  assert.equal(await js('document.querySelector(".editor-source").value'), savedSource)
  await click('Read')
  await wait('!!document.querySelector("#reader-outline")', 'reading outline rendered')
  await resize(1200)
  await wait('!!document.querySelector("#reader-outline")', '1200 keeps outline')
  await resize(1199)
  await wait('!document.querySelector("#reader-outline") && !!document.querySelector("#reader-tree")', '1199 hides outline first')
  await resize(959)
  await wait('!document.querySelector("#reader-tree")', '959 hides tree')
  await clickSelector('#toggle-tree')
  await wait('!!document.querySelector("#reader-tree")', 'temporary tree expansion')
  await esc()
  await wait('!document.querySelector("#reader-tree") && document.activeElement.id === "toggle-tree"', 'tree Escape restores focus')
  await resize(960)
  await wait('!!document.querySelector("#reader-tree")', '960 keeps tree')
  await resize(1440)
  await js('document.querySelector(".reader-controls button:nth-child(3)").focus(); true')
  await hotkey('k')
  await wait('!!document.querySelector("dialog[open] #find-note")', 'keyboard find overlay')
  await esc()
  await wait('!document.querySelector("dialog[open]") && document.activeElement.textContent.includes("Find Note")', 'dialog Escape restores focus')
  await click('Find Note Ctrl+K')
  await esc()
  const theme = value => js(`(() => { const menu=document.querySelector('[aria-label=Appearance]'); menu.value=${q(value)}; menu.dispatchEvent(new Event('change',{bubbles:true})); return true })()`)
  await theme('dark')
  await wait('document.documentElement.dataset.appearance === "dark" && getComputedStyle(document.querySelector("#reader-tree")).backgroundColor === "rgb(27, 38, 36)"', 'dark solid tree')
  await theme('light')
  await wait('document.documentElement.dataset.appearance === "light" && getComputedStyle(document.querySelector("#reader-tree")).backgroundColor === "rgb(255, 255, 255)"', 'light solid tree')
  assert.equal(await js('localStorage.getItem("devknowledge.appearance")'), 'light')
  await click('Missing')
  await wait('document.querySelector(".reader-content [role=alert]")?.textContent.includes("链接目标不存在")', 'missing link feedback')
  await click('Read', 'article a')
  await wait('document.querySelector(".note-path")?.textContent === "Read.md"', 'in-workspace link opens another tab')
  await click('Ending', '#reader-outline a')
  await wait('document.querySelector("#reader-outline [aria-current=location]")?.textContent === "Ending"', 'outline jump and highlight')
  checked('AC-03 layout fallbacks, toolbar and keyboard overlays, focus, light/dark, and reading links')

  await click('Created.md', '.document-tabs button')
  await click('Edit')
  const draftSource = savedSource + '\n# Recover me\n'
  await fill('.editor-source', draftSource)
  await js('document.querySelector(".editor-source").setSelectionRange(12,12); document.querySelector(".editor-source").dispatchEvent(new Event("select")); true')
  await click('Read.md', '.document-tabs button')
  await click('Created.md •', '.document-tabs button')
  await wait('document.querySelector(".editor-source")?.selectionStart === 12', 'tab restores caret')
  assert.equal(await js('document.querySelector(".editor-source").value'), draftSource)
  await click('全部工作区')
  await click('Second Fixture')
  await click('全部工作区')
  await click('Editor Fixture')
  await wait(`document.querySelector('.editor-source')?.value === ${q(draftSource)}`, 'workspace switch restores active buffer')
  await clickSelector('[aria-label="Close Created.md"]')
  await click('Cancel', 'dialog button')
  await wait('!!document.querySelector(".editor-source")', 'cancel retains tab')
  await until(async () => (await apiBody('GET', endpoint + '/draft?relativePath=Created.md')).body.draft?.source === draftSource, 'debounced draft persisted')
  await stop(app)
  base = await startApp()
  await go(knowledge + '?note=Created.md')
  await click('Restore Draft')
  await wait(`document.querySelector('.editor-source')?.value === ${q(draftSource)}`, 'draft recovered after application restart')
  const external = '# External disk edit\n'
  await writeFile(join(workspace, 'Created.md'), external)
  await hotkey('s')
  await click('Compare with Disk')
  await wait('document.querySelector(".compare-grid")?.textContent.includes("External disk edit") && document.querySelector(".compare-grid")?.textContent.includes("Recover me")', 'conflict comparison retains both versions')
  await esc()
  await click('Save as Copy')
  await fill('#note-destination', 'Conflict copy.md')
  await click('Save Copy')
  await until(async () => (await readFile(join(workspace, 'Conflict copy.md'), 'utf8').catch(() => '')) === draftSource, 'save as copy writes draft content')
  await wait('document.querySelector(".note-path")?.textContent === "Conflict copy.md" && !!document.querySelector(".editor-source")', 'copy becomes active after publication')
  assert.equal(await readFile(join(workspace, 'Created.md'), 'utf8'), external)
  await click('Created.md •', '.document-tabs button')
  await wait('document.querySelector(".note-path")?.textContent === "Created.md"', 'return to the conflicting tab')
  const oldDraft = (await apiBody('GET', endpoint + '/draft?relativePath=Created.md')).body
  await click('Discard and Reload')
  await click('Discard Changes', 'dialog button')
  await wait('document.querySelector(".reader-content article h1")?.textContent === "External disk edit"', 'discard reloads current disk version')
  const stale = await apiBody('PUT', endpoint + '/draft', { relativePath: 'Created.md', expectedDraftVersion: oldDraft.draftVersion, ...oldDraft.draft })
  assert.equal(stale.status, 409)
  assert.equal(stale.body.error.code, 'E_DRAFT_VERSION_CONFLICT')
  await click('Edit')
  await fill('.editor-source', '# Save and close\n')
  await clickSelector('[aria-label="Close Created.md"]')
  await click('Save and Close', 'dialog button')
  await wait(`!document.querySelector(${q('[aria-label="Close Created.md"]')})`, 'save and close waits for canonical save')
  assert.equal(await readFile(join(workspace, 'Created.md'), 'utf8'), '# Save and close\n')
  await wait('!!document.querySelector(".editor-source")', 'previous editor remains open')
  await js(`(() => {
    const original=window.fetch;
    window.fetch=(url, init) => typeof url==='string' && url.endsWith('/document') && init?.method==='PUT'
      ? original(url,init).then(response => new Promise(resolve => { window.releaseEditorSave=()=>{ window.fetch=original; resolve(response) } }))
      : original(url,init);
    return true;
  })()`)
  await fill('.editor-source', '# First save snapshot\n')
  await hotkey('s')
  await wait('typeof window.releaseEditorSave === "function"', 'first save response held')
  await fill('.editor-source', '# Latest buffer during save\n')
  await js('window.releaseEditorSave(); true')
  await wait('document.querySelector(".editor-state")?.textContent === "Unsaved"', 'new edit stays dirty after earlier save')
  assert.equal(await readFile(join(workspace, 'Conflict copy.md'), 'utf8'), '# First save snapshot\n')
  await until(async () => (await apiBody('GET', endpoint + '/draft?relativePath=Conflict+copy.md')).body.draft?.source === '# Latest buffer during save\n', 'latest buffer autosaved on new revision')
  await clickSelector('[aria-label="Close Conflict copy.md"]')
  await click('Discard Changes', 'dialog button')
  await wait(`!document.querySelector(${q('[aria-label="Close Conflict copy.md"]')})`, 'explicit discard closes the dirty tab')
  checked('AC-04 tabs, caret, autosave restart, compare, Save as Copy, discard tombstone, all close actions, and newer edits during Save')

  await go(knowledge + '?note=Conflict%20copy.md')
  await click('Edit')
  await fill('.editor-source', '# Retain this unsaved buffer\n')
  await click('Set Read-only')
  await wait('document.body.innerText.includes("Workspace is read-only") && document.querySelector(".editor-toolbar button")?.disabled', 'read-only disables persistence')
  assert.equal(await js('document.querySelector(".editor-source").value'), '# Retain this unsaved buffer\n')
  await click('Enable Writing')
  const changeSchema = dirty => database.execute('UPDATE schema_migrations SET dirty=' + (dirty ? '1' : '0') + ';')
  changeSchema(true)
  await wait('document.body.innerText.includes("数据库结构待处理") && document.querySelector(".editor-toolbar button")?.disabled', 'pending schema disables persistence')
  assert.equal(await js('document.querySelector(".editor-source").value'), '# Retain this unsaved buffer\n')
  changeSchema(false)
  await database?.stop()
  await wait('document.body.innerText.includes("MySQL") && document.querySelector(".editor-toolbar button")?.disabled', 'database outage disables persistence')
  await wait('[...document.querySelectorAll(".document-actions button")].length === 2 && [...document.querySelectorAll(".document-actions button")].every(button => button.disabled)', 'database outage disables rename and delete')
  assert.equal(await js('document.querySelector(".editor-source").value'), '# Retain this unsaved buffer\n')
  checked('Read-only, pending schema and database outage preserve the in-browser buffer')
  assert.equal((await apiBody('GET', endpoint + '/tree')).status, 200)
  assert.equal((await apiBody('GET', endpoint + '/document?relativePath=Conflict+copy.md')).status, 200)
  const rejected = await apiBody('POST', endpoint + '/document', { relativePath: 'Unavailable.md' })
  assert.equal(rejected.status, 503)
  assert.equal(rejected.body.error.code, 'E_DB_UNAVAILABLE')
  checked('Database outage leaves tree and document readable and rejects creation with 503 E_DB_UNAVAILABLE')
  const version = await cdp.send('Browser.getVersion')
  const report = JSON.stringify({ runtime: 'embedded Go binary', database: database.facts.version, databaseFixture: database.facts, browser: version.product,
    binarySHA256: createHash('sha256').update(await readFile(binary)).digest('hex'), checks }, null, 2) + '\n'
  if (process.env.P1_RELEASE_EDITOR_REPORT) {
    const requested = resolve(process.env.P1_RELEASE_EDITOR_REPORT)
    const output = join(await realpath(dirname(requested)), basename(requested))
    const rel = relative(repo, output)
    assert(rel && !isAbsolute(rel) && rel !== '..' && !rel.startsWith('..\\'), 'report must be within the repository')
    await writeFile(output, report, { flag: 'wx' })
  }
  console.log(report)
} finally {
  try {
    if (cdp) { await cdp.send('Browser.close').catch(() => {}); cdp.close() }
    await stop(edge)
    await stop(app)
  } finally {
    try { await database?.stop() }
    finally { await removeScratch() }
  }
}

async function removeScratch() {
  const resolved = await realpath(scratch)
  assert.equal(dirname(resolved), state)
  assert(basename(resolved).startsWith('p1b-editor-'))
  await rm(resolved, { recursive: true, force: true, maxRetries: 8, retryDelay: 300 })
}
