# DevKnowledge — Local Data and Filesystem Design

| Field | Value |
|---|---|
| Status | Confirmed v1.0 design baseline. Platform mechanisms require Phase 1 evidence. |
| Date | 2026-11-28 |
| Scope | v1.0 local persistence, writer exclusion, filesystem safety, and index freshness |

The [architecture](ARCHITECTURE.md#6-data-ownership) and [database design](DATABASE.md#1-cardinal-invariant)
define data ownership. The [Phase 1 plan](PLAN-PHASE1.md#3-risk-validation) specifies the required
runtime evidence for storage, locking, filesystem behavior, and freshness.

## 1. Application data

Use one private `<appdata>/<instance>/` outside registered workspaces. Keep startup settings
and database connection configuration separate from user state. Store the workspace registry,
project metadata and bindings, and both levels of rules in an application-owned versioned
catalog. Use a single JSON catalog with `formatVersion` for the first release so a
binding change and its affected shortcuts can be published together. Give each draft a
versioned record keyed by the canonical document identity and expected base revision. Its
record includes the workspace ID, original relative path, opaque draft version, base revision,
source, and references to staged images under application data. Use a separate replaceable record
for recent positions and theme preferences. The committed Markdown and its attached images remain
in the workspace.

The reader persists workspace records in `catalog.json` format 1. P1-D adds optional
`projects` and `globalRules` fields to that format. Files with only workspace records
load with no projects and an empty global rule source. A project stores its binding,
native directory identity, shortcut paths and validity, and local project rules. A project
record and each rule source have separate monotonic revisions. Writes through one catalog
publication preserve the workspace registry and reject stale revisions before replacing
the active file or backup. The default instance
directory is `local` under the platform app-data root. An absolute `DEVKNOWLEDGE_APP_DATA` value
selects a private directory for an isolated instance. The embedded server and `migrate up` hold
the OS writer lock for that directory. `migrate status` keeps its read-only behavior.

`reading.json` holds up to 30 recent workspace notes with their enumerated relative paths,
filesystem identities and reading positions. Its format 1 records contain no canonical keys.
An optional project ID records the last reading context. If the current binding no longer
covers the document, resume uses Personal Knowledge. Resume verifies the file identity
before using the saved position. A degraded runtime reads this
state and refuses changes.

For a private metadata update, validate the next state, write a temporary sibling inside the
application root, flush it, publish by replacement, and apply the supported parent-directory
durability mechanism. Verify Windows and POSIX behavior independently. A failed update keeps
the last valid copy. For format changes, preserve the previous readable version until the
new version is validated and published. Reject an unrecognized newer format with a typed
error and keep the source available to the operator.

P1-A publishes the previous `catalog.json` or `reading.json` bytes to a private `.bak`
sibling before replacing the active record. A backup publication failure blocks the update.
An interrupted `.tmp` sibling is ignored. An invalid or unsupported active record returns
its typed error and requires explicit recovery. To restore one record, stop `serve` and
mutating maintenance commands, snapshot the private directory, verify the matching `.bak`
contains the intended version, and replace the active file with a copy of that backup inside
the private directory. Keep the original bytes in the snapshot and preserve private permissions.
Restart and check the registered workspaces and recent positions. A `.bak` covers one record
and one previous publication. Use a quiesced directory snapshot for a consistent backup of
all local state.

Use current-user-only access for private state. On POSIX the intended permissions are `0700`
for private directories and `0600` for private files. On Windows set and verify a DACL that
restricts the state to the current account and required OS principals. Verify the effective
permissions, including files created by replacement. Drafts, staged images, journal spill,
and trash can contain note content and follow that boundary.

Step 6A stores each trash entry under `trash/<workspace_id>/<entry_id>/`, with
an immutable manifest and a verified payload. A Windows move preserves the
source file's ACL, so the same-volume move requires a compatible private ACL.
Other ACLs and cross-volume moves use a private copy. The guarded move routes known
different handle volume IDs directly into the copy order and also handles the
kernel's cross-device error. A restore keeps the trash
entry through projection commit and verifies and guards the restored identity
before retiring the entry.

A backup of the workspace and a backup of the quiesced application data cover different
data. Document how to back up and restore the catalog, drafts with their staged data, and
recoverable trash and journal state as a consistent local snapshot. Keep connection secrets
out of review exports. Preserve drafts and their staged images through failed writes and
restarts. Active drafts have no automatic expiry. Remove a draft only on an acknowledged save
of that version or explicit discard. Persist its advanced version after removal to reject a late
autosave. Reclaim abandoned staging data only when ownership and lack of references from
drafts or active operations are verified. Leave published workspace assets to the user. Keep the
existing trash rules in ADR-0007. MySQL rebuild covers derived index rows only.

When startup is degraded because of MySQL or migration state, serve existing readable notes and
private state but suspend mutations to workspace and persistent product state, including
mutating journal replay. Preserve unsaved editor content in
the active browser and already persisted drafts on disk. Explain when edits cannot be persisted.
Workspace read-only mode still permits unrelated app preferences and reading positions when the
application is healthy. Draft and staging mutations require both healthy runtime and current
authorization for the target document.

## 2. Writer exclusion and filesystem changes

Use one supported local serving instance per OS user. `serve`, `reindex`, and `migrate up`
must share exclusive ownership of the canonical app-data root across processes, including
different ports or config files naming the same instance. Acquire before touching mutable
state, retain the OS-backed lock for the process lifetime, and report contention with a typed
error `E_WRITER_BUSY`. The lock pathname can survive a crash. The OS handle controls ownership.
Prototype `LockFileEx` on Windows and an advisory file lock on POSIX. Distinct instances
must have disjoint mutable data roots, workspace write ownership, and database instances or
schemas. Stop `serve` for mutating maintenance commands. `migrate status` is read-only.

Inside `serve`, serialize canonical workspace mutations, recovery, and indexing publication
for a given affected identity. Revalidate current capabilities and filesystem identity before
operating. App locks coordinate app writers. External editors and filesystem tools require a
separate platform guarantee at the final write boundary. Validate a platform mechanism that
either excludes a conflicting replacement or preserves the displaced bytes through the
operation. When an operation cannot safely preserve such bytes on a supported volume, stop
before a destructive step and retain the draft or recovery evidence. Apply this boundary to
save, rename, and trash source removal. The selected primitive requires platform fault and
concurrency evidence before claiming the invariant.

Use real-volume fixtures to check case-only rename, BOM/CRLF, file mode and ACL preservation,
and behavior for hard links and alternate streams. Unsupported metadata or links require
documented rejection or an owner-reviewed behavior. Preserve the input file on unknown
metadata behavior. Windows reparse detection needs native attributes/tag classification.
For v1.0 skip or deny entries reported as reparse points, including tagged cloud placeholders.
Also skip or deny entries with offline or recall attributes before any content open or directory
descent. An offline Cloud Files placeholder can report a recall attribute with a zero reparse tag.
Inspect the attributes supplied by directory enumeration and rooted metadata checks. Expanded
support requires a separate evidence-backed decision. On Linux check mount boundaries, including bind mounts,
with a verified mount-aware mechanism. `Lstat` by itself supplies neither guarantee. Keep
`os.Root` as the containment boundary for actual access. [Prototype evidence](../review-evidence/2026-11-30-p1a-probes/REPORT.md)

Step 3A supports local NTFS publication through guarded native handles. Creation publishes
to an unused name. Replacement holds the original without write or delete sharing, moves it
by handle to an operation recovery name, then installs the flushed replacement with a second
no-replace rename. Ordinary readers may observe the name briefly absent. If a competing name
prevents installation, the old handle is restored only into an unused name. Otherwise the
displaced file remains as recovery evidence. Standard inherited security and a single data
stream are required for replacement. Unsupported filesystem or sharing conditions return
`E_DURABILITY_UNVERIFIED`. Linux supports local draft and stage records and declines canonical
writes. Network registrations with verifiable containment remain read-only.

## 3. Index freshness

Step 4A uses Windows directory change notifications and Linux inotify as scan hints. It
coalesces bursts per workspace and schedules a verified scan on overflow. Startup and
periodic scans also cover missed notifications, unsupported watcher roots and database
recovery. Only the derived database is updated. Each scan hashes all readable Markdown
files and uses mtime and size to help identify rows that need updates. The 10,000-note
budget and tuning remain Step 4B work. An unavailable workspace retains its last rows
and is excluded from search while marked `pending`.


After resolving pending journal work and confirming an available registered root, reconcile
indexed paths against a read-only startup scan. Watcher notifications enqueue affected paths
or directories as hints. Coalesce bursts, then enumerate actual state and revalidate before
publishing index rows. Use mtime and size as scheduling hints and hash exact file bytes when
validating a change. An overflow or unknown rename schedules a bounded rescan. Periodic
reconciliation is the recovery path for missed notifications. Choose the cadence from the
benchmark and observed resource use.

For creates or edits, parse the observed file and transactionally upsert the note, tags, and
links. For deletes, remove derived rows only after confirming the path is absent in an
available workspace. If a root goes offline or a scan is incomplete, retain its last index
rows and mark its freshness as pending. Exclude unavailable roots from returned note hits while
showing their freshness separately. Handle external rename as old path removal plus new
path indexing. Match advisory identities only where the existing unique-association rules
allow it. Reconciliation never writes Markdown or fabricates a filesystem mutation journal
record for an external edit. App-originated writes keep their journal-first indexing flow.

Expose a workspace freshness state with search results. Pending work, failed retry, and root
unavailability must be visible to the user. Resume queue or scan work after MySQL recovers.
Proceed to a full rebuild when the metadata cannot establish a safe incremental baseline.
The test plan measures changes made before startup, bursts while serving, watcher overflow,
unavailable roots, and recovery after database outages.
