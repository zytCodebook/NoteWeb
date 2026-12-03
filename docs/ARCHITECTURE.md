# DevKnowledge — System Architecture

| Field | Value |
|---|---|
| Document | System Architecture |
| Version | 1.7 (v1.0 design baseline) |
| Date | 2026-11-28 |
| Status | Gate A approved on 2026-11-28 |
| Product requirements | [PRD](PRD.md#7-functional-requirements) |

## Decision status vocabulary

- **Confirmed** — approved, recorded in an accepted ADR.
- **Proposed** — recommendation awaiting approval (ADR `Proposed`).
- **Deferred** — direction accepted, not implemented in the current phase.

## 0. Phase and gate terminology

| Term | Meaning |
|---|---|
| Phase 0 | Documentation baseline (Gate A) plus engineering bootstrap (Gate B) |
| Phase 1 / Initial v1.0 | Local workbench: knowledge management, Markdown reading and editing, lightweight project center, and rule export |
| Phase 2 / Future hybrid | Cloud runtime, connector, devices, remote access, replicas, sync |

"Initial v1.0" and "Phase 1" are the same phase; "future hybrid" and "Phase 2" are the same
phase.

## 1. Context

The initial release serves one local user through a workbench for personal Markdown knowledge
and AI coding projects. The browser uses the embedded Vue UI and the loopback HTTP API in
the same Go binary. The local device owns the content. A future cloud deployment holds
derived replicas and coordination state.

```
Local user ──browser──> Local binary (127.0.0.1) ──> registered workspace (Markdown)
                              │                          │
                              ├──> local MySQL (index)   └──> Git (read-only history)
                              └── application data (journal, trash, config, drafts)

Future: cloud user ──HTTPS──> Cloud backend ──> cloud MySQL + cloud storage
                                   ▲
                                   │ outbound, device-scoped (deferred)
                              Local Connector
```

## 2. Trust domains

| Domain | Assets | Trust assumption |
|---|---|---|
| Local device | Canonical Markdown, local MySQL, Git repo, journal, trash | Trusted local OS user; the OS account is the security boundary |
| Cloud | User accounts, workspace↔device bindings, replicas, cloud MySQL | Untrusted network; every request authenticated and authorized |
| Connector | Device keypair, scoped tokens, local workspace access | Semi-trusted agent; operation-scoped actions only |

**Invariant:** no cloud user obtains arbitrary local file access merely by authenticating.
Remote access requires a registered device, per-workspace consent, and a live connector.
Cloud users may read replicas; writes reach canonical files only through an authorized
connector operation executed on the device.

## 3. Modes

`MODE=local|cloud` selects adapters at startup. Mismatched adapters fail closed.

| Concern | Local (Phase 0/1) | Cloud (Phase 2) |
|---|---|---|
| Listen address | `127.0.0.1` | TLS-terminated public endpoint |
| Authentication | Local session cookie + Host/Origin + CSRF | User auth + workspace RBAC + rate limits |
| Content access | `os.Root` over registered roots | Cloud storage adapter only |
| Database | Local MySQL | Separate cloud MySQL |
| Git | Local, read-only | Not applicable |
| Build that rejects the other mode | `cloud` unsupported in this build | `local` adapters absent |

Phase 0 ships the local mode only; `MODE=cloud` must fail with an explicit
"unsupported in this build" error.

## 4. Containers and components

### Local binary (single process)

| Component | Responsibility | Depends on |
|---|---|---|
| `httpapi` | Gin routes, middleware, health, static UI | `service` |
| `service` | Use cases: notes, workspaces, reindex, trash | `indexstore`, `journal`, `fsroot`, `gitx` |
| `indexstore` | GORM queries against derived tables | MySQL |
| `journal` | Durable append-only intent log, recovery, checkpoints | application data directory |
| `fsroot` | `os.Root` wrapper; the only package that opens workspace paths; owns the audited cross-root move | filesystem |
| `pathkey` | Canonical path identity: profile selection, `PATH_KEY_BYTES`, `path_key_hash` | — |
| `gitx` | Optional read-only `status` and `log` for a verified worktree root with in-root metadata and objects | Trusted local Git binary |
| `frontmatter` | Parse and serialize YAML front matter | — |
| `config` | Config loading, mode validation, app data paths | — |
| `web` (embedded) | Built Vue SPA served from `go:embed` | — |

`pathkey` is a pure function package: no I/O, no policy. It exists so that identity is computed
in exactly one place, by the same bytes, for indexing, rename, recovery and collision checks.

### v1.0 product responsibilities

The [PRD](PRD.md#7-functional-requirements) defines the confirmed product behavior. The
responsibilities below map it to the local binary and browser. The
[workbench design](DESIGN-WORKBENCH.md) defines the page flows, session model,
and local API baseline. Section 13 tracks the verification required for this baseline.

| Area | Browser responsibility | Backend responsibility | PRD |
|---|---|---|---|
| Workbench and knowledge navigation | Home, recent documents, resume position, active workspace, real directory tree, and tags | Register workspaces and provide directory and note access through the existing service, workspace authorization, and `fsroot` | FR-1–FR-5, FR-15–FR-20 |
| Markdown reader and editor | Shared rendering for reading and preview, heading outline, links, tabs, preview layout, theme, and shortcuts | Read and write Markdown through the authorized workspace service. Apply workspace write checks to image placement under the note directory | FR-19, FR-21–FR-25, FR-29–FR-30 |
| Save, drafts, and history | Display save and conflict states, offer draft recovery, and collect the user's conflict choice | Keep drafts in application data. Check the editing base before saving. Use the journal for canonical writes, the trash protocol for removal and restore, and `gitx` for read-only history | FR-7–FR-8, FR-11, FR-25–FR-27 |
| Search | Show the workspace selector, tag filters, and matches with context and relative paths | Serve search from the derived index, within readable workspace scope. Resolve project context from its workspace binding and document scope | FR-6, FR-15, FR-28, FR-32 |
| Project Center | List and edit project information, show document shortcuts, and reuse the Markdown reader and editor | Resolve a project against at most one registered workspace and a root or subdirectory within it. Apply the workspace's access rules to project documents | FR-31–FR-33 |
| Rule preview and export | Present global and project rules with their sources, allow document selection, and offer copy or download | Resolve permitted document references through the project scope. Supply device-local rule data for the preview. Existing workspace files are outside the export operation | FR-34–FR-36 |

A project can exist and export its rules before a workspace is bound. Once bound, its document
shortcuts and export references resolve within that project's document scope. Execution evidence
uses the existing Markdown editing flow.

### Static handler and reserved paths

The embedded SPA uses history fallback, but **reserved paths are resolved before fallback**:

- `/healthz` and `/api/*` are API routes; unknown methods or subpaths return JSON 404.
- Any path whose first segment starts with `.` (for example `/.git`, `/.env`) returns 404.
- Only `/assets/*` may serve build artifacts.
- Everything else may fall back to `index.html`.

This ordering is a security test, not a UI detail.

### Dependency rule

```
httpapi → service → {indexstore, journal, fsroot, gitx, frontmatter, pathkey}
```

`fsroot` is the only package allowed to construct workspace paths. `service` must not
import Gin. `config` must not import `httpapi`. No cycles; violations fail review.

## 5. Responsibilities and the future storage proposal

### v1.0 layering (Confirmed)

| Component | Owns | Must not |
|---|---|---|
| `service` | Business orchestration: validation, authorization, policy, use-case sequencing | Perform raw filesystem I/O |
| `journal` Manager | Operation lifecycle, durable states, recovery, checkpointing | Write index rows directly |
| `fsroot` | Safe local filesystem I/O through `os.Root`, path validation, the single cross-root move | Decide policy, write journal records, orchestrate |
| `indexstore` | MySQL index reads and writes, applied-operation idempotency | Touch the filesystem |
| `pathkey` | Canonical identity bytes and hashes | Decide policy or touch the filesystem |

The service drives each operation and coordinates the journal with `fsroot` and
`indexstore`. The journal records state transitions; it is not a storage adapter.

### Two containment domains (Confirmed, ADR-0005 Amendment 2 §3)

The process holds two `*os.Root` handles: one per registered workspace, and one for the
application data directory. A validated relative path from one domain is never passed to the
other. `Root.Rename` is intra-root, so the only cross-root move is the audited primitive in
ADR-0007 §3.2 — used for trash publication and restore, nowhere else. Continuity is never
decided by comparing path strings.

### WorkspaceStorage (Proposed, ADR-0014)

A future port for cross-mode adapters (`LocalFS`, `ConnectorProxy`, `CloudReplica`) remains
a **proposal**. It is **not implemented in v1.0 and is not an approved v1.0 abstraction**.
No interface, package, or adapter exists in Phase 0 or Phase 1 plans. It may be revisited
when a second adapter is actually built.

If it is ever adopted, every call takes a workspace ID and a workspace-relative path;
absolute paths never cross the port, and `Write` carries an expected hash.

## 6. Data ownership

| Fact | Authority | Rebuild source |
|---|---|---|
| Note body | Markdown file | The file |
| Title, tags, aliases | Front matter (optional) | Front matter when present |
| Note location identity | `(workspace_id, path_key_hash)` from the canonical path bytes | Filesystem scan |
| Internal row identity | `notes.id`, volatile across reindex | Never rebuilt; reassigned |
| Declared note ID | Optional front-matter `note_id`, non-unique | Front matter |
| Workspace registry | Application config file | Config file |
| Path identity profile | Registry, mirrored in `app_meta` | Registry |
| Links and backlinks | Derived | Re-scan |
| Search index | MySQL | Full reindex |
| Pending index work | Durable journal | Journal replay |
| Applied-operation markers | MySQL, derived | Rebuild (safe to clear) |
| Trash state | Trash manifest + journal | Manifest |
| Version history | Git | Repository |
| Images attached to a document | Files under `assets/` beside the Markdown file | Workspace files and their relative Markdown references |
| Unsaved document drafts | Application data directory | Local draft data, separate from the saved Markdown |
| Project metadata and global/project rules | Versioned private JSON catalog | Local source retained across MySQL rebuild |
| Recent documents, reading position, and editor session | Local UI state | Persistence and recovery details in §13 |
| Cloud replica | Cloud storage | Sync from local (future) |

Invariant: dropping MySQL and running `reindex` restores full function. A cloud replica is
derived and never becomes authoritative.

Two consequences that the rest of this document depends on:

- **No document identity is durable in MySQL.** A note is identified by its canonical path
  bytes; `notes.id` is a row handle that a reindex may change (ADR-0002 Amendment 2 §9).
- **No pending state is durable in MySQL.** Anything not yet indexed is derived from the
  journal, so losing the database never loses work.

## 7. Application data directory

Local state lives **outside every registered workspace**, under the platform application
data directory:

| OS | Root |
|---|---|
| Windows | `%LocalAppData%\DevKnowledge\` |
| macOS | `~/Library/Application Support/DevKnowledge/` |
| Linux | `$XDG_STATE_HOME/devknowledge/` (fallback `~/.local/state/devknowledge/`) |

P1-A uses the `local` instance by default. `DEVKNOWLEDGE_APP_DATA` can select a private
absolute instance directory. The local catalog supplies the registration and root identity for
the exact-name reader even during a MySQL outage. [Workspace access design](DESIGN-WORKSPACE-ACCESS.md#31-directory-tree-and-markdown-reads)

Step 3A routes canonical saves through the guarded NTFS writer, with private draft versions,
staged media and pre-publication spills. The background worker resumes eligible saved-file
index reconciliation on startup and after MySQL recovery. Path-key confirmation and current
migration state gate the derived MySQL transaction. [Save flow](DESIGN-WORKBENCH.md#3-save-draft-and-conflict-flow)

```
<appdata>/<instance>/
  catalog.json               versioned registry, projects, bindings and rules
  instance.json              instance ID and schema expectations
  journal/<workspace_id>.jsonl        durable intent log (ADR-0003)
  journal/<workspace_id>.checkpoint   replay position
  journal/spill/<operation_id>.after  recoverable after-content for an in-flight save
  journal/damaged/<ulid>.jsonl        quarantined structurally damaged journal
  quarantine/<workspace_id>/<operation_id>.json  preserved ambiguous-state evidence
  trash/<workspace_id>/<ulid>/        manifest.json + payload (ADR-0007)
  logs/                                structured application logs
```

Consequences:

- The workspace worktree is never polluted with application state; `.gitignore` and
  `.git/info/exclude` are never modified by the application.
- Journal, spill, quarantine and trash survive database loss and do not depend on the
  workspace being writable for metadata operations.
- The application data directory is user-private and excluded from uploads and reviews. It is
  opened as its own `os.Root`; it is never a prefix of, or inside, a registered workspace, and
  registration rejects a workspace that would contain it.

`<appdata>` is the platform root shown in the table. Startup configuration and the workspace
registry are separate concerns. The [local data design](DESIGN-LOCAL-DATA.md#1-application-data)
covers the catalog, drafts, permissions, format changes, backups, and publication safety.

## 8. Runtime states

Health is reported as `status: ok | degraded`, with `db: up | down` and
`schema: current | pending`, plus a `reasons[]` array for typed causes (FR-9 and FR-10).
The migration states and recovery guidance are confirmed in
[ADR-0008 Amendment 2](adr/0008-migrations-and-degraded-startup.md#amendment-2--migration-state-handling-2026-11-28).

```
STARTING → CONFIG → DB PROBE → SCHEMA CHECK → ok
                                       └──────→ degraded (db=down)
                                       └──────→ degraded (schema=pending | path_key_profile_mismatch)
                     └──────────────────────→ FATAL_CONFIG
```

| State | Behavior |
|---|---|
| `ok` | Full local functionality |
| `degraded`, `db=down` | Browse and read notes from files; search, tags, history hidden; writes rejected with a typed reason |
| `degraded`, `schema=pending`, reason `schema_unapplied` or `schema_behind` | Reachable database with a clean unapplied or older schema. Read-only. The banner instructs `devknowledge migrate up`. |
| `degraded`, `schema=pending`, reason `schema_dirty` | Read-only. Inspect the failed migration and choose an operator-led forward fix or derived-index rebuild as documented in DATABASE §9. |
| `degraded`, `schema=pending`, reason `schema_ahead` | Read-only. Use a binary that supports the applied version. |
| `degraded`, `path_key_profile_mismatch` | Browse and read verified files by their enumerated names. Stop using the affected index and pause dependent writes until identity is reconfirmed and the index is rebuilt. [Workspace access design](DESIGN-WORKSPACE-ACCESS.md#32-canonical-path-keys-and-degraded-operation) |
| `FATAL_CONFIG` | Exit non-zero with an actionable message |

Migrations are applied only by `devknowledge migrate up` (ADR-0008). Startup never
applies DDL and never blocks on an unavailable database.

In database-down and migration-degraded states, suspend workspace mutations, persistent product
state updates and mutating journal replay. Existing drafts and file reads remain available.
Preserve open edit buffers and explain that autosave and Save are unavailable during degradation.

The [writer-exclusion design](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes)
coordinates serving, rebuild and mutating maintenance on the same private state.

## 9. Key flows

Mutating requests in `serve` require a healthy runtime and current authorization. Explicit
maintenance uses its own preconditions and acquires the exclusive writer lock.

### 9.0 Authorization for filesystem mutations (M4)

1. **Capability check at operation time.** The service re-reads the workspace record and checks
   the requested capability (`create`, `edit`, `rename`, `delete`, `restore`) against the
   workspace's **current** `access_mode` and capability set. A cached value from startup is not
   sufficient, because a workspace can be made read-only while the process runs.
2. **Read-only workspaces reject mutations** with `E_WORKSPACE_READ_ONLY` (403) *before* any
   filesystem call and before any journal record is written.
3. **The operating system is the second authority.** If the OS denies the operation, the
   failure is reported as `E_OS_ACCESS_DENIED` (403) and is **not** retried, not retried with
   different flags, and not worked around. The OS check is never replaced by the capability
   check.
4. **Reads never require write authorization.** Register, list, index, search and read work on
   a read-only workspace, and indexing a read-only workspace never opens a file for writing.
5. **Index mutations are not workspace mutations.** Writing the MySQL index and the journal is
   allowed for a read-only workspace; only user-file mutations are gated.
6. **Recovery respects revocation.** If a workspace became read-only while journal operations
   were pending, recovery advances every step that does not mutate the workspace (index replay,
   state bookkeeping) and stops before any step that would. It reports the pause as
   `E_WORKSPACE_READ_ONLY` with the pending operation ids. It never completes a queued delete or
   save "just to finish", and never resets the capability to make progress.

### Save a note

The filesystem publication steps depend on the platform guarantees described in the
[local data design](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes).
Validate external replacement and metadata preservation before enabling canonical writes.

1. `service` validates the workspace, the capability (§9.0) and the relative path through
   `pathkey` and `fsroot`; it computes `before_hash` and `after_hash`.
2. `journal` appends `INTENT` with both hashes, the `path_key` and the spill name; `fsync`.
3. The after-content is written to `journal/spill/<operation_id>.after` and flushed. This is
   the recoverable copy and it exists **before** the file is touched.
4. The file is written atomically inside the workspace `os.Root` (temp file in the same
   directory, flush, `Root.Rename`).
5. `journal` records `FS_APPLIED`; `fsync`.
6. The index change **and** the `applied_operations` marker commit in one MySQL transaction.
7. `journal` records `INDEX_APPLIED`, then `COMPLETED`; the spill file is deleted.
8. If the index update fails, the journal keeps the record at `FS_APPLIED`. The note is
   **derived** as `pending_reindex` from the journal — no database column exists.

### Rename a note

1. Journal `INTENT` with `from_rel_path`, `to_rel_path`, both path keys and the source hash.
2. `fsroot` renames within the workspace root; `Root.Rename` is used, so a cross-volume move is
   impossible by construction and is not attempted.
3. Journal `FS_APPLIED` after verifying the destination hash equals the source hash.
4. Index row updated (`rel_path` and `path_key_hash`); `INDEX_APPLIED`, then `COMPLETED`.
5. Recovery checks both sides (ADR-0003 Amendment 3 §2):
   - source present, target absent → re-apply;
   - source absent, target present with the expected hash → complete;
   - case-only rename on a case-insensitive profile → same `path_key`, treated as applied;
   - both present, or target with an unexpected hash → ambiguous; **quarantine, delete
     neither, never overwrite**.

### Delete a note

The mandatory invariant, from ADR-0007 Amendment 3:

> **The source file must never be deleted before the recoverable trash object and its manifest
> have been durably published according to the supported platform guarantees.**

1. Journal `INTENT` with the source hash and the trash entry id; `fsync`.
2. Publish the entry outside the workspace:
   - **Same volume:** create the entry directory, publish and flush `manifest.json`, then move
     the source to `payload` with the audited cross-root primitive. The move *is* the source
     deletion, so the manifest is durable before it happens.
   - **Cross volume:** stream-copy to `payload.part`, flush it, verify its hash, publish it,
     publish and flush the manifest, then re-verify the source. Source removal depends
     on the [confirmed final-boundary rule](adr/0007-trash-and-restore.md#amendment-4--final-destructive-boundary).
3. Folder and file flushes follow the platform rules in ADR-0007 §4. Windows has no directory
   flush, so the design never depends on a surviving directory entry — it depends on being able
   to classify the outcome and on never destroying the last copy.
4. Journal `FS_APPLIED`; index deletion plus marker in one transaction; `INDEX_APPLIED`;
   `COMPLETED`.
5. Recovery reconciles the source with the entry (ADR-0003 Amendment 3 §2):
   - source present, entry absent → not published: **do not delete**; republish or abandon;
   - source present, entry valid (both hash to the recorded value) → published but unlink
     pending: complete the unlink only after the same final-boundary check. Otherwise
     retain both objects and keep the operation pending for review;
   - source absent, entry valid → complete the deletion;
   - source changed since the intent → abandon; the newer file wins;
   - entry invalid or contradictory → quarantine; **never delete the source**.
6. Restore verifies the content hash, requires current write authorization (§9.0), and refuses
   to overwrite an existing path.

Trash is outside the worktree, so Git never sees it and no ignore file is touched.

### Crash recovery (Save, Rename, Delete)

States: `INTENT → FS_APPLIED → INDEX_APPLIED → COMPLETED`, plus the terminal bookkeeping states
`SUPERSEDED`, `ABANDONED`, `QUARANTINED`.

**Disk state is authoritative.** Recovery hashes the file and compares it with the record; a
record that claims more progress than the disk supports is regressed and re-processed, never
trusted.

| Operation | Decision inputs | Outcomes |
|---|---|---|
| Save | file hash vs `before_hash` / `after_hash`; spill presence and hash | applied → index; not applied → re-apply from spill; otherwise quarantine |
| Rename | source and target presence; expected hash; path-key equality | applied → index; not applied → re-apply; otherwise quarantine, deleting neither |
| Delete | source presence and hash; manifest validity; payload hash | see the five rows above; never delete on ambiguity |

**Ordering:** filesystem recovery runs first; index replay is a separate phase. If MySQL is
down, recovery stops after filesystem state and leaves records at `FS_APPLIED`; replay resumes
when the database returns. Index replay is idempotent per `operation_id` through the
single-transaction applied-operation marker. Nothing is overwritten during recovery, and
historical records never override newer file state.

### Reindex

`devknowledge reindex` rebuilds the derived index from canonical Markdown.

- Pending intents are settled first: filesystem recovery runs for every non-`COMPLETED` record so
  the rebuild sees a decided filesystem. Records that stay `QUARANTINED` are excluded and keep
  their evidence.
- Derived rows are removed with a **transactional `DELETE` in foreign-key dependency order**
  (`note_tags → links → tags → notes → applied_operations`), never `TRUNCATE`, because `notes`
  and `tags` are foreign-key parents.
- Every registered root is walked through `os.Root`, skipping `.git/`, ignored patterns and
  reparse points.
- Path identity is recomputed per file by `pathkey` under the workspace's recorded profile;
  front matter is parsed read-only; rows are inserted and verified inside the transaction.
- **All internal IDs may be reassigned.** Publish replacement rows, the path profile, and
  that workspace's `app_meta.index_generation` in one transaction. API clients use canonical
  document references. Internal consumers read rows and generation from the same snapshot.
- A file renamed **outside** the app loses its row and gains a new one. Derived tags and links
  may be carried forward when exactly one vanished row and one new row share a content hash, or
  when a declared `frontmatter_note_id` matches exactly one vanished row; ambiguity means a new
  row with no association (`DATABASE.md` §3.7). Association never merges two files and never
  rewrites content.
- A failure rolls the transaction back, leaving the previous index intact. Rerunning is safe.
- A missing or corrupt checkpoint replays from the journal; a structurally damaged journal or a
  missing journal with a populated index requires this full rebuild.

Outside a rebuild, the [index freshness design](DESIGN-LOCAL-DATA.md#3-index-freshness)
reconciles external edits and exposes pending freshness when the index falls behind.

### Degraded read

With MySQL down, the API serves note content from files, reports `status=degraded`,
`db=down`, and rejects writes with a typed reason. Search, tags, and history are hidden
rather than returning stale or empty results.

### Remote live edit (future, ADR-0012/0013)

A connector receives an operation scoped to `(workspaceID, relative path, verb,
expected_hash)`, revalidates it locally with `os.Root`, applies it to the canonical file,
journals it, and returns the new hash. This is a **canonical write**, performed on the
device, and it passes the same capability and OS-permission gates as a local write.

### Offline replica read and edit (future, ADR-0012)

Replicas are readable while the device is offline. An edit made against a replica is stored
as a **pending change** against a base revision — never promoted to canonical content. On
reconnect, pending changes are reconciled by version and content hash; divergence produces
preserved conflict copies and requires explicit resolution. No silent overwrite.

## 10. Failure modes

| Failure | Detection | Response |
|---|---|---|
| MySQL down at startup | DB probe timeout | `degraded`, `db=down`; reads from files; writes rejected |
| MySQL down mid-save | Index write error | File safe; journal at `FS_APPLIED`; derived `pending_reindex`; replay later |
| Crash between file write and index | Journal replay | Idempotent replay re-indexes |
| Crash during delete | Journal + manifest + payload hash | ADR-0007 Amendment 3 §5 recovery table |
| Crash during rename | Journal + source/destination check | Complete, re-apply, or quarantine; never delete both |
| Ambiguous file state | Hash matches neither side | Quarantine with evidence; file untouched; manual resolution |
| Schema clean and unapplied or older | Version check | `degraded`, `schema=pending`. Explicit migration. |
| Dirty migration state | Migration metadata check | `degraded`, `schema=pending`, `schema_dirty`. Diagnose before operator-led recovery. |
| Schema newer than supported | Version check | `degraded`, `schema=pending`, `schema_ahead`. Use a compatible binary. |
| Identity profile or folding version drift | Active fold implementation, registry and `app_meta` | `degraded`, `path_key_profile_mismatch`. Revalidate references and rebuild. |
| Path-key collision | Compare canonical bytes under the projection lock and verify file identity across different spellings for the NTFS system table | `E_PATH_KEY_COLLISION`; row rejected; nothing merged |
| Workspace missing/moved | Stat through `os.Root` | Workspace unavailable; index rows retained until confirmed |
| Path escape attempt | `os.Root` error / file-ID check | Typed rejection, no side effects, audit log entry |
| Workspace became read-only with pending journal work | Capability check at recovery | Non-mutating steps advance; mutating steps pause with `E_WORKSPACE_READ_ONLY` |
| OS denies a mutation | OS error | `E_OS_ACCESS_DENIED`; no retry, no workaround |
| Trash content flush fails | `File.Sync` error | Delete fails closed (`E_DURABILITY_UNVERIFIED`); source retained |
| Corrupt journal tail | CRC/JSON/seq validation | Truncate to last valid record; verification sweep; structural damage → set aside + reindex |
| Corrupt checkpoint | Checkpoint CRC/consistency | Replay from the first record; no reindex on that account alone |

### Ambiguous-state resolution procedure

A quarantined record is never auto-resolved. The operator:

1. reads `quarantine/<workspace_id>/<operation_id>.json`, which contains the journal record,
   both recorded hashes, the observed file hash, and the trash manifest if one exists;
2. inspects the file and the trash entry directly;
3. decides which side is authoritative and records the decision in the operation log;
4. clears the quarantine record and triggers a reindex of the affected workspace.

No command makes that decision, and no automated retry loop re-enters a quarantined record.

## 11. Deployment topologies

**Local (Phase 0/1, confirmed):** one Go binary with an embedded SPA, a separate local
MySQL 8.4 LTS instance, and a listener on `127.0.0.1`. See the
[database version decision](adr/0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28).

**Cloud (Phase 2, confirmed as target only):** Go backend on a cloud host, Docker Compose as
the *recommended initial mechanism* (not an immutable decision), HTTPS mandatory, cloud
MySQL and cloud storage separate from local infrastructure. Provider, identity provider,
tenancy model, and database vendor remain **unresolved**.

**Connector (deferred):** outbound-only agent on the local device; no inbound listening
port; device identity and revocation per ADR-0013.

## 12. Explicitly deferred

Connector implementation, cloud deployment, cloud schema, device registration, sync,
conflict resolution, remote Git transport. See ADR-0012/0013/0014 (`Proposed`) and the PRD
phases.

Also deferred within the local product: aggressive journal compaction (F-2026-11-25-09), per-directory
case sensitivity (ADR-0005 Amendment 2 §6), and a hardware-level flush guarantee on macOS
(ADR-0007 §4).

## 13. Detailed design verification

| Area | Evidence required | PRD |
|---|---|---|
| UI and document session | Verify the [workbench design](DESIGN-WORKBENCH.md#1-page-structure-and-entry-points), layout widths, contrast, focus and draft/session restoration. | FR-16–FR-19, FR-21–FR-22, FR-26, FR-30 |
| File changes and attachments | Verify watcher convergence, final write boundaries, draft preservation, and attachment limits and publication ordering. | FR-23, FR-25–FR-27 |
| Projects and rules | Verify the local JSON catalog, revision checks, binding changes and exported reference paths. | FR-31–FR-36 |
| Search | Verify matching, scope, snippets, freshness and latency before freezing the release engine. | FR-6, FR-28 |

The [database design](DATABASE.md#8-search-design-n3) specifies the first search implementation
and the evidence required to select the release engine.
The [Phase 1 plan](PLAN-PHASE1.md) maps the PRD acceptance scenarios to tests and risk
validation. The Phase 0 verification matrix covers the engineering bootstrap.
