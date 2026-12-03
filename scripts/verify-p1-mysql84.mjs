import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { realpath, writeFile } from 'node:fs/promises'
import { basename, dirname, isAbsolute, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { openMySQLFixture } from './p1-mysql-fixture.mjs'

const repo = await realpath(fileURLToPath(new URL('../', import.meta.url)))
const requested = resolve(process.argv[2] ?? 'review-evidence/2026-12-02-p1-mysql84/go.json')
const output = join(await realpath(dirname(requested)), basename(requested))
const rel = relative(repo, output)
assert(rel && !isAbsolute(rel) && rel !== '..' && !rel.startsWith('..\\'), 'report must be within the repository')
process.env.P1_MYSQL_MODE = 'docker'
const started = performance.now()
const checks = []
let fixture
let failure
try {
  fixture = await openMySQLFixture({ emptySchema: true })
  const env = { ...process.env, DEVKNOWLEDGE_TEST_MYSQL_DSN: fixture.dsn }
  for (const args of [['test', '-count=1', './...'], ['vet', './...']]) {
    const before = performance.now()
    const result = spawnSync('go', args, { cwd: repo, env, encoding: 'utf8', windowsHide: true, timeout: 300000 })
    const packages = (result.stdout ?? '').split(/\r?\n/).filter(line => /^(ok|FAIL|\?)\s+devknowledge\/[\w/-]+(?:\s+[0-9.]+s|\s+\[no test files\]|\s+\[build failed\])?\s*$/.test(line))
    checks.push({ command: 'go ' + args.join(' '), exitCode: result.status, durationMs: Math.round(performance.now() - before), packages })
    if (result.status !== 0) process.exitCode = 1
  }
} catch (error) {
  failure = error.message
  process.exitCode = 1
} finally {
  await fixture?.stop()
}
const result = JSON.stringify({ database: fixture?.facts, failure, durationMs: Math.round(performance.now() - started), checks }, null, 2) + '\n'
await writeFile(output, result, { flag: 'wx' })
console.log(result)
