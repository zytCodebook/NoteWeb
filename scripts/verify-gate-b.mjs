import { spawn, spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { lstat, mkdir, mkdtemp, readdir, readFile, realpath, rm, writeFile } from 'node:fs/promises'
import { basename, dirname, join, relative, sep } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('..', import.meta.url))
const windows = process.platform === 'win32'
const state = join(root, '.devknowledge')
const report = {
  platform: `${process.platform}/${process.arch}`,
  started_utc: new Date().toISOString(),
  checks: [],
  manual: ['Independent read-only review', 'Owner clean-run replay and approval'],
}

const sourceRoots = ['.gitignore', 'AGENTS.md', 'README.md', 'go.mod', 'go.sum',
  'cmd', 'docs', 'internal', 'migrations', 'scripts', 'web/embed.go', 'web/index.html',
  'web/package.json', 'web/pnpm-lock.yaml', 'web/src', 'web/tsconfig.json', 'web/vite.config.ts']

const hash = bytes => createHash('sha256').update(bytes).digest('hex')

async function exportSource(from, to, files) {
  const entries = await readdir(from, { withFileTypes: true })
  await mkdir(to, { recursive: true })
  for (const entry of entries) {
    const source = join(from, entry.name)
    const target = join(to, entry.name)
    if (entry.isDirectory()) {
      await exportSource(source, target, files)
    } else if (entry.isFile()) {
      const body = await readFile(source)
      await writeFile(target, body)
      files.push({ path: relative(root, source).split(sep).join('/'), sha256: hash(body) })
    } else {
      throw new Error('A clean source export requires regular files and directories')
    }
  }
}

async function stage(source) {
  const files = []
  for (const name of sourceRoots) {
    const from = join(root, name)
    const to = join(source, name)
    const stat = await lstat(from)
    if (stat.isDirectory()) {
      await exportSource(from, to, files)
      continue
    }
    if (!stat.isFile()) throw new Error(`Expected a regular source file: ${name}`)
    const body = await readFile(from)
    await mkdir(dirname(to), { recursive: true })
    await writeFile(to, body)
    files.push({ path: name, sha256: hash(body) })
  }
  files.sort((left, right) => left.path < right.path ? -1 : left.path > right.path ? 1 : 0)
  report.source = {
    method: 'manifest-verified clean export',
    files,
    sha256: hash(files.map(file => file.path + '\0' + file.sha256 + '\n').join('')),
  }
  for (const file of files) {
    if (hash(await readFile(join(source, file.path))) !== file.sha256) {
      throw new Error(`Source export mismatch: ${file.path}`)
    }
  }
}

function scrub(output) {
  let text = output ?? ''
  for (const name of ['DEVKNOWLEDGE_TEST_MYSQL_DSN', 'DEVKNOWLEDGE_MYSQL_DSN',
    'DEVKNOWLEDGE_CONFIG', 'USERPROFILE', 'HOME']) {
    const value = process.env[name]
    if (value) text = text.replaceAll(value, '[redacted]')
  }
  return text.replaceAll(root, '[workspace]/').replaceAll(root.replaceAll('\\', '/'), '[workspace]/')
}

function record(name, status, outcome = {}) {
  report.checks.push({ name, status, ...outcome })
  process.stderr.write(`${status.toUpperCase()} ${name}\n`)
}

function run(name, bin, args, cwd, env = process.env, expected = 0, expectedText = '') {
  const result = spawnSync(bin, args, { cwd, env, encoding: 'utf8', timeout: 300000, maxBuffer: 4 << 20,
    windowsHide: true })
  const stdout = scrub(result.stdout)
  const stderr = scrub(result.stderr)
  const passed = !result.error && result.status === expected &&
    (!expectedText || (stdout + stderr).includes(expectedText))
  record(name, passed ? 'pass' : 'fail', {
    command: [basename(bin), ...args.map(scrub)].join(' '),
    exit_code: result.status,
    stdout,
    stderr,
    ...(result.error ? { error: scrub(result.error.message) } : {}),
  })
  return passed
}

function pnpm(name, args, cwd, env) {
  // Only the fixed pnpm arguments below are passed to cmd.exe.
  return windows
    ? run(name, 'cmd.exe', ['/d', '/s', '/c', `corepack pnpm ${args.join(' ')}`], cwd, env)
    : run(name, 'corepack', ['pnpm', ...args], cwd, env)
}

