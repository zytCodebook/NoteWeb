# DevKnowledge — Local MySQL Setup

| Field | Value |
|---|---|
| Document | Local MySQL setup guide |
| Version | 1.6 (migration recovery guidance) |
| Date | 2026-11-28 |
| Status | Gate A approved on 2026-11-28 |

DevKnowledge connects to an external local MySQL instance. The
[owner decision](adr/0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28)
sets MySQL 8.4 LTS as the baseline for Gate B and initial v1.0.
Record the exact 8.4 release, compatible client, and image tag or digest when preparing
the engineering instance.

| Route | Host endpoint | Server port |
|---|---|---|
| New Gate B Docker instance (example) | `127.0.0.1:3308` | `3306` in the container |
| New Windows-native instance (when available) | `127.0.0.1:3306` | `3306` |

## 1. Docker installation

After approval, use a free loopback port and a new volume for a new server baseline.
Pin `NOTEWEB_MYSQL_IMAGE` to an exact MySQL 8.4 LTS release tag or digest. Supply a privileged operator's
private Docker secret file as `NOTEWEB_MYSQL_ROOT_PASSWORD_FILE`. Keep it outside the repository.
These commands are for a newly provisioned Gate B instance. Confirm the selected name, port,
and volume are available before running them.

**POSIX**

```sh
docker run -d --name devknowledge-mysql \
  --publish 127.0.0.1:3308:3306 \
  --volume devknowledge-mysql-data:/var/lib/mysql \
  --mount "type=bind,src=$NOTEWEB_MYSQL_ROOT_PASSWORD_FILE,dst=/run/secrets/mysql-root,readonly" \
  --env MYSQL_ROOT_PASSWORD_FILE=/run/secrets/mysql-root \
  --env MYSQL_ROOT_HOST=localhost \
  "$NOTEWEB_MYSQL_IMAGE" --character-set-server=utf8mb4 --collation-server=utf8mb4_0900_ai_ci
```

**Windows PowerShell**

```powershell
$dockerArgs = @(
  'run', '-d', '--name', 'devknowledge-mysql',
  '--publish', '127.0.0.1:3308:3306',
  '--volume', 'devknowledge-mysql-data:/var/lib/mysql',
  '--mount', "type=bind,src=$env:NOTEWEB_MYSQL_ROOT_PASSWORD_FILE,dst=/run/secrets/mysql-root,readonly",
  '--env', 'MYSQL_ROOT_PASSWORD_FILE=/run/secrets/mysql-root',
  '--env', 'MYSQL_ROOT_HOST=localhost',
  $env:NOTEWEB_MYSQL_IMAGE,
  '--character-set-server=utf8mb4', '--collation-server=utf8mb4_0900_ai_ci'
)
docker @dockerArgs
```

Check `docker port devknowledge-mysql 3306/tcp` for the loopback mapping. Verify server readiness
from the administrative socket before configuring the application account in §3. The named
volume holds persistent server data. The selected search implementation determines whether
the operator needs to configure an ngram token size.

### Local NoteWeb container

