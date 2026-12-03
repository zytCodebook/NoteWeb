import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { once } from 'node:events'
import { mkdir, mkdtemp, readFile, realpath, rename, rm, writeFile } from 'node:fs/promises'
import { arch, cpus, platform, release, totalmem } from 'node:os'
import { basename, dirname, isAbsolute, join, relative, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'
import { setTimeout as pause } from 'node:timers/promises'

import { openMySQLFixture } from './p1-mysql-fixture.mjs'
import { projectSmoke, seedProject } from './p1d-project-smoke.mjs'
import { releaseSmoke, seedRelease } from './p1e-release-smoke.mjs'

const mode = process.argv[2]
if (!['benchmark', 'browser', 'project', 'release', 'release-fixture'].includes(mode) || process.platform !== 'win32') throw new Error('Usage on Windows: node scripts/verify-p1c-search.mjs benchmark|browser|project|release|release-fixture [report.json]')
const repo = await realpath(fileURLToPath(new URL('../', import.meta.url)))
await mkdir(join(repo, '.devknowledge'), { recursive: true })
const state = await realpath(join(repo, '.devknowledge'))
assert.equal(dirname(state), repo)
const scratch = await mkdtemp(join(state, 'p1c-verify-'))
const edgePath = process.env.P1B_EDGE ?? 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
const production = mode === 'release'
const binary = production && process.env.P1_RELEASE_BINARY
  ? await realpath(process.env.P1_RELEASE_BINARY)
  : join(scratch, production ? 'devknowledge.exe' : 'devknowledge.test.exe')
const mysqlDir = join(scratch, 'mysql')
const config = join(scratch, 'app.toml')
const mainRoot = join(scratch, 'Primary Notes')
const secondRoot = join(scratch, 'Secondary Notes')
const excludedRoot = join(scratch, 'Unconfirmed Notes')
const restrictedRunner = process.env.P1B_EDGE_RESTRICTED_RUNNER === '1'
let mysql, app, edge, browser

function command(file, args, options = {}) {
  const result = spawnSync(file, args, { cwd: repo, windowsHide: true, timeout: 120000, encoding: 'utf8', ...options })
  if (result.status !== 0) throw new Error(`${basename(file)} failed (${result.status ?? result.error?.code}). ${options.safeOutput ? result.stdout + result.stderr : ''}`)
  return result.stdout
}

function start(file, args, options = {}) {
  return spawn(file, args, { cwd: scratch, windowsHide: true, stdio: 'ignore', ...options })
}

async function stop(child) {
  if (!child || child.exitCode !== null || child.signalCode) return
  const closed = once(child, 'close')
  if (child.kill()) await closed
}

async function until(check, description, wait = 15000) {
  const deadline = Date.now() + wait
  do {
    const value = await check()
    if (value) return value
    await pause(80)
  } while (Date.now() < deadline)
  throw new Error('Timed out: ' + description)
}

const entry = production ? [] : ['-test.run=TestSearchFixtureProcess', '--']
async function acceptApp(env) {
  app = start(binary, [...entry, 'serve'], { env, stdio: ['ignore', 'ignore', 'pipe'] })
  const lines = createInterface({ input: app.stderr })
  const startup = await Promise.race([once(lines, 'line'), pause(12000, null, { ref: false })])
  assert(startup, 'application did not report readiness')
  const health = JSON.parse(startup[0])
  assert.equal(health.status, 'ok')
  return `http://127.0.0.1:${health.port}`
}

async function session(base) {
  const response = await fetch(base + '/api/session')
  const cookie = response.headers.getSetCookie().map(value => value.split(';')[0]).join('; ')
  const token = (await response.json()).csrf
  assert(token && cookie, 'local session unavailable')
  return async (path, method = 'GET', data) => {
    const resp = await fetch(base + path, { method, headers: {
      Cookie: cookie, ...(method === 'GET' ? {} : { Origin: base, 'Content-Type': 'application/json', 'X-DevKnowledge-CSRF': token }),
    }, body: data === undefined ? undefined : JSON.stringify(data), signal: AbortSignal.timeout(120000) })
    const result = resp.status === 204 ? {} : await resp.json()
    assert(resp.ok, `${method} ${path.split('?')[0]} returned ${resp.status} ${result.error?.code ?? ''}`)
    return result
  }
}

const query = (q, tags = []) => {
  const params = new URLSearchParams({ scope: 'all' })
  if (q) params.set('q', q)
  for (const item of tags) params.append('tag', item)
  return '/api/search?' + params
}

function front(title, tags, body) {
  return `---\ntitle: ${title}\ntags: [${tags.join(', ')}]\n---\n\n${body}\n`
}

async function makeCorpus() {
  const paths = []
  for (let group = 0; group < 100; group++) {
    const folder = join(mainRoot, `batch-${String(group).padStart(3, '0')}`)
    await mkdir(folder)
    const work = []
    for (let item = 0; item < 100; item++) {
      const id = group * 100 + item
      let name = `Note-${String(id).padStart(5, '0')}.md`
      let title = `Research entry ${id}`
      const tags = ['research', item % 2 ? 'reference' : 'fieldwork']
      const canaries = []
      if (id === 0) name = 'FilenameCanary.md'
      if (id === 1) title = 'IndexTitleCanary'
      if (id === 2) tags.push('tagcanary')
      if (id === 3) canaries.push('极地调度')
      if (id === 4) canaries.push('龘与短词回退')
      if (item === 5) { canaries.push('filtercanary'); if (group % 4 === 0) tags.push('selected') }
      const body = `# Observations\n\nField notebook ${id}. 数据采集和整理流程。调试服务并复核结果。\n\n` +
        'The team reviews telemetry, validates independent observations, and compares measurements with the reference sample.\n\n'.repeat(4) +
        '记录实验步骤以及复验结果，便于下一轮对照。\n\n' + canaries.join('\n')
      const data = front(title, tags, body)
      paths.push(Buffer.byteLength(data))
      work.push(writeFile(join(folder, name), data))
    }
    await Promise.all(work)
  }
  return { notes: paths.length, directories: 100, corpusBytes: paths.reduce((a, b) => a + b, 0) }
}

function statistics(samples) {
  const ordered = [...samples].sort((a, b) => a - b)
  const middle = Math.floor(ordered.length / 2)
  const median = ordered.length % 2 ? ordered[middle] : (ordered[middle - 1] + ordered[middle]) / 2
  const rounded = value => Math.round(value * 1000) / 1000
  return { samples: ordered.length, medianMs: rounded(median), p95Ms: rounded(ordered[Math.ceil(.95 * ordered.length) - 1]), maxMs: rounded(ordered.at(-1)) }
}

async function benchmark(id, env, database) {
  await stop(app)
  const corpus = await makeCorpus()
  console.log(`Starting cold reindex of ${corpus.notes} notes`)
  const begin = performance.now()
  const output = command(binary, [...entry, 'reindex', '--workspace', id], { env, timeout: 900000 })
  const coldMs = performance.now() - begin
  const rebuilt = JSON.parse(output.split(/\r?\n/).find(line => line.startsWith('[')))[0]
  assert.equal(rebuilt.notes, 10000)
  assert.equal(rebuilt.state, 'current')
  assert.equal(rebuilt.generation, 1, 'expected an empty derived index before timing')
  console.log(`Cold reindex ${Math.round(coldMs)} ms`)
  const base = await acceptApp(env)
  const api = await session(base)
  const queries = [
    ['filename', 'filenamecanary', [], 'filename', 1], ['title', 'indextitlecanary', [], 'title', 1],
    ['tag', 'tagcanary', [], 'tag', 1], ['body_ngram', '极地调度', [], 'body', 1],
    ['single_han', '龘', [], 'body', 1], ['tag_filter', 'filtercanary', ['selected', 'research'], 'body', 24],
    ['tag_only', '', ['tagcanary'], undefined, 1],
  ]
  const config = queries.map(([name, text, tags, field, count]) => ({ name, text, tags, field, count, samples: [] }))
  const verify = async test => {
    const result = await api(query(test.text, test.tags))
    assert.equal(result.hits.length, test.count, test.name)
    assert(result.hits.every(hit => hit.matchedField === test.field && hit.workspaceId === id), test.name)
    if (test.name === 'tag_filter') assert(result.nextCursor, 'expected 25 qualifying notes and a second page')
  }
  for (const test of config) await verify(test)
  for (let sample = 0; sample < 21; sample++) {
    for (const test of config) {
      const start = performance.now()
      await verify(test)
      test.samples.push(performance.now() - start)
    }
    if ((sample + 1) % 7 === 0) console.log(`Search samples ${sample + 1}/21 per query`)
  }
  return {
    mode, environment: { platform: platform(), release: release(), arch: arch(), cpu: cpus()[0].model, logicalCPUs: cpus().length,
      memoryGiB: Math.round(totalmem() / 2 ** 30), node: process.version, go: command('go', ['version']).trim(), database },
    profile: 'test-only byte-exact on generated NTFS roots; regular app index, storage and HTTP handlers',
    corpus, coldIndexMs: Math.round(coldMs), targets: { coldIndexMs: 60000, queryP95Ms: 300 },
    queries: Object.fromEntries(config.map(test => [test.name, statistics(test.samples)])),
  }
}

async function connectEdge() {
  const profile = join(scratch, 'edge-profile')
  const flags = restrictedRunner ? ['--no-sandbox', '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'] : []
  edge = start(edgePath, ['--headless=new', '--no-first-run', '--disable-gpu', '--in-process-gpu', '--no-proxy-server',
    '--disable-background-networking', '--disable-component-update', '--no-default-browser-check',
    '--remote-debugging-port=0', '--user-data-dir=' + profile, ...flags, 'about:blank'])
  const port = await until(async () => (await readFile(join(profile, 'DevToolsActivePort'), 'utf8').catch(() => '')).split(/\r?\n/)[0], 'Edge startup')
  const response = await fetch(`http://127.0.0.1:${port}/json/list`)
  const pages = await response.json()
  const socket = new WebSocket(pages.find(page => page.type === 'page').webSocketDebuggerUrl)
  await new Promise((resolve, reject) => { socket.onopen = resolve; socket.onerror = reject })
  const pending = new Map()
  let nextID = 0
  socket.onmessage = ({ data }) => {
    const reply = JSON.parse(data)
    const call = pending.get(reply.id)
    if (!call) return
    pending.delete(reply.id)
    clearTimeout(call.timer)
    if (reply.error) call.reject(new Error(reply.error.message)); else call.resolve(reply.result)
  }
  socket.onclose = () => {
    for (const call of pending.values()) { clearTimeout(call.timer); call.reject(new Error('Edge DevTools closed')) }
    pending.clear()
  }
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const id = ++nextID
    const timer = setTimeout(() => { pending.delete(id); reject(new Error('DevTools timed out: ' + method)) }, 10000)
    pending.set(id, { resolve, reject, timer })
    socket.send(JSON.stringify({ id, method, params }))
  })
  return { send, async close() { await send('Browser.close').catch(() => {}); socket.close() } }
}

