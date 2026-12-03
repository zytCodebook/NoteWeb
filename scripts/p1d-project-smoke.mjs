import assert from 'node:assert/strict'
import { mkdir, readFile, writeFile } from 'node:fs/promises'
import { join } from 'node:path'

const agents = Buffer.from('# Existing agent rules\r\n')
const task = 'Alpha/Tasks (one).md'

export async function seedProject(mainRoot) {
  await Promise.all([mkdir(join(mainRoot, 'Alpha')), mkdir(join(mainRoot, 'Beta'))])
  await Promise.all([
    writeFile(join(mainRoot, task), "---\ntitle: 'Task [A] (v1)'\n---\n# Tasks\n\n[Outside](../Beta/Outside.md)\n\nprojectscopefixture\n\n" +
      Array.from({ length: 70 }, (_, n) => '## Section ' + n + '\n\nEvidence placeholder.\n\n').join('')),
    writeFile(join(mainRoot, 'Alpha', 'Tests.md'), '# Tests\n'),
    writeFile(join(mainRoot, 'Alpha', 'AGENTS.md'), agents),
    writeFile(join(mainRoot, 'Beta', 'Outside.md'), '# Outside\n\nprojectscopefixture\n'),
  ])
}

export async function projectSmoke({ browser, api, base, mainRoot, workspaceId, downloads, until, searchAvailable = true }) {
  const checks = []
  const checked = label => { checks.push(label); console.log('PASS ' + label) }
  const q = JSON.stringify
  await browser.send('Page.enable')
  await browser.send('Page.bringToFront')
  await browser.send('Emulation.setFocusEmulationEnabled', { enabled: true })
  await browser.send('Emulation.setDeviceMetricsOverride', { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false })
  await browser.send('Browser.grantPermissions', { origin: base, permissions: ['clipboardReadWrite', 'clipboardSanitizedWrite'] })
  await mkdir(downloads)
  await browser.send('Browser.setDownloadBehavior', { behavior: 'allow', downloadPath: downloads })
  async function evaluate(expression) {
    const reply = await browser.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true })
    if (reply.exceptionDetails) throw new Error(reply.exceptionDetails.exception?.description ?? 'Browser evaluation failed')
    return reply.result.value
  }
  const wait = (expr, label) => until(async () => {
    try { return await evaluate(expr) }
    catch (error) { if (!/context.*(destroyed|not found)|find context/i.test(error.message)) throw error }
  }, label)
  const click = async (expr, label) => {
    await wait('!!(' + expr + ')', label)
    assert(await evaluate('(' + expr + ').click();true'))
  }
  const byText = (text, selector = 'button, a') => click(
    'Array.from(document.querySelectorAll(' + q(selector) + ')).find(el=>el.offsetWidth && !el.disabled && el.textContent.trim()===' + q(text) + ')', text)
  const set = async (selector, value, event = 'input') => {
    await wait('!!document.querySelector(' + q(selector) + ')', selector)
    await evaluate('(() => { const el = document.querySelector(' + q(selector) + '); el.value=' + q(value) +
      '; el.dispatchEvent(new Event(' + q(event) + ',{bubbles:true})); return true })()')
  }
  const confirm = text => wait('document.querySelector("[role=status]")?.textContent.includes(' + q(text) + ')', text)
  const title = text => wait('document.querySelector(".reader-content article h1")?.textContent===' + q(text), text)
  const key = async (name, code, windowsVirtualKeyCode, modifiers) => {
    for (const type of ['rawKeyDown', 'keyUp']) await browser.send('Input.dispatchKeyEvent', { type, key: name, code, windowsVirtualKeyCode, modifiers })
  }
  const workspace = '/api/workspaces/' + workspaceId
  await browser.send('Page.navigate', { url: base })
  await byText('New Project', 'a')
  await set('#new-project-name', 'Acceptance Project')
  await set('#new-project-description', 'Local notes and evidence')
  await byText('Create Project')
  await byText('Project Settings')
  await set('#project-phase', 'Verification')
  await byText('Save Project Details')
  await confirm('Project details saved.')
  const projectId = await evaluate('location.pathname.split("/")[2]')
  const projectURL = '/api/projects/' + projectId
  const bind = async name => {
    await set('#binding-workspace', workspaceId, 'change')
    await byText(name, '.project-picker button')
    await byText('Use this folder')
    await byText('Save Binding')
    await confirm('Workspace binding saved.')
  }
  const shortcut = async (key, file) => {
    await set('#shortcut-key', key, 'change')
    await byText(file, 'form:last-of-type .project-picker button')
    await byText('Save Shortcut')
    await confirm('Shortcut saved.')
  }
  await bind('Alpha')
  await shortcut('tasks', 'Tasks (one).md')
  await shortcut('tests', 'Tests.md')
  const currentProject = await api(projectURL)
  assert.equal(currentProject.phase, 'Verification')
  await api(projectURL, 'PATCH', { phase: 'Verified', expectedRevision: currentProject.revision })
  await set('#project-phase', 'Stale phase')
  await byText('Save Project Details')
  await wait('document.querySelector("[role=alert]")?.textContent.includes("Reload the latest revision")', 'stale project write rejected in the browser')
  assert.equal((await api(projectURL)).phase, 'Verified')
  await byText('Reload project')
  await wait('document.querySelector("#project-phase")?.value==="Verified"', 'reload returns the latest project')
  if (searchAvailable) {
    await until(async () => {
      const result = await api('/api/search?scope=all&projectId=' + projectId + '&q=projectscopefixture')
      return result.hits.length === 1 && result.hits[0].relativePath === task
    }, 'real MySQL project filters a sibling note', 15000)
  }
  await byText('Overview')
  await byText('Find Note Ctrl+K')
  await wait('document.querySelector("#search-scope option:checked")?.textContent==="This project"', 'project overview defaults to project search')
  await set('#find-note', 'projectscopefixture')
  if (searchAvailable) {
    await wait('document.querySelectorAll(".search-hit").length===1 && document.querySelector(".search-hit strong")?.textContent==="Task [A] (v1)"', 'project search excludes matching sibling')
  } else {
    await wait('document.querySelector(".search-freshness")?.textContent.includes("Volume rules are unconfirmed") && !document.querySelector(".search-hit")', 'unconfirmed project search exposes the volume gate')
  }
  await key('Escape', 'Escape', 27, 0)
  await byText('Tests', 'a')
  await title('Tests')
  await byText('Acceptance Project')
  await byText('Tasks', 'a')
  await title('Tasks')
  await wait('!document.querySelector("#reader-tree")?.textContent.includes("Outside.md")', 'project tree filters sibling')
  await until(async () => (await api('/api/recents')).recents.some(item => item.projectId === projectId && item.relativePath === task), 'recent labeled with the project')
  await evaluate('document.querySelector(".reader-content article h2:nth-of-type(35)").scrollIntoView(); true')
  const offset = await evaluate('window.scrollY')
  assert(offset > 1500)
  await until(async () => (await api('/api/recents')).recents.find(item => item.relativePath === task)?.position?.scrollOffset > 1500,
    'reader saves a nonzero position')
  await browser.send('Page.navigate', { url: base })
  await click('document.querySelector("a[href*=resume]")', 'Workbench Continue Reading')
  await title('Tasks')
  await wait('window.scrollY > 1500', 'Workbench restores saved reading position')
  await byText('Edit')
  const source = await evaluate('document.querySelector(".editor-source").value')
  await set('.editor-source', source + '\nExecution evidence saved in the project.\n')
  await key('s', 'KeyS', 83, 2)
  await until(async () => (await readFile(join(mainRoot, task), 'utf8')).includes('Execution evidence saved in the project.'), 'shared editor saves execution evidence')
  await wait('document.querySelector(".editor-state")?.textContent==="Saved"', 'editor acknowledges save')
  await byText('Read', '.editor-toolbar button')
  await byText('Outside', 'article a')
  await title('Outside')
  await wait('!new URL(location.href).searchParams.has("projectId")', 'outside link reopens Personal Knowledge')
  await api(workspace, 'PATCH', { accessMode: 'read_only' })
  await browser.send('Page.navigate', { url: base + '/projects/' + projectId })
  await byText('Tasks', 'a')
  await title('Tasks')
  await wait('document.querySelector(".edit-action")?.disabled', 'read-only project shortcut disables Edit')
  checked('AC-05 project creation and details, binding, task/test shortcuts, scoped tree, recent context and position, and read-only inheritance')

  await byText('Settings', '.app-nav a')
  await set('#global-rules', '- Global rule, revised')
  await byText('Save Global Rules')
  await confirm('Global rules saved.')
  await byText('Projects', '.app-nav a')
  await byText('Acceptance Project', '.project-view a')
  await byText('Rules and Export')
  await set('#project-rules-source', '- Project-specific rule')
  await byText('Save Project Rules')
  await wait('document.querySelector("#inherited-rules")?.textContent.includes("Global rule, revised")', 'inherit latest global rules')
  await click('Array.from(document.querySelectorAll(".project-picker label")).find(el=>el.textContent.trim()==="Tasks (one).md")?.querySelector("input")', 'select special reference')
  await wait('document.querySelector("#rules-preview")?.textContent.includes("Tasks%20%28one%29.md")', 'encoded reference')
  const preview = await evaluate('document.querySelector("#rules-preview").textContent')
  const target = 'Tasks%20%28one%29.md'
  assert(preview.includes('- [Task \\[A\\] \\(v1\\)](' + target + ')'))
  assert(preview.replaceAll('\r\n', '\n').includes('## Global rules\n\n- Global rule, revised\n\n## Project rules\n\n- Project-specific rule'))
  assert.equal(await evaluate('document.querySelector(".project-form code").textContent'), 'Alpha/AGENTS.md')
  assert.equal(decodeURIComponent(target), 'Tasks (one).md')
  async function copyPreview() {
    await byText('Copy')
    await wait(`(() => {
      const failure = document.querySelector('.project-form [role=alert]')
      if (failure?.textContent.includes('Clipboard')) throw new Error(failure.textContent + ' Focus: ' + document.hasFocus())
      return [...document.querySelectorAll('[role=status]')].some(el => el.textContent.includes('Copied AGENTS.md.'))
    })()`, 'copied AGENTS.md')
  }
  await copyPreview()
  const clipboard = await evaluate('navigator.clipboard.readText()')
  await byText('Download AGENTS.md')
  const download = await until(() => readFile(join(downloads, 'AGENTS.md')).catch(() => false), 'download file')
  assert.deepEqual(Buffer.from(preview), download)
  assert.deepEqual(Buffer.from(clipboard), download)
  assert.deepEqual(await readFile(join(mainRoot, 'Alpha', 'AGENTS.md')), agents)
  checked('AC-06 shared editor evidence, inherited and project rules, escaped references, identical preview/clipboard/download bytes, preserved AGENTS.md')

  await byText('Project Settings')
  await bind('Beta')
  await byText('Overview')
  await wait('Array.from(document.querySelectorAll(".workspace-list small")).filter(el=>el.textContent==="Reselect required").length===2', 'both previous shortcuts require reselection')
  await byText('Open Project Documents')
  await wait('!document.querySelector(".document-tabs")?.textContent.includes("Tasks (one).md") && document.querySelector("#reader-tree")?.textContent.includes("Outside.md")', 'old session filtered in new project scope')
  await byText('Acceptance Project')
  await byText('Rules and Export')
  await wait('document.querySelector("#rules-preview") && !document.querySelector("#rules-preview").textContent.includes("Tasks%20")', 'old reference cleared')
  await byText('Project Settings')
  await shortcut('tasks', 'Outside.md')
  await byText('Overview')
  await byText('Tasks', 'a')
  await title('Outside')
  await byText('Open in Personal Knowledge')
  await wait('document.querySelector(".document-tabs")?.textContent.includes("Tasks (one).md")', 'old session preserved in Personal Knowledge')
  await byText('Projects', '.app-nav a')
  await byText('New Project', 'button')
  await set('#new-project-name', 'Unbound Project')
  await byText('Create Project')
  await byText('Rules and Export')
  await wait('document.querySelector("#rules-preview") && !document.querySelector(".project-picker")', 'unbound preview without picker')
  await copyPreview()
  assert((await evaluate('navigator.clipboard.readText()')).includes('Global rule, revised'))
  checked('P1-PROJECT-01 stale revision rejected and reloaded; rebind clears export references, preserves tabs, requires shortcut reselection, and permits unbound export')
  return checks
}

