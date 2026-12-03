import { spawn, spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { once } from 'node:events'
import { mkdir, mkdtemp, realpath, rm, writeFile } from 'node:fs/promises'
import { basename, dirname, join } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'

const repository = await realpath(fileURLToPath(new URL('../../', import.meta.url)))
const evidence = fileURLToPath(new URL('.', import.meta.url))
const label = process.argv[2] ?? 'edge-smoke'
if (!/^[a-z0-9][a-z0-9-]{0,63}$/.test(label)) throw new Error('Invalid evidence filename prefix')

const state = join(repository, '.devknowledge')
await mkdir(state, { recursive: true })
if (await realpath(state) !== state) throw new Error('Expected a repository-local test directory')
const scratch = await mkdtemp(join(state, 'widget-smoke-'))
const binary = join(scratch, 'devknowledge.exe')
const config = join(scratch, 'config.toml')
let application
let lines
let rendered
try {
  const build = spawnSync('go', ['build', '-o', binary, './cmd/devknowledge'], {
    cwd: repository, timeout: 60000, windowsHide: true,
  })
  if (build.status !== 0) throw new Error('Could not build the verification binary. Build the frontend first.')

  await writeFile(config, '[server]\nport = 0\n')
  application = spawn(binary, ['serve'], {
    cwd: scratch,
    env: { ...process.env, MODE: 'local', DEVKNOWLEDGE_CONFIG: config,
      DEVKNOWLEDGE_MYSQL_DSN: 'probe@tcp(127.0.0.1:1)/dk_verify' },
    stdio: ['ignore', 'ignore', 'pipe'],
    windowsHide: true,
  })
  lines = createInterface({ input: application.stderr })
  const port = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('Local startup timed out')), 12000)
    application.once('error', error => { clearTimeout(timer); reject(error) })
    lines.once('close', () => {
      clearTimeout(timer)
      reject(new Error('Local app exited before reporting health'))
    })
    lines.once('line', line => {
      clearTimeout(timer)
      try {
        const health = JSON.parse(line)
        if (!Number.isInteger(health.port) || health.status !== 'degraded' || health.db !== 'down') {
          throw new Error('Expected a listening port and degraded database health')
        }
        resolve(health.port)
      } catch (error) {
        reject(error)
      }
    })
  })

  const edge = join(process.env['ProgramFiles(x86)'] ?? 'C:/Program Files (x86)',
    'Microsoft', 'Edge', 'Application', 'msedge.exe')
  const page = spawnSync(edge, ['--headless=new', '--disable-gpu', '--no-first-run',
    '--disable-background-networking', '--disable-component-update', '--no-default-browser-check',
    '--disable-crash-reporter', '--no-proxy-server', '--virtual-time-budget=5000', '--dump-dom',
    '--user-data-dir=' + join(scratch, 'profile'), 'http://127.0.0.1:' + port + '/'],
  { encoding: 'utf8', timeout: 40000, windowsHide: true })
  rendered = page.stdout ?? ''
  if (page.status !== 0 || !rendered.includes('MySQL 暂不可用') || !rendered.includes('只读')) {
    throw new Error('Edge did not confirm the live read-only widget')
  }
} finally {
  lines?.close()
  if (application && application.exitCode === null && application.signalCode === null) {
    const closed = once(application, 'close')
    if (application.kill()) await closed
  }
  const resolved = await realpath(scratch)
  if (dirname(resolved) !== state || !basename(resolved).startsWith('widget-smoke-')) {
    throw new Error('Test directory resolved outside the repository-local state directory')
  }
  await rm(resolved, { recursive: true, force: true, maxRetries: 4, retryDelay: 250 })
}

const dom = label + '-dom.txt'
await writeFile(join(evidence, dom), rendered, { encoding: 'utf8', flag: 'wx' })
const result = {
  observed_at_utc: new Date().toISOString(),
  platform: process.platform,
  command: 'node review-evidence/2026-11-28-gate-b/edge-smoke.mjs ' + label,
  browser: 'Microsoft Edge headless',
  fixture: 'F1 db-down',
  checks: { read_only_label: true, mysql_unavailable_detail: true },
  dom,
  dom_sha256: createHash('sha256').update(rendered, 'utf8').digest('hex'),
  scratch_removed: true,
}
await writeFile(join(evidence, label + '.json'), JSON.stringify(result, null, 2) + '\n',
  { encoding: 'utf8', flag: 'wx' })
console.log('Edge displayed the F1 read-only state. Archived the rendered DOM and verification result.')