The verified preflight instance is `noteweb-mysql` at `127.0.0.1:3307`, with data in
`noteweb-mysql-data`. It runs MySQL 8.0.46 with `utf8mb4`. Windows MySQL80 uses port 3306.
The [Gate A database evidence](PLAN-PHASE0.md#111-gate-a-database-evidence) is scoped to this
instance. Provision MySQL 8.4 LTS with a separate volume and use a distinct loopback port
when running alongside the preflight instance.

Docker operators can open the preflight instance's administrative session through its
Unix-socket account.

```powershell
docker exec -it --user 0:0 noteweb-mysql mysql --protocol=socket --user=noteweb_admin
```

## 2. Windows native installation

1. Install MySQL Server 8.4 LTS from MySQL Community Downloads.
2. Configure a Windows service and a local-only TCP binding. Use `127.0.0.1:3306`
   when that port is available, or select another free loopback port. Choose
   `caching_sha2_password` and enter the administrator password directly in the installer.
3. Confirm the configured service name and state in Windows Services. Use the installed
   MySQL client's `bin` path or add it to the user's PATH.
4. If both routes are present, use distinct host ports.

## 3. Create database and user

After Gate A approval, open a privileged administrative session against the approved server.
For a new Docker server use `docker exec -it devknowledge-mysql mysql --protocol=socket -u root -p`.
For the native server use the configured administrator and a local TCP connection. Enter
passwords interactively.

```sql
CREATE DATABASE devknowledge
  CHARACTER SET utf8mb4
  COLLATE utf8mb4_0900_ai_ci;
```

The native TCP account normally uses host `127.0.0.1`. For Docker, the published Windows
loopback address is the client destination. The server may see a bridge peer. Before creating
the account, attempt a host-side TCP connection on the published port with a temporary probe username
and no password. Read the peer host from the server's access-denied response or approved
server-side connection diagnostics. Use the exact observed host. If the peer cannot be
established, inspect the published-port route before choosing the grant.

```powershell
mysql --protocol=TCP -h 127.0.0.1 -P 3308 --user=noteweb_host_probe --skip-password --connect-timeout=5 --execute="SELECT 1"
```

Replace the placeholders in the following SQL in a private administrative session.

```sql
CREATE USER 'devknowledge'@'<verified-client-host>' IDENTIFIED BY '<private-password>';
GRANT ALL PRIVILEGES ON devknowledge.* TO 'devknowledge'@'<verified-client-host>';
```

For a shared or long-lived installation, use separate runtime DML and migration DDL accounts.
For the single-user bootstrap, scope the account to `devknowledge.*`. Recheck the grant if the
Docker route changes.

## 4. Verify the listener

For Docker, verify the published binding with `docker port <container> 3306/tcp`. For Windows
native, verify the configured listener with `Get-NetTCPConnection -LocalPort $mysqlPort -State Listen`.
Set `$mysqlPort` to the selected port before verifying the application account from the
Windows host. The examples use `3308` for Docker and `3306` for the native route.

```powershell
Test-NetConnection -ComputerName 127.0.0.1 -Port $mysqlPort -InformationLevel Quiet
mysql --protocol=TCP -h 127.0.0.1 -P $mysqlPort -u devknowledge -p --database=devknowledge -e "SELECT USER(), CURRENT_USER(), VERSION(), @@character_set_database, @@collation_database;"
```

On POSIX use the same MySQL command with the selected host port. `USER()` shows the connection
identity. `CURRENT_USER()` must match the intended `devknowledge@<verified-client-host>` grant.
Confirm that the server reports the selected `8.4.x` release and the project database uses
`utf8mb4` with `utf8mb4_0900_ai_ci`. If the candidate search uses ngram, record
`SHOW VARIABLES LIKE 'ngram_token_size'` separately.

## 5. Configure the DSN

Set `DEVKNOWLEDGE_CONFIG` to the private startup TOML file path. Substitute the selected port and
application credential in that file. The local HTTP port defaults to 8080 and can be set with
`server.port`. Configuration and database errors omit DSNs and filesystem paths.

```toml
[mysql]
dsn = "devknowledge:<private-password>@tcp(127.0.0.1:<host-port>)/devknowledge?parseTime=true&charset=utf8mb4&loc=UTC"
```

Use `parseTime=true`, `charset=utf8mb4`, and `loc=UTC`. The pool defaults remain
`MaxOpenConns=10`, `MaxIdleConns=5`, and `ConnMaxLifetime=30m`.
`DEVKNOWLEDGE_MYSQL_DSN` overrides the file value for isolated local verification.
Keep actual credentials in owner-managed private configuration outside audit snapshots.

## 6. Connection, migration, and recovery

### 6.1 Gate B connection and migration verification

Use the Gate B binary for this sequence. The same steps prepare a database for Phase 1 when
run with the v1.0 binary.

| # | Step | Command | Pass condition |
|---|---|---|---|
| 1 | **Create database and user** | §3 SQL and §4 TCP client | `devknowledge` opens and `CURRENT_USER()` confirms the intended host grant. |
| 2 | **Verify listener and server** | §4 | TCP works on the chosen loopback port. `VERSION()` matches the recorded MySQL 8.4 release. The project database uses `utf8mb4` with `utf8mb4_0900_ai_ci`. |
| 3 | **Configure DSN** | §5, then `devknowledge migrate status` | The configured database is reachable and the CLI reports the migration state, including an unapplied schema on a fresh database. |
| 4 | **Apply explicit migrations to a clean unapplied or older schema** | `devknowledge migrate up`, followed by `devknowledge migrate status` | The applied version matches the version expected by the binary. |
| 5 | **Verify health** | Start `devknowledge serve`, then request `/healthz` | `status=ok`, `db=up`, `schema=current` |

Use `curl -s http://127.0.0.1:8080/healthz` in POSIX or
`Invoke-RestMethod http://127.0.0.1:8080/healthz` in PowerShell for the health check.
`devknowledge migrate status` before applying migrations identifies the starting state. Use
the recovery instructions in §8 if the schema is dirty or newer than supported. Startup
checks that state and leaves DDL to `devknowledge migrate up`.

### 6.2 Phase 1 full index recovery

After loss of the index or a move to another machine, run §6.1 with the v1.0 binary and the
Phase 1 migrations, then verify that the workspace registry and Markdown files are available.

| # | Step | Command | Pass condition |
|---|---|---|---|
| 1 | **Check v1.0 binary and schema** | `devknowledge version` | Reports the binary version and expected schema. |
| 2 | **Rebuild the index** | `devknowledge reindex` | Exits successfully and reports the rebuilt note count. |
| 3 | **Verify the index against workspace files** | §7 | File counts and index checks agree, with healthy schema and database status. |

`devknowledge version` and `devknowledge reindex` are available from Phase 1. The rebuild
requires the Phase 1 tables and runs after migrations.

**There is no `devknowledge migrate down`.** Recovery from a bad migration is a forward fix or a
drop-and-rebuild (`§9`), never an application-driven rollback (ADR-0008 Amendment 1).

## 7. Verify index integrity

Run these checks with the Phase 1 binary after rebuilding. Check the application state first.

```sh
devknowledge migrate status
devknowledge version
curl -s 127.0.0.1:8080/healthz
```

```powershell
.\devknowledge.exe migrate status
.\devknowledge.exe version
(Invoke-RestMethod 127.0.0.1:8080/healthz) | ConvertTo-Json -Depth 4
```

Expected health: `status=ok`, `db=up`, `schema=current`, and no `reasons` entries.

Then the database checks. Count the files independently, because a comparison against a number
the index produced proves nothing:

**POSIX**

```sh
find "$WORKSPACE" -name '*.md' -not -path '*/.git/*' | wc -l
```

**Windows PowerShell**

```powershell
(Get-ChildItem -Path $Workspace -Recurse -File -Filter *.md |
  Where-Object { $_.FullName -notmatch '\\\.git\\' }).Count
```

Compare with the index:

```sql
-- 1. Note count equals the file count from the step above.
SELECT COUNT(*) AS notes FROM notes WHERE workspace_id = ?;

-- 2. Identity is well formed: every key is 32 bytes.
SELECT COUNT(*) AS bad_keys FROM notes
 WHERE workspace_id = ? AND OCTET_LENGTH(path_key_hash) <> 32;

-- 3. No orphaned tag links or links (foreign keys should make this impossible).
SELECT COUNT(*) AS orphan_tags FROM note_tags nt
  LEFT JOIN notes n ON n.id = nt.note_pk WHERE n.id IS NULL;
SELECT COUNT(*) AS orphan_links FROM links l
  LEFT JOIN notes n ON n.id = l.source_note_pk WHERE n.id IS NULL;

-- 4. The identity profile recorded in the index matches the registry.
SELECT `key`, `value` FROM app_meta WHERE `key` LIKE 'path_key_profile:%';

-- 5. The generation exists, so clients can detect stale ids.
SELECT `key`, `value` FROM app_meta WHERE `key` LIKE 'index_generation:%';

-- 6. Run this query when the InnoDB FULLTEXT candidate is selected.
SELECT COUNT(*) FROM notes
 WHERE workspace_id = ?
   AND MATCH(title, body_text) AGAINST (? IN NATURAL LANGUAGE MODE);

-- 7. Informational: duplicate declared note ids are reported, never repaired.
SELECT frontmatter_note_id, COUNT(*) AS c FROM notes
 WHERE workspace_id = ? AND frontmatter_note_id IS NOT NULL
 GROUP BY frontmatter_note_id HAVING c > 1;
```

Pass conditions: checks 1–3 return the expected count and zero; 4–5 return exactly one row per
workspace and the profile matches the registry. For check 6, use a fixture with a known term
and verify the expected matching notes through the selected search implementation. The optional
SQL example checks the matching count for InnoDB `FULLTEXT`. Search-engine selection is tracked
in the [database design](DATABASE.md#8-search-design-n3). Check 7 records any duplicate declared IDs.

Check 1 is the only one that can be satisfied by a wrong index, so the file count must come from
the filesystem. If they disagree, run `devknowledge reindex` again — it is idempotent — and
compare once more before investigating.

## 8. Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| `connection refused` / error 2003 | server not running, or bound elsewhere | start the service/container; confirm the listener in §4 |
| `Access denied` / error 1045 | wrong user, password, or host grant | grant for `127.0.0.1`; check `SELECT user, host FROM mysql.user` |
| ping works, app fails | DSN syntax or missing `parseTime`/`charset` | compare with §5 character by character |
| Mojibake in search | connection charset not `utf8mb4` | add `charset=utf8mb4` to the DSN |
| Timestamps shifted | `loc` not UTC | add `loc=UTC`, restart the app |
| `schema=pending`, reason `schema_unapplied` or `schema_behind` | clean unapplied or older schema | Stop serving and run `devknowledge migrate up` explicitly. |
| `schema=pending`, reason `schema_dirty` | a migration failure remains recorded | Inspect the failure with `devknowledge migrate status` and the migration's documented recovery instructions. Stop serving before an operator-led forward fix or derived-index rebuild (§9). |
| `schema=pending`, reason `schema_ahead` | the schema is newer than this binary supports | Start a binary compatible with the applied schema version. |
| `schema=pending`, reason `path_key_profile_mismatch` | the index was built under another identity profile | `devknowledge reindex` |
| CJK search returns nothing with the InnoDB FULLTEXT candidate | ngram token size or charset | check `ngram_token_size`; confirm `utf8mb4` |
| Docker host port already in use | a native MySQL or another container is bound to that port | Publish the container on a free loopback host port and use that port in the DSN |

## 9. Recovery and reset

- **The index is disposable.** After confirming the target database is the derived index, the
  operator can drop it and run §6.1 to recreate and migrate it, followed by §6.2 to rebuild and
  verify the index.
- **Note content is never in the database.** Deleting it loses nothing that `reindex` cannot
  rebuild from the Markdown files.
- **Backups:** back up the workspace (files or Git), not the database. A database backup is
  optional and never the recovery strategy.
- **Trash and journal are on disk**, outside MySQL (`docs/ARCHITECTURE.md` §7). Dropping the
  database does not disturb pending operations or deleted-but-recoverable notes.
- **No `migrate down`.** If a migration must be undone, either apply a forward-fix migration or
  drop and rebuild. Record the action, because it discards the index.

## 10. Notes

- Use MySQL 8.4 LTS for Gate B. MySQL 5.7 and MariaDB are outside the
  current compatibility plan.
- On Windows, `localhost` and `127.0.0.1` are not interchangeable for grants; use the TCP
  address everywhere, including the DSN.
- If Docker Desktop is configured to use WSL 2, the container is reachable on `127.0.0.1` from
  both Windows and the WSL distribution only when the port is published as in §1.
