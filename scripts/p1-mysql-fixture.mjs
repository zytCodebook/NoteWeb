import { spawn, spawnSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { once } from 'node:events'
import { mkdir } from 'node:fs/promises'
import { createServer } from 'node:net'
import { join } from 'node:path'
import { setTimeout as pause } from 'node:timers/promises'

const serverOptions = ['--character-set-server=utf8mb4', '--collation-server=utf8mb4_0900_ai_ci', '--ngram-token-size=2']
const inspectSQL = 'SELECT VERSION(), @@ngram_token_size, @@character_set_server, @@collation_server'
const image = 'mysql:8.4'
const cmdOptions = { windowsHide: true, encoding: 'utf8', timeout: 15000 }

function checked(result, label) {
  if (result.status !== 0) {
    const denied = /permission denied|access is denied/i.test(result.stderr ?? '')
    throw new Error(label + (denied ? ': access denied' : ' failed (' + (result.error?.code ?? result.status ?? 'signal') + ')'))
  }
  return result.stdout.trim()
}

async function waitReady(check, child) {
  for (let attempt = 0; attempt < 90; attempt++) {
    if (child.exitCode !== null || child.signalCode) throw new Error('Isolated MySQL exited before readiness')
    const answer = check()
    if (answer) return answer
    await pause(500)
  }
  throw new Error('Isolated MySQL readiness timed out')
}

async function stopProcess(child) {
  if (!child || child.exitCode !== null || child.signalCode) return
  const closed = once(child, 'close')
  if (child.kill()) await closed
}

async function localPort() {
  const server = createServer().listen(0, '127.0.0.1')
  await once(server, 'listening')
  const port = server.address().port
  await new Promise(resolve => server.close(resolve))
  return port
}

export async function openMySQLFixture({ directory, emptySchema = false } = {}) {
  const mode = process.env.P1_MYSQL_MODE ?? 'local'
  if (!['local', 'docker'].includes(mode)) throw new Error('P1_MYSQL_MODE must be local or docker')
  const secret = () => randomBytes(24).toString('hex')
  const rootPassword = secret()
  const password = secret()
  const account = 'dk_verify_user'
  let port, child, owned = false, imageId
  let stopping
  const name = 'noteweb-p1-verify-' + randomBytes(10).toString('hex')
  const docker = (args, input, timeout = cmdOptions.timeout) => spawnSync('docker', args, { ...cmdOptions, input, timeout })
  const spawnServer = (file, args, input) => {
    const running = spawn(file, args, { windowsHide: true, stdio: [input ? 'pipe' : 'ignore', 'ignore', 'ignore'] })
    running.on('error', () => {})
    if (input) {
      running.stdin.on('error', () => {})
      running.stdin.end(input)
    }
    return running
  }
  const stop = () => stopping ??= (async () => {
    try {
      if (owned) {
        const removal = docker(['rm', '--force', '--volumes', name], undefined, 30000)
        if (removal.status !== 0 && !/No such container/i.test(removal.stderr ?? '')) checked(removal, 'Remove isolated Docker MySQL')
      }
    } finally { await stopProcess(child) }
  })()
  let adminSQL, workerSQL
  try {
    if (mode === 'docker') {
      checked(docker(['info', '--format', '{{.OSType}}']), 'Docker engine preflight')
      imageId = checked(docker(['image', 'inspect', '--format', '{{.Id}}', image]), 'Local MySQL image inspection')
      if (!/^sha256:[a-f0-9]{64}$/.test(imageId)) throw new Error('Invalid local Docker image identifier')
      const rootSetup = 'IFS= read -r MYSQL_ROOT_PASSWORD && export MYSQL_ROOT_PASSWORD && exec docker-entrypoint.sh "$@"'
      const id = checked(docker(['create', '--pull=never', '-i', '--name', name,
        '--publish', '127.0.0.1::3306', '--env', 'MYSQL_ROOT_HOST=127.0.0.1', '--entrypoint', 'sh',
        imageId, '-c', rootSetup, 'mysql-fixture', 'mysqld', ...serverOptions]), 'Create isolated Docker MySQL')
      owned = true
      if (!/^[a-f0-9]{64}$/.test(id)) throw new Error('Invalid Docker container identifier')
      // Keep stdin attached through startup. The credential is never passed
      // as an argument, container configuration value or host file.
      child = spawnServer('docker', ['start', '--attach', '--interactive', name], rootPassword + '\n')
      const execute = (user, credential, sql, db) => {
        const readPassword = 'IFS= read -r MYSQL_PWD && export MYSQL_PWD && exec mysql "$@"'
        return docker(['exec', '-i', name, 'sh', '-c', readPassword, 'mysql-client',
          '--no-defaults', '--protocol=TCP', '-h', '127.0.0.1', '-u', user, '--batch', '--skip-column-names',
          ...(db ? [db] : [])], credential + '\n' + sql + '\n', 4000)
      }
      adminSQL = sql => execute('root', rootPassword, sql)
      workerSQL = sql => execute(account, password, sql, 'dk_verify')
    } else {
      if (!directory) throw new Error('Local MySQL requires a disposable data directory')
      await mkdir(directory)
      const bin = process.env.P1B_MYSQL_BIN ?? 'C:/Program Files/MySQL/MySQL Server 8.0/bin'
      const server = join(bin, 'mysqld.exe')
      const client = join(bin, 'mysql.exe')
      checked(spawnSync(server, ['--no-defaults', '--initialize-insecure', '--datadir=' + directory], { ...cmdOptions, timeout: 60000 }), 'Initialize local MySQL')
      port = await localPort()
      child = spawnServer(server, ['--no-defaults', '--no-monitor', '--datadir=' + directory, '--port=' + port,
        '--bind-address=127.0.0.1', '--mysqlx=OFF', '--console', ...serverOptions])
      const execute = (user, credential, sql, db) => spawnSync(client,
        ['--no-defaults', '--protocol=TCP', '-h', '127.0.0.1', '-P', String(port), '-u', user,
          '--batch', '--skip-column-names', '--connect-timeout=1', ...(db ? [db] : [])],
        { ...cmdOptions, timeout: 4000, input: sql + '\n', env: { ...process.env, MYSQL_PWD: credential } })
      adminSQL = sql => execute('root', '', sql)
      workerSQL = sql => execute(account, password, sql, 'dk_verify')
    }

    const details = await waitReady(() => {
      const result = adminSQL(inspectSQL + ';')
      return result.status === 0 && result.stdout.trim()
    }, child)
    const [version, ngram, charset, collation] = details.split('\t')
    if (!/^\d+\.\d+\.\d+([-.a-zA-Z0-9]*)$/.test(version) || ngram !== '2' || charset !== 'utf8mb4' || collation !== 'utf8mb4_0900_ai_ci' ||
      (mode === 'docker' && version !== '8.4.13')) throw new Error('Isolated MySQL version or server settings did not match the fixture')
    if (mode === 'docker') {
      const address = checked(docker(['port', name, '3306/tcp']), 'Docker MySQL loopback mapping')
      const match = /^127\.0\.0\.1:(\d+)$/.exec(address)
      port = Number(match?.[1])
      if (!port || port > 65535) throw new Error('Expected a single MySQL loopback-only port')
    }
    const host = mode === 'docker' ? '%' : 'localhost'
    const identity = "'" + account + "'@'" + host + "'"
    checked(adminSQL([
      emptySchema ? '' : 'CREATE DATABASE dk_verify CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;',
      'CREATE USER ' + identity + " IDENTIFIED BY '" + password + "';",
      'GRANT ALL PRIVILEGES ON dk_verify.* TO ' + identity + ';',
      mode === 'local' ? "ALTER USER 'root'@'localhost' IDENTIFIED BY '" + rootPassword + "';" : '',
    ].join('\n')), 'Provision isolated MySQL account')
    return {
      dsn: account + ':' + password + '@tcp(127.0.0.1:' + port + ')/' + (emptySchema ? '' : 'dk_verify'),
      facts: { mode, version, ngramTokenSize: Number(ngram), charset, collation, imageId },
      stop,
      execute: sql => checked(workerSQL(sql), 'Isolated MySQL verification statement'),
    }
  } catch (error) {
    await stop()
    throw error
  }
}
