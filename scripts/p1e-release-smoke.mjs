import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { deflateSync } from 'node:zlib'
import { lstat, mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises'
import { dirname, join } from 'node:path'

const sha = bytes => createHash('sha256').update(bytes).digest('hex')
const original = '# Rename acceptance\r\n\r\nCanonical release fixture.\r\n'
const same = '---\ntags: [release-tag]\n---\n# Same\n\nreleasefind\n'

async function put(root, path, contents) {
  const file = join(root, path)
  await mkdir(dirname(file), { recursive: true })
  await writeFile(file, contents)
}

// Construct a tiny real Git repository without invoking any mutating Git command.
async function fixtureGit(root, count) {
  for (const path of ['.git/objects/info', '.git/objects/pack', '.git/refs/heads']) {
    await mkdir(join(root, path), { recursive: true })
  }
  await put(root, '.git/config', '[core]\nrepositoryformatversion = 0\nbare = false\nfilemode = false\n')
  await put(root, '.git/HEAD', 'ref: refs/heads/main\n')
  const object = async (type, content) => {
    const data = Buffer.concat([Buffer.from(type + ' ' + content.length + '\0'), content])
    const key = createHash('sha1').update(data).digest('hex')
    await put(root, '.git/objects/' + key.slice(0, 2) + '/' + key.slice(2), deflateSync(data))
    return key
  }
  const tree = await object('tree', Buffer.alloc(0))
  const blob = await object('blob', Buffer.from('# Staged fixture\n'))
  const stagedName = Buffer.from('staged note.md')
  const indexHeader = Buffer.alloc(12)
  indexHeader.write('DIRC')
  indexHeader.writeUInt32BE(2, 4)
  indexHeader.writeUInt32BE(1, 8)
  const indexEntry = Buffer.alloc((62 + stagedName.length + 1 + 7) & ~7)
  indexEntry.writeUInt32BE(0o100644, 24)
  Buffer.from(blob, 'hex').copy(indexEntry, 40)
  indexEntry.writeUInt16BE(stagedName.length, 60)
  stagedName.copy(indexEntry, 62)
  const index = Buffer.concat([indexHeader, indexEntry])
  await put(root, '.git/index', Buffer.concat([index, createHash('sha1').update(index).digest()]))
  await put(root, 'staged note.md', '# Unstaged fixture\n')
  let parent = ''
  for (let i = 1; i <= count; i++) {
    const who = 'Fixture <release@example.invalid> ' + (1760000000 + i) + ' +0000'
    parent = await object('commit', Buffer.from('tree ' + tree + '\n' + (parent ? 'parent ' + parent + '\n' : '') +
      'author ' + who + '\ncommitter ' + who + '\n\nFixture revision ' + i + '\n'))
  }
  if (parent) await put(root, '.git/refs/heads/main', parent + '\n')
}

export async function seedRelease(main, other, nestedRepo) {
  await fixtureGit(main, 26)
  await fixtureGit(nestedRepo, 1)
  await Promise.all([
    put(main, 'Start.md', original), put(main, 'same/Same.md', same),
    put(other, 'Same.md', same), put(nestedRepo, 'Section/Child.md', '# Child workspace\n'),
    put(nestedRepo, 'Sibling.md', '# Sibling outside registration\n'),
  ])
}

async function snapshot(root, at = '', target = {}) {
  for (const name of await readdir(join(root, at))) {
    const path = at ? at + '/' + name : name
    const info = await lstat(join(root, path), { bigint: true })
    if (info.isDirectory()) await snapshot(root, path, target)
    else if (info.isFile()) target[path] = { hash: sha(await readFile(join(root, path))), mtimeNs: String(info.mtimeNs) }
  }
  return target
}

export async function releaseSmoke({ browser, base, api, mainRoot, otherRoot, nestedRepo, until }) {
  const q = JSON.stringify
  async function evalJS(expression) {
    const reply = await browser.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true })
    if (reply.exceptionDetails) throw new Error(reply.exceptionDetails.exception?.description ?? 'browser evaluation failed')
    return reply.result.value
  }
  const wait = (expression, label) => until(async () => {
    try { return await evalJS(expression) }
    catch (err) { if (!/context.*(destroyed|not found)|find context/i.test(err.message)) throw err }
  }, label)
  const click = async (name, selector = 'button, a') => {
    const label = selector === '#reader-tree button' ? '(el.lastChild?.textContent ?? "").trim()' : 'el.textContent.trim()'
    const match = 'Array.from(document.querySelectorAll(' + q(selector) + ')).find(el=>el.offsetWidth && !el.disabled && ' + label + '===' + q(name) + ')'
    await wait('!!(' + match + ')', name)
    await evalJS('(' + match + ').focus(); (' + match + ').click(); true')
  }
  const at = async selector => {
    await wait('!!document.querySelector(' + q(selector) + ')', selector)
    await evalJS('document.querySelector(' + q(selector) + ').focus();document.querySelector(' + q(selector) + ').click();true')
  }
  const set = async (selector, value, event = 'input') => {
    await wait('!!document.querySelector(' + q(selector) + ')', selector)
    await evalJS('(() => {const el=document.querySelector(' + q(selector) + ');el.value=' + q(value) +
      ';el.dispatchEvent(new Event(' + q(event) + ',{bubbles:true}));return true})()')
  }
  const esc = async () => {
    for (const type of ['rawKeyDown', 'keyUp']) await browser.send('Input.dispatchKeyEvent', { type, key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 })
  }
  const navigate = route => browser.send('Page.navigate', { url: base + route })
  const page = text => wait('document.querySelector(".reader-content article h1")?.textContent===' + q(text), text)
  const closeTo = async name => {
    await esc()
    await wait('!document.querySelector("dialog[open]") && document.activeElement.textContent.trim()===' + q(name), 'Escape returns to ' + name)
  }
  const checks = []
  const blocks = []
  const checked = item => { checks.push(item); console.log('PASS ' + item) }
  await browser.send('Page.enable')
  await browser.send('Emulation.setDeviceMetricsOverride', { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false })
  await navigate('/')
  await click('New Note')
  await click('Register Workspace', 'dialog a')
  await set('#workspace-root', mainRoot)
  await set('#registration-mode', 'read_write', 'change')
  await click('\u6ce8\u518c\u5de5\u4f5c\u533a')
  await wait('location.pathname.startsWith("/knowledge/") && document.querySelector("#reader-tree")?.innerText.includes("Start.md")', 'registered first workspace from first-use guidance')
  await wait('document.querySelector("dialog h2")?.textContent==="New Note"', 'first use offers blank note after registering')
  await esc()
  await wait('!document.querySelector("dialog[open]")', 'close first-use note dialog')
  const firstId = await evalJS('location.pathname.split("/").at(-1)')
  await at('.app-nav a[href="/knowledge"]')
  await set('#workspace-root', otherRoot)
  await set('#registration-mode', 'read_only', 'change')
  await click('\u6ce8\u518c\u5de5\u4f5c\u533a')
  await wait('location.pathname.startsWith("/knowledge/") && document.querySelector("#reader-tree")?.innerText.includes("Same.md")', 'register the second workspace as read-only')
  const secondId = await evalJS('location.pathname.split("/").at(-1)')
  const registered = (await api('/api/workspaces')).workspaces
  const first = registered.find(w => w.workspaceId === firstId)
  const second = registered.find(w => w.workspaceId === secondId)
  assert.equal(second.accessMode, 'read_only')
  const profileReasons = [first.pathKeyReason, second.pathKeyReason]
  const searchAvailable = !profileReasons.includes('path_key_fold_unconfirmed')
  const ws = '/api/workspaces/' + firstId
  if (searchAvailable) {
    await api(ws + '/path-index/rebuild', 'POST')
    await api('/api/workspaces/' + secondId + '/path-index/rebuild', 'POST')
  }
  await at('.app-nav a[href="/knowledge"]')
  await at('.workspace-list a[href="/knowledge/' + firstId + '"]')
  await click('Start.md', '#reader-tree button')
  await page('Rename acceptance')
  await click('Edit')
  await set('.editor-source', '# In-memory buffer')
  await evalJS('document.querySelector(".editor-source").setSelectionRange(4,8);document.querySelector(".editor-source").dispatchEvent(new Event("select"));true')
  await at('.app-nav a[href="/knowledge"]')
  await at('.workspace-list a[href="/knowledge/' + secondId + '"]')
  await click('Same.md', '#reader-tree button')
  await page('Same')
  await wait('document.querySelector(".edit-action")?.disabled && [...document.querySelectorAll(".reader-controls button")].find(el=>el.textContent==="New Note")?.disabled', 'read-only blocks create and edit')
  await at('.app-nav a[href="/knowledge"]')
  await at('.workspace-list a[href="/knowledge/' + firstId + '"]')
  await wait('document.querySelector(".editor-source")?.value==="# In-memory buffer" && document.querySelector(".editor-source").selectionStart===4', 'tabs, buffer and caret survive workspace switch')

  await click('Find Note Ctrl+K')
  await wait('document.querySelector("#search-scope")?.value==="workspace"', 'document search defaults to workspace')
  await set('#find-note', 'releasefind')
  if (searchAvailable) await wait('document.querySelectorAll(".search-hit").length===1', 'workspace keyword result')
  else await wait('document.querySelector(".search-freshness")?.textContent.includes("Volume rules are unconfirmed") && !document.querySelector(".search-hit")', 'workspace search is fail-closed')
  await closeTo('Find Note Ctrl+K')
  await at('.app-nav a[href="/"]')
  await click('Find Note Ctrl+K')
  await wait('!!document.querySelector("#find-note") && !document.querySelector("#search-scope")', 'Workbench default search is global')
  await set('#find-note', 'releasefind')
  if (searchAvailable) {
    await wait('document.querySelectorAll(".search-hit").length===2', 'two distinct same-named global hits')
    const labels = await evalJS('[...document.querySelectorAll(".search-hit small")].map(node=>node.textContent)')
    assert.equal(new Set(labels).size, 2)
    await set('#find-note', '')
    await evalJS('[...document.querySelectorAll(".search-tag-grid label")].find(el=>el.textContent.trim()==="release-tag").querySelector("input").click();true')
    await wait('document.querySelectorAll(".search-hit").length===2', 'tag-only lookup finds both workspaces')
    checked('AC-01 keyword and tag-only search, workspace scope, and same-name result disambiguation')
  } else {
    await wait('document.querySelector(".search-freshness")?.textContent.includes("Volume rules are unconfirmed") && !document.querySelector(".search-hit")', 'Workbench search excludes unconfirmed roots')
    blocks.push({ id: 'AC-01', reason: 'path_key_fold_unconfirmed', missing: 'Keyword/tag hits and same-name differentiation on the production executable.' })
  }
  await closeTo('Find Note Ctrl+K')
  checked('AC-01 first-use registration, read-only guards, tab/caret/buffer retention and search scope controls')
  await at('.app-nav a[href="/knowledge"]')
  await at('.workspace-list a[href="/knowledge/' + firstId + '"]')
  await wait('document.querySelector(".editor-source")?.value==="# In-memory buffer"', 'return to edit session for rename')
  await click('Rename', '.document-actions button')
  await wait('document.querySelector("dialog h2")?.textContent==="Resolve edits first"', 'rename requires explicit dirty-buffer resolution')
  await closeTo('Rename')
  assert.equal(await evalJS('document.querySelector(".editor-source").value'), '# In-memory buffer')
  await click('Rename', '.document-actions button')
  await click('Discard Changes', 'dialog button')
  await set('#rename-destination', 'Renamed Note.md')
  await click('Rename Note', 'dialog button')
  await wait('new URL(location.href).searchParams.get("note")==="Renamed Note.md" && document.querySelector(".document-tabs").textContent.includes("Renamed Note.md")', 'rename rekeys the current tab')
  assert.equal(await readFile(join(mainRoot, 'Renamed Note.md'), 'utf8'), original)
  const recent = await until(async () => (await api('/api/recents')).recents.find(x => x.workspaceId === firstId && x.relativePath === 'Renamed Note.md'), 'rename rekeys recents')
  assert(recent.available)
  assert(!(await api('/api/recents')).recents.some(x => x.workspaceId === firstId && x.relativePath === 'Start.md'))

  for (const theme of ['dark', 'light']) {
    await set('.appearance select', theme, 'change')
    await wait('document.documentElement.dataset.appearance===' + q(theme), 'theme ' + theme)
    await click('Git', '.reader-controls button')
    await wait('document.querySelector(".git-branch")?.textContent.includes("main") && document.querySelector(".git-paths")?.textContent.includes("Renamed Note.md")', 'real repository branch and untracked path')
    assert(await evalJS('getComputedStyle(document.querySelector("dialog")).color !== getComputedStyle(document.querySelector("dialog")).backgroundColor'))
    await closeTo('Git')
  }
  const before = await snapshot(mainRoot)
  await click('Git', '.reader-controls button')
  await wait('!!document.querySelector(".git-paths")', 'git status')
  await click('History', 'dialog button')
  await wait('document.querySelectorAll(".git-commits li").length===25', 'first history page')
  await click('Load More History', 'dialog button')
  await wait('document.querySelectorAll(".git-commits li").length===26', 'second history page')
  await closeTo('Git')
  const after = await snapshot(mainRoot)
  assert.deepEqual(after, before)
  const gitDigest = sha(JSON.stringify(before))
  await click('Move to Trash', '.document-actions button')
  await click('Confirm Move to Trash', 'dialog button')
  await wait('!document.querySelector("#reader-tree")?.textContent.includes("Renamed Note.md")', 'deleted note leaves the tree')
  assert.equal(await readFile(join(mainRoot, 'Renamed Note.md')).catch(err => err.code), 'ENOENT')
  await click('Trash', '.reader-controls button')
  await at('button[aria-label="Restore Renamed Note.md"]')
  await esc()
  await wait('document.querySelector("dialog h2")?.textContent==="Workspace Trash" && document.activeElement.getAttribute("aria-label")==="Restore Renamed Note.md"', 'Escape cancels confirmation and restores row focus')
  const external = '# External file occupying original path\n'
  await put(mainRoot, 'Renamed Note.md', external)
  await at('button[aria-label="Restore Renamed Note.md"]')
  await click('Confirm Restore', 'dialog button')
  await wait('document.querySelector(".workspace-hashes")?.textContent.includes(' + q(sha(external)) + ') && document.querySelector(".workspace-hashes")?.textContent.includes(' + q(sha(original)) + ')', 'both occupied-path hashes shown')
  assert.equal(await readFile(join(mainRoot, 'Renamed Note.md'), 'utf8'), external)
  await rm(join(mainRoot, 'Renamed Note.md'))
  await click('Confirm Restore', 'dialog button')
  await wait('document.querySelector("dialog [role=status]")?.textContent.includes("Note restored")', 'confirmed restore completes')
  assert.equal(await readFile(join(mainRoot, 'Renamed Note.md'), 'utf8'), original)
  await closeTo('Trash')

  const child = await api('/api/workspaces', 'POST', { rootPath: join(nestedRepo, 'Section'), accessMode: 'read_write' })
  await navigate('/knowledge/' + child.workspaceId + '?note=Child.md')
  await page('Child workspace')
  await click('Git', '.reader-controls button')
  await wait('document.querySelector(".git-unavailable")?.textContent.includes("subdirectory of a Git worktree")', 'subdirectory Git reason')
  await closeTo('Git')
  await evalJS(`(() => {
    const network = window.fetch
    window.fetch = (url, init) => /\\/git\\/(status|log)(\\?|$)/.test(String(url))
      ? Promise.resolve(Response.json({ available: false, reason: 'git_missing' }))
      : network(url, init)
    window.releaseGitSimulation = () => { window.fetch = network }
    return true
  })()`)
  await click('Git', '.reader-controls button')
  await wait('document.querySelector(".git-unavailable")?.textContent.includes("No trusted Git installation was found")', 'missing Git reason in the browser simulation')
  await closeTo('Git')
  await evalJS('window.releaseGitSimulation();true')
  await click('Edit')
  await set('.editor-source', '# Child works without Git\n')
  await click('Rename', '.document-actions button')
  await click('Save', 'dialog button')
  await set('#rename-destination', 'Child renamed.md')
  await click('Rename Note', 'dialog button')
  await wait('new URL(location.href).searchParams.get("note")==="Child renamed.md"', 'Save before rename works after Git rejection')
  assert.equal(await readFile(join(nestedRepo, 'Section', 'Child renamed.md'), 'utf8'), '# Child works without Git\n')
  checked('AC-07 rename rekeys tab and recents; Trash conflict and confirmation; byte-exact restore; real Git paging, unchanged snapshot and subdirectory rejection')
  checked('AC-07 missing-Git UI via simulated API response; normal note reading and saving remain usable')
  blocks.push({ id: 'AC-07', reason: 'trusted_git_present', missing: 'Missing-Git branch on the installed Windows production executable. Covered by the Go fixture.' })
  return { checks, blocks, gitSnapshotSHA256: gitDigest, gitFileCount: Object.keys(before).length, firstId, searchAvailable, profileReasons }
}