async function browserSmoke(env, first, second, excluded, database) {
  await stop(app)
  await Promise.all([
    writeFile(join(mainRoot, 'Editor.md'), front('Draft Anchor', ['common'], '# An existing buffer')),
    writeFile(join(mainRoot, 'FilenameNeedle.md'), front('Filename Hit', ['common'], '# Plain text')),
    writeFile(join(mainRoot, 'Body.md'), front('Body Hit', ['common'], '# Body body\n\n中Go and polartextcanary <img src=x onerror=alert(1)>')),
    writeFile(join(secondRoot, 'Tag.md'), front('Tag Hit', ['common', 'tagcanary'], '# Different workspace')),
    writeFile(join(excludedRoot, 'Secret.md'), front('Excluded Hit', ['secret'], '# polartextcanary')),
    ...Array.from({ length: 26 }, (_, i) => writeFile(join(secondRoot, `Page-${i}.md`), front(`Result ${i}`, ['pagegroup'], 'pagingcanary'))),
  ])
  for (const item of [first, second]) command(binary, [...entry, 'reindex', '--workspace', item.workspaceId], { env })
  const base = await acceptApp(env)
  const api = await session(base)
  const read = await api(query('polartextcanary'))
  assert.deepEqual(read.hits.map(hit => hit.title), ['Body Hit'])
  assert(read.freshness.some(status => status.workspaceId === excluded.workspaceId && status.reason === 'path_key_fold_unconfirmed'), 'expected actual Windows fold gate on unrelated root')

  browser = await connectEdge()
  await browser.send('Page.enable')
  await browser.send('Emulation.setDeviceMetricsOverride', { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false })
  const checks = []
  const checked = label => { checks.push(label); console.log('PASS ' + label) }
  const q = JSON.stringify
  async function evaluate(expression) {
    const value = await browser.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })
    if (value.exceptionDetails) throw new Error(value.exceptionDetails.exception?.description ?? 'Browser evaluation failed')
    return value.result.value
  }
  const wait = (expression, label) => until(async () => {
    try { return await evaluate(expression) }
    catch (error) { if (!/context.*(destroyed|not found)|find context/i.test(error.message)) throw error }
  }, label)
  const button = async (text, selector = 'button, a') => {
    const find = `Array.from(document.querySelectorAll(${q(selector)})).find(el=>el.offsetWidth && !el.disabled && el.textContent.trim()===${q(text)})`
    await wait(`!!(${find})`, text)
    await evaluate(`(${find}).click(); true`)
  }
  const click = async selector => {
    await wait(`!!document.querySelector(${q(selector)})`, selector)
    await evaluate(`document.querySelector(${q(selector)}).click(); true`)
  }
  const input = (selector, value, event = 'input') => evaluate(`(() => { const field=document.querySelector(${q(selector)}); field.value=${q(value)}; field.dispatchEvent(new Event(${q(event)},{bubbles:true})); return true })()`)
  const key = async (name, code, windowsVirtualKeyCode, modifiers = 0) => {
    for (const type of ['rawKeyDown', 'keyUp']) await browser.send('Input.dispatchKeyEvent', { type, key: name, code, windowsVirtualKeyCode, modifiers })
  }
  const escape = () => key('Escape', 'Escape', 27)
  const search = text => input('#find-note', text)
  const open = () => button('Find Note Ctrl+K')
  const hit = async title => {
    const cell = `Array.from(document.querySelectorAll('.search-hit')).find(el=>el.querySelector('strong').textContent===${q(title)})`
    await wait(`!!(${cell})`, 'result ' + title)
    await evaluate(`(${cell}).click(); true`)
  }
  const tag = async name => {
    const cell = `Array.from(document.querySelectorAll('.search-tag-grid label')).find(el=>el.textContent.trim()===${q(name)})`
    await wait(`!!(${cell})`, 'tag ' + name)
    await evaluate(`(${cell}).querySelector('input').click(); true`)
  }
  const visibleTitle = title => wait(`document.querySelector('.reader-content article h1')?.textContent?.includes(${q(title)})`, title)
  await browser.send('Page.navigate', { url: base + '/' })
  await wait('!!document.querySelector(".workbench button[aria-haspopup=dialog]")', 'Workbench mounted')
  await evaluate(`document.querySelector('.workbench button[aria-haspopup=dialog]').focus(); window.fixtureSearchRequests=[];
    { const fetchImpl=window.fetch; window.fetch=(url, options)=>{ if(String(url).startsWith('/api/search?')) window.fixtureSearchRequests.push(String(url)); return fetchImpl(url, options) } } true`)
  await key('k', 'KeyK', 75, 2)
  await wait('!!document.querySelector("dialog[open] #find-note")', 'global Ctrl+K')
  await wait('document.querySelector(".search-freshness")?.textContent.includes("Volume rules are unconfirmed")', 'unconfirmed freshness')
  assert.equal(await evaluate('window.fixtureSearchRequests.length'), 0)
  await escape()
  await wait('!document.querySelector("dialog[open]") && document.activeElement.textContent.includes("Find Note")', 'Esc returns focus')
  await open()
  await search('filenameNeedle')
  await wait('document.querySelector(".search-hit mark")?.textContent === "FilenameNeedle"', 'filename highlighting')
  assert.equal(await evaluate('new URL(window.fixtureSearchRequests.at(-1),location.href).searchParams.get("scope")'), 'all')
  await hit('Filename Hit')
  await visibleTitle('Plain text')
  checked('Workbench global search, filename match and open, Ctrl+K, Esc and unfocused query gate')

  await open()
  await wait('document.querySelector("#search-scope")?.value === "workspace"', 'document defaults to workspace scope')
  await search('中')
  await wait('document.querySelector(".search-hit mark")?.textContent === "中"', 'single Han literal fallback')
  assert.equal(await evaluate('new URL(window.fixtureSearchRequests.at(-1),location.href).searchParams.get("workspaceId")'), first.workspaceId)
  await hit('Body Hit')
  await visibleTitle('Body body')
  await open()
  await search('polartextcanary')
  await wait('document.querySelector(".search-hit mark")?.textContent === "polartextcanary"', 'body match')
  assert.equal(await evaluate('document.querySelectorAll(".search-hit img").length'), 0)
  assert(await evaluate('document.querySelector(".search-snippet")?.textContent.includes("<img src=x")'))
  await escape()
  await open()
  await search('Draft Anchor')
  await hit('Draft Anchor')
  await button('Edit')
  await input('.editor-source', '# Unsaved browser buffer\n')
  await open()
  await input('#search-scope', 'all', 'change')
  await tag('tagcanary')
  await tag('common')
  await wait('document.querySelector(".search-hit strong")?.textContent === "Tag Hit"', 'tag-only multi-selection')
  assert.equal(await evaluate('document.querySelector("#find-note").value'), '')
  await hit('Tag Hit')
  await visibleTitle('Different workspace')
  assert.equal(new URL(await evaluate('location.href')).pathname, '/knowledge/' + second.workspaceId)
  await open()
  await search('Draft Anchor')
  await wait('document.querySelector(".workbench-dialog")?.textContent.includes("No matching notes.")', 'workspace scope excludes sibling workspaces')
  await input('#search-scope', 'all', 'change')
  await hit('Draft Anchor')
  await wait('document.querySelector(".editor-source")?.value === "# Unsaved browser buffer\\n"', 'dirty in-memory tab restored across workspace navigation')
  checked('Workspace scoping, single Han and body snippets, tag-only filters, cross-workspace navigation and dirty buffer retention')

  await open()
  await input('#search-scope', 'all', 'change')
  await search('pagingcanary')
  await wait('document.querySelectorAll(".search-hit").length === 24', 'first cursor page')
  await button('Load more')
  await wait('document.querySelectorAll(".search-hit").length === 26', 'second cursor page')
  assert.equal(new Set(await evaluate('Array.from(document.querySelectorAll(".search-hit strong"), el=>el.textContent)')).size, 26)
  await evaluate(`{ const previous=window.fetch; window.fetch=(url,options)=>String(url).includes('q=filenameNeedle')
    ? previous(url,{...options,signal:undefined}).then(reply=>new Promise(resolve=>{window.releaseOldSearch=()=>{window.fetch=previous;resolve(reply)}}))
    : previous(url,options) } true`)
  await search('filenameNeedle')
  await wait('typeof window.releaseOldSearch === "function"', 'held stale response')
  await search('polartextcanary')
  await wait('document.querySelector(".search-hit strong")?.textContent === "Body Hit"', 'new search wins')
  await evaluate('window.releaseOldSearch(); true')
  await pause(250)
  assert.equal(await evaluate('document.querySelector(".search-hit strong")?.textContent'), 'Body Hit')
  assert(await evaluate('document.querySelector(".search-freshness").textContent.includes("Volume rules are unconfirmed")'))
  checked('Cursor pagination, late-response discard and actual unconfirmed workspace exclusion')

  await writeFile(join(mainRoot, 'Body.md'), front('Edited Outside', ['common'], '# Changed externally\n\n外部重扫 freshcanary'))
  await until(async () => (await api(query('freshcanary'))).hits.length === 1, 'watch and incremental reconciliation', 12000)
  await search('freshcanary')
  await wait('document.querySelector(".search-hit strong")?.textContent === "Edited Outside"', 'external edit is searchable in Edge')
  await hit('Edited Outside')
  await visibleTitle('Changed externally')
  await writeFile(join(mainRoot, 'Editor.md'), front('Externally Updated Draft Anchor', ['common'], '# Updated disk version'))
  await until(async () => (await api(query('Externally Updated Draft Anchor'))).hits.length === 1, 'changed dirty note is searchable', 12000)
  await open()
  await search('Externally Updated Draft Anchor')
  await hit('Externally Updated Draft Anchor')
  await wait('document.querySelector(".editor-source")?.value === "# Unsaved browser buffer\\n" && document.querySelector(".editor-state")?.textContent === "Conflict"', 'reopen detects the disk conflict and preserves the dirty buffer')
  await rename(secondRoot, secondRoot + '-offline')
  await open()
  await input('#search-scope', 'all', 'change')
  await search('tagcanary')
  await wait('document.querySelector(".search-freshness")?.textContent.includes("Workspace folder is unavailable") && document.querySelector(".workbench-dialog")?.textContent.includes("No matching notes.")', 'offline results excluded and pending visible')
  checked('External reconciliation, clean tab refresh, dirty tab conflict and unavailable workspace exclusion')
  return { mode, database, runtime: 'Edge against the embedded Go fixture binary', restrictedRunner, checks }
}