async function checkDevProxy(binary, source, env) {
  const cfg = join(source, 'proxy-probe.toml')
  await writeFile(cfg, '[server]\nport = 0\n')
  const app = spawn(binary, ['serve'], {
    cwd: source,
    env: { ...env, MODE: 'local', DEVKNOWLEDGE_CONFIG: cfg, DEVKNOWLEDGE_APP_DATA: join(source, 'probe-app-data'),
      DEVKNOWLEDGE_MYSQL_DSN: 'probe@tcp(127.0.0.1:1)/dk_verify' },
    stdio: ['ignore', 'ignore', 'pipe'],
    windowsHide: true,
  })
  const lines = createInterface({ input: app.stderr })
  try {
    const port = await new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('Local HTTP startup timed out')), 12000)
      app.once('error', error => { clearTimeout(timeout); reject(error) })
      lines.once('close', () => { clearTimeout(timeout); reject(new Error('Local HTTP process exited')) })
      lines.once('line', line => {
        clearTimeout(timeout)
        try {
          const port = JSON.parse(line).port
          if (!Number.isInteger(port) || port < 1) throw new Error('missing local port')
          resolve(port)
        } catch {
          reject(new Error('Local HTTP process did not report a port'))
        }
      })
    })
    const probe = [
      "import { createServer } from 'vite'",
      'const server = await createServer({ server: { port: 0, strictPort: true }, logLevel: "error" })',
      'try {',
      '  await server.listen()',
      '  const port = server.httpServer.address().port',
      '  const response = await fetch("http://127.0.0.1:" + port + "/healthz")',
      '  const health = await response.json()',
      '  if (!response.ok || health.status !== "degraded" || health.db !== "down") throw new Error("proxy health mismatch")',
      '  console.log("Vite proxy returned live loopback health")',
      '} finally { await server.close() }',
    ].join('\n')
    run('B4 Vite health proxy', process.execPath, ['--input-type=module', '-e', probe],
      join(source, 'web'), { ...env, DEVKNOWLEDGE_DEV_PORT: String(port) })
  } catch (error) {
    record('B4 Vite health proxy', 'fail', { error: scrub(error.message) })
  } finally {
    lines.close()
    if (app.exitCode === null && app.signalCode === null) {
      await new Promise(resolve => {
        app.once('close', resolve)
        if (!app.kill()) resolve()
      })
    }
  }
}

await mkdir(state, { recursive: true })
const resolvedWorkspace = await realpath(root)
const resolvedState = await realpath(state)
if (resolvedState !== join(resolvedWorkspace, '.devknowledge')) {
  throw new Error('Verification state must resolve inside the project')
}
const source = await mkdtemp(join(state, 'gate-b-export-'))
try {
  await stage(source)
  const env = { ...process.env, npm_config_store_dir: process.env.npm_config_store_dir ?? join(state, 'pnpm-store') }
  const frontend = join(source, 'web')
  const pkg = JSON.parse(await readFile(join(frontend, 'package.json'), 'utf8'))
  const versionChecks = [
    run('4 Go toolchain', 'go', ['version'], source, env),
    run('5 os.Root API', 'go', ['doc', 'os.Root'], source, env),
    run('B4 Node toolchain', process.execPath, ['--version'], source, env),
    pnpm('B4 pnpm toolchain', ['--version'], frontend, env),
  ]
  const pnpmVersion = report.checks.find(check => check.name === 'B4 pnpm toolchain').stdout.trim()
  const locks = (await readdir(join(root, 'web'))).filter(name => [
    'pnpm-lock.yaml', 'package-lock.json', 'yarn.lock', 'bun.lockb', 'bun.lock',
  ].includes(name))
  record('6 Lockfile policy', locks.length === 1 && locks[0] === 'pnpm-lock.yaml' &&
    pkg.packageManager === 'pnpm@' + pnpmVersion ? 'pass' : 'fail', { lockfiles: locks })
  if (versionChecks.every(Boolean) &&
      pnpm('7 Frozen dependencies', ['install', '--frozen-lockfile'], frontend, env) &&
      pnpm('8 Type check', ['run', 'type-check'], frontend, env) &&
      pnpm('9 Frontend build', ['run', 'build'], frontend, env) &&
      run('1 Backend build', 'go', ['build', './...'], source, env)) {
    run('2 Backend vet', 'go', ['vet', './...'], source, env)
    run('3, 10–13, 15–26, 31 Go verification', 'go', ['test', '-count=1', '-v', './...'], source, env)
    if (!process.env.DEVKNOWLEDGE_TEST_MYSQL_DSN) {
      record('10 and 13 Live MySQL fixtures', 'pending', { reason: 'DEVKNOWLEDGE_TEST_MYSQL_DSN not set' })
    }
    await mkdir(join(source, 'bin'))
    const binary = join(source, 'bin', windows ? 'devknowledge.exe' : 'devknowledge')
    if (run('B5 Embedded binary build', 'go', ['build', '-o', relative(source, binary), './cmd/devknowledge'], source, env)) {
      run('14 Cloud mode rejection', binary, ['serve'], source, { ...env, MODE: 'cloud', DEVKNOWLEDGE_CONFIG: '' },
        1, 'unsupported in this build')
      await checkDevProxy(binary, source, env)
    }
  }
} catch (error) {
  record('Gate B runner', 'fail', { error: scrub(error.message) })
} finally {
  try {
    const resolvedSource = await realpath(source)
    if (dirname(resolvedSource) !== resolvedState || !basename(resolvedSource).startsWith('gate-b-export-')) {
      throw new Error('Verification export resolved outside its temporary directory')
    }
    await rm(resolvedSource, { recursive: true, force: true, maxRetries: 3, retryDelay: 100 })
  } catch (error) {
    record('Clean export disposal', 'fail', { error: scrub(error.message) })
  }
}

report.automated_status = report.checks.some(check => check.status === 'fail') ? 'failed' :
  report.checks.some(check => check.status === 'pending') ? 'incomplete' : 'passed'
console.log(JSON.stringify(report, null, 2))
process.exitCode = report.automated_status === 'passed' ? 0 : 1