try {
  await Promise.all([mkdir(mainRoot), mkdir(secondRoot), mkdir(excludedRoot)])
  await writeFile(config, '[server]\nport = 0\n')
  if (!production) command('go', ['test', '-c', '-tags', 'p1cverify', '-o', binary, './cmd/devknowledge'], { safeOutput: true })
  else if (!process.env.P1_RELEASE_BINARY) command('go', ['build', '-trimpath', '-o', binary, './cmd/devknowledge'], { safeOutput: true })
  mysql = await openMySQLFixture({ directory: mysqlDir })
  const { version: databaseVersion, ngramTokenSize } = mysql.facts
  const env = { ...process.env, MODE: 'local', DEVKNOWLEDGE_CONFIG: config,
    DEVKNOWLEDGE_APP_DATA: join(scratch, 'private'), DEVKNOWLEDGE_MYSQL_DSN: mysql.dsn,
    ...(!production ? { P1C_FIXTURE_ROOTS: [mainRoot, secondRoot].join(';') } : {}) }
  command(binary, [...entry, 'migrate', 'up'], { env })
  const base = await acceptApp(env)
  const api = await session(base)
  const register = rootPath => api('/api/workspaces', 'POST', { rootPath, accessMode: 'read_write' })
  let report
  if (production || mode === 'release-fixture') {
    await seedRelease(mainRoot, secondRoot, excludedRoot)
    await seedProject(mainRoot)
    browser = await connectEdge()
    const acceptance = await releaseSmoke({ browser, api, base, mainRoot, otherRoot: secondRoot, nestedRepo: excludedRoot, until })
    const projectChecks = await projectSmoke({ browser, api, base, mainRoot, workspaceId: acceptance.firstId, searchAvailable: acceptance.searchAvailable,
      downloads: join(scratch, 'downloads'), until })
    const version = await browser.send('Browser.getVersion')
    const binaryVersion = production ? JSON.parse(command(binary, ['version'], { safeOutput: true })) : undefined
    report = { mode, runtime: production ? 'embedded production executable' : 'embedded fixture executable with synthetic profiles',
      database: databaseVersion, ngramTokenSize: ngramTokenSize, browser: version.product, node: process.version,
      go: command('go', ['version'], { safeOutput: true }).trim(), git: command('git', ['--version'], { safeOutput: true }).trim(),
      binarySHA256: createHash('sha256').update(await readFile(binary)).digest('hex'), binaryVersion,
      platform: platform(), release: release(), architecture: arch(), restrictedRunner,
      blocks: acceptance.blocks, checks: [...acceptance.checks, ...projectChecks],
      gitSnapshotSHA256: acceptance.gitSnapshotSHA256, gitFileCount: acceptance.gitFileCount, workspaceProfileReasons: acceptance.profileReasons }
  } else if (mode === 'benchmark') {
    const first = await register(mainRoot)
    report = await benchmark(first.workspaceId, env, { version: databaseVersion, ngramTokenSize: ngramTokenSize })
  } else if (mode === 'project') {
    const first = await register(mainRoot)
    await stop(app)
    await seedProject(mainRoot)
    command(binary, [...entry, 'reindex', '--workspace', first.workspaceId], { env })
    const projectBase = await acceptApp(env)
    browser = await connectEdge()
    const checks = await projectSmoke({ browser, api: await session(projectBase), base: projectBase, mainRoot, workspaceId: first.workspaceId,
      downloads: join(scratch, 'downloads'), until })
    const version = await browser.send('Browser.getVersion')
    report = { mode, database: databaseVersion, ngramTokenSize: ngramTokenSize, browser: version.product,
      userAgent: version.userAgent, runtime: 'Embedded Go fixture binary', restrictedRunner,
      platform: platform(), release: release(), architecture: arch(), checks }
  }
  else report = await browserSmoke(env, await register(mainRoot), await register(secondRoot), await register(excludedRoot), databaseVersion)
  report.databaseFixture = mysql.facts
  report.binarySHA256 ??= createHash('sha256').update(await readFile(binary)).digest('hex')
  const contents = JSON.stringify(report, null, 2) + '\n'
  if (process.argv[3]) {
    const requested = resolve(process.argv[3])
    const output = join(await realpath(dirname(requested)), basename(requested))
    const rel = relative(repo, output)
    assert(rel && !isAbsolute(rel) && rel !== '..' && !rel.startsWith('..\\'), 'report must be within the repository')
    await writeFile(output, contents, { flag: 'wx' })
  }
  console.log(contents)
} finally {
  try {
    if (browser) await browser.close()
    await stop(edge)
    await stop(app)
  } finally {
    try { await mysql?.stop() }
    finally { await removeScratch() }
  }
}

async function removeScratch() {
  const target = await realpath(scratch)
  assert.equal(dirname(target), state)
  assert(basename(target).startsWith('p1c-verify-'))
  await rm(target, { recursive: true, force: true, maxRetries: 8, retryDelay: 250 })
}
