# ADR-0007: Filesystem-Backed Trash and Restore

- Status: Accepted (amendments 1–4, 2026-11-28)
- Date: 2026-11-24
- Decisions: D8; refinements R5, R9; scope decisions S15, S16

## Context

Deletion is the most dangerous operation in a note tool. A database soft-delete row is not
a recovery mechanism: if MySQL is lost, the file has no record; if the file is moved, the
row lies. Trash state must survive database loss and remain outside normal content.

## Decision

> **Amended 2026-11-25 — see Amendment 1 below.** The in-workspace trash location and the
> `.gitignore` exclusion in this section are superseded. The manifest-first, restore-by-hash,
> no-hard-delete principles remain.

- Deleting a note moves the file into `.devknowledge/trash/<ulid>/` inside the workspace
  and writes a `manifest.json` there (original relative path, content hash, deleted-at,
  restore token).
- The manifest is filesystem-backed; no MySQL row is required to restore.
- Restore reverses the move and verifies the content hash.
- `.devknowledge/` is excluded from indexing and from Git (`.gitignore`).
- The normal delete path moves content to recoverable trash. Purge is a future explicit action.
- If the move fails, the journal records the failure and the note remains in place.

## Consequences

- Recovery works with the database offline.
- Recoverable trash occupies local disk. Purge and automatic expiry are deferred beyond v1.0.
- Trash contents are not indexed and not versioned; they are recovery state only.
- The workspace root must be writable for deletion to succeed. *Superseded by Amendment 1:
  the source needs read and delete permission; the trash volume needs write.*

## Alternatives rejected

- MySQL soft-delete: unrecoverable after database loss, inconsistent with files.
- Hard delete: irreversible; one bug destroys notes.
- OS recycle bin: platform-specific and unreliable from a service process.

## Related

ADR-0002, ADR-0003; `docs/ARCHITECTURE.md` §9.

## Amendment 1 — 2026-11-25

Approved by the project owner. Replaces the trash location and the Git-exclusion mechanism.

### Decision

- **Trash lives outside every registered workspace**, under the application data directory:
  - Windows: `%LocalAppData%\DevKnowledge\<instance>\trash\<workspace_id>\<ulid>\`
  - macOS: `~/Library/Application Support/DevKnowledge/<instance>/trash/`
  - Linux: `$XDG_STATE_HOME/devknowledge/<instance>/trash/`
- Each entry contains `manifest.json` and the preserved payload.
- Manifest fields: `schema_version`, `workspace_id`, `original_rel_path`, `note_pk`
  (internal, nullable),
  `content_hash` (SHA-256 of file bytes; deterministic tree hash for directories),
  `size_bytes`, `deleted_at` (UTC), `deleted_by`.
- **Cross-volume safety:** attempt an atomic `rename` into trash. On `EXDEV`, copy to a temp
  entry in trash, fsync the file, fsync the directory, write and fsync the manifest, then
  unlink the source. *(Ordering superseded by Amendment 3 §3.3: flush → verify → publish payload
  → publish manifest → re-verify source → unlink, with the source never removed before a valid
  manifest exists.)* The deletion is committed only when the journal records `committed`.
- **Crash recovery:** for an uncommitted deletion, if the source still exists the trash entry
  is discarded; if the source is gone the deletion is completed from the valid entry.
- **Restore:** verify the content hash, then move or copy back. Never overwrite an existing
  path; report a conflict instead.
- **Git:** never modify `.gitignore` or `.git/info/exclude`. Trash is invisible to Git
  because it is outside the worktree.
- **Purge:** future explicit action. The initial release retains recoverable trash entries.

### Consequences

- The workspace root needs read and delete permission, not write permission for trash.
- The application data volume needs space proportional to deleted content.
- Trash may contain sensitive notes; the directory must be user-private and is excluded from
  uploads and reviews.
- `.devknowledge/` is no longer created inside user workspaces; existing occurrences are
  ignored, not deleted.

## Amendment 2 — 2026-11-25

Approved by the project owner. Platform-specific cross-volume behavior (F-2026-11-25-06).

### Device boundaries

- Windows reports `ERROR_NOT_SAME_DEVICE` (17) when source and trash are on different
  volumes.
- POSIX reports `EXDEV`.
- Both are treated identically: fall back to the copy path, never fail the delete.

### Durability differences

- POSIX: `fsync` the copied file and the containing directory before unlinking the source.
- Windows: `FlushFileBuffers` on the copied file; directory fsync is not available through
  Go and is not relied upon. The manifest is the durable record.
- Do not assume a directory fsync has the same effect on both platforms.

### Crash-safe ordering (cross-volume)

1. Journal `INTENT` (source path, hash, deletion ID).
2. Copy the payload into a temporary entry under trash.
3. Verify the copied payload hash equals the source hash.
4. Flush the payload (platform-specific, above).
5. Write `manifest.json` to a temporary name, flush it, then rename it into place.
6. Unlink the source.
7. Journal `FS_APPLIED`, then `COMPLETED` after index update.

Recovery:

- source absent, manifest valid, payload hash matches → complete the deletion;
- source present, entry valid → discard the entry, keep the source;
- payload hash mismatch or manifest missing → quarantine; never delete the source.

> **Superseded by Amendment 3 §5.** The second bullet is wrong for a published entry: if the
> payload and manifest are durable and the source still hashes to the recorded value, the
> deletion is complete except for the unlink, so it is finished rather than discarded.
> Discarding is correct only when publication never completed (no valid payload). The ordering
> in §"Crash-safe ordering (cross-volume)" above is likewise replaced by Amendment 3 §3.3,
> which publishes the payload before the manifest and re-verifies the source before unlinking.

Nothing in this amendment modifies `.gitignore`, `.git/info/exclude`, or Git internals.

## Amendment 3 — 2026-11-25

Approved by the project owner. Replaces the ordering in Amendment 2 with a complete,
platform-specific, crash-safe publication protocol (review finding C3).

### 1. Mandatory invariant

> **The source file must never be deleted before the recoverable trash object and its manifest
> have been durably published according to the supported platform guarantees.**

Two consequences are normative:

- "Durably published" means the bytes *and* the record that identifies them are on disk in the
  form the platform's guarantees allow this application to request. Where a platform cannot
  provide a guarantee, §4 defines the safe fallback rather than an assumption.
- Recovery never infers success from a journal state. It reads the disk.

### 2. Manifest

The manifest is immutable once published; entry lifecycle lives in the journal, not in the
manifest. Fields:

```
schema_version, workspace_id, operation_id, original_rel_path, original_path_key,
note_pk (nullable, advisory), content_hash, size_bytes, deleted_at (UTC), deleted_by,
payload_name ("payload")
```

For v1.0 the service authorizes restore with the entry ID, workspace capability, and the
existing restore checks. `deleted_by` records the local instance identifier for provenance.
The v1.0 manifest omits `restore_token`.

Publication is: write `manifest.json.tmp`, flush it, `Root.Rename` it to `manifest.json`,
then flush the entry directory (§4). A directory containing only `manifest.json` and no
payload is **not** a valid entry.

### 3. Publication protocols

#### 3.1 Same-volume publication

"Same volume" is decided by attempting the cross-root move and observing success; the
alternatives are not probed ahead of time.

| # | Step | Durability action |
|---|---|---|
| S1 | Journal `INTENT` with source path, `source_hash`, `operation_id`, entry id | `fsync` journal |
| S2 | Create entry directory `<trash>/<ws>/<ulid>/` | flush trash parent (POSIX) |
| S3 | Write `manifest.json.tmp` with the §2 fields | flush file |
| S4 | **Publish manifest:** `Root.Rename` tmp → `manifest.json` | flush entry dir (POSIX) |
| S5 | **Publish payload:** move the source into `payload` with the single audited cross-root primitive (§3.2). This step *is* the source deletion — they are one atomic operation | flush entry dir (POSIX) |
| S6 | Re-open `payload`, compute its hash, compare with `source_hash` | — |
| S7 | Journal `FS_APPLIED` | `fsync` journal |
| S8 | Apply the index deletion + `applied_operations` marker in one transaction | `COMMIT` |
| S9 | Journal `INDEX_APPLIED`, `COMPLETED` | `fsync` journal |

Ordering rationale: the manifest must precede the payload move, because the move removes the
source. At the instant the source ceases to exist, an immutable manifest is already durable and
the payload is the same bytes under a new name. This is the mirror image of §3.3, where the
payload must exist before a truthful manifest can be written; both orders satisfy the invariant,
which constrains the instant of source loss, not a global step order.

#### 3.2 The single audited cross-root primitive

`os.Root` operations are intra-root only, so a move from the workspace root to the
application-data root cannot be expressed with `Root.Rename`. `fsroot` therefore exposes one
primitive, used nowhere else:

- Both endpoints are derived from `Root.Name()` of the two registered roots plus **validated
  relative segments**. A client-supplied absolute path is never accepted, and no absolute string
  is stored or logged.
- Before the move, both endpoints are re-resolved through their own `os.Root` handles
  (`Stat`/`Lstat`) so containment and reparse-point rules from Amendment 2 still apply.
- The move uses `os.Rename`. `EXDEV` (POSIX) and `ERROR_NOT_SAME_DEVICE` (Windows) are returned
  as a typed sentinel, and the caller runs §3.3 instead. Any other error aborts the deletion.

#### 3.3 Cross-volume publication

| # | Step | Durability action |
|---|---|---|
| X1 | Journal `INTENT` | `fsync` journal |
| X2 | Create entry directory | flush trash parent (POSIX) |
| X3 | Stream-copy source → `payload.part`, opened exclusively (`O_CREATE` + `O_EXCL`) | — |
| X4 | **Flush content:** `File.Sync()` on `payload.part` | POSIX `fsync`; Windows `FlushFileBuffers` |
| X5 | Re-open `payload.part`, recompute SHA-256, compare with `source_hash`. Mismatch aborts without touching the source | — |
| X6 | **Publish payload:** `Root.Rename` `payload.part` → `payload` | flush entry dir (POSIX) |
| X7 | **Publish manifest:** write tmp, flush, `Root.Rename` → `manifest.json` | flush entry dir (POSIX) |
| X8 | Re-hash the source; compare with `source_hash`. A difference means newer state exists (§5) | — |
| X9 | **Delete source:** `Root.Remove(rel_path)` | — |
| X10 | Flush the source directory so the unlink is durable | POSIX only; unavailable on Windows |
| X11 | Journal `FS_APPLIED` | `fsync` journal |
| X12 | Index deletion + marker in one transaction; `INDEX_APPLIED`; `COMPLETED` | `COMMIT`, `fsync` |

Here the payload is published before the manifest, because a manifest must describe an object
that already exists; and both precede the unlink, which is the only step that loses data.

### 4. Platform durability

The two platforms are specified separately. **No equivalence is claimed**, and none may be
asserted without evidence produced by the Gate B durability probe
(`docs/PLAN-PHASE0.md` §7.3, row 28).

**POSIX (Linux, macOS)**

- `File.Sync()` is `fsync(2)`; it is applied to the payload, the manifest temp file, and each
  directory entry that must survive a crash (opened as a directory handle and synced).
- Required barriers, in order: payload content → rename → containing directory.
- `fsync` does not force physical media on all hardware. macOS additionally offers
  `F_FULLFSYNC`, which Go's standard library does not expose; v1.0 does **not** request a
  hardware flush and records this as a residual risk.
- Reflink and copy-on-write filesystems may return before the extent is on stable media; the
  verification read at X5 and the journal record are the compensating controls.

**Windows**

- `File.Sync()` is `FlushFileBuffers`, valid on file handles and applied to the payload and the
  manifest temp file.
- **Directory flush is not available.** Go exposes no API that fsyncs a Windows directory, and
  `FlushFileBuffers` on a directory handle does not provide the POSIX directory guarantee. NTFS
  journals metadata, so a rename is normally recoverable after power loss, but that is a
  filesystem property, not a guarantee the application can request, and it is not claimed here.
- Therefore the application does **not** claim that a published rename survives a power loss.
  It claims only that it can always classify the outcome and never destroy the last copy: the
  journal `INTENT` is flushed before any move, the manifest is flushed before the source is
  removed, and recovery distinguishes every combination in §5.
- The residual windows are documented, not hidden: a rename may be lost, and a directory entry
  may be absent after a crash even though its content flush completed.

**Safe fallback when a guarantee is unavailable**

If the content flush in X4 (or its S6 equivalent) returns an error — an unsupported network
share, an exotic filesystem, a handle without flush rights — the destructive step is **not
performed**. The operation fails closed with `E_DURABILITY_UNVERIFIED` (500), the source is
retained, the entry is marked invalid by the journal, and the user sees an explicit
durability error rather than a silent deletion. Refusing the delete is always preferable to
deleting without a recoverable copy.

### 5. Recovery after every interruption point

**Disk state is authoritative over recorded state.** A record whose journal state claims more
progress than the disk supports is **regressed** to the state the disk supports, reported, and
re-processed; a record is never advanced on the strength of its own state field.

| Interrupted after | Observable state | Recovery |
|---|---|---|
| S1 / X1 | source present; no entry | Not published. Republish from `INTENT`, or `ABANDONED` |
| S2 / X2 | source present; empty entry dir | Not published. Remove the empty dir, then republish or abandon |
| S3 (tmp manifest only) | source present; only `manifest.json.tmp` | Not published. Discard the tmp file and the entry, then republish or abandon |
| S4 (same-volume) | source present; valid manifest; no payload | Publication incomplete. Repeat S5, then continue |
| X3–X5 | source present; `payload.part` incomplete or unverified | Not published. Discard `payload.part`; source is intact; republish or abandon |
| X6 (payload, no manifest) | source present; `payload` valid; manifest absent | Publication incomplete. Write the manifest, then continue at X8 |
| X7 / after S5 | source present; payload valid; manifest valid | Publication complete but unlink pending. Re-verify both hashes, then complete X9–X12 |
| S6 verify | payload hash ≠ `source_hash` | Contradictory. Quarantine; keep the entry; never delete the source; never purge |
| S7–S12 / X11–X12 | source absent; payload + manifest valid, hashes match | Fully applied. Finish the idempotent index step (§ADR-0003 Amendment 3 §4) |
| X8 (source changed) | source present with hash ≠ `source_hash`; entry published | Newer state exists. `ABANDONED`; keep the source; never unlink; never treat the entry as the current note |
| any, then power loss on Windows losing the rename | source present; manifest valid; no payload | Treated as "publication incomplete" (S4 row), never as data loss |
| any, then power loss on Windows losing the unlink | source present; payload + manifest valid | Treated as "unlink pending" (X7 row) and completed |
| source absent; payload absent | nothing published, nothing deleted | Contradictory. Quarantine; retain the index row; report the note unavailable |
| source absent; manifest missing or corrupt | entry cannot be trusted | Quarantine; never purge; manual resolution |

Additional rules:

- **Never overwrite unexpected files.** If the entry directory or any target name already
  exists, the operation fails with a typed conflict instead of reusing it. Entry ids are ULIDs,
  but the check is not optional.
- **Never delete the source on ambiguity.** Every ambiguous row above preserves both sides.
- Quarantined entries are excluded from purge and from compaction.
- A published entry is only removed by an explicit purge or a completed restore; recovery never
  deletes one to "clean up".

### 6. Restore

Restore is a mutation and requires current write authorization for the workspace
(`docs/DESIGN-WORKSPACE-ACCESS.md` §9):

1. Verify the request against the workspace's **current** capabilities at operation time.
2. Read `manifest.json`; verify `payload` exists and its SHA-256 equals `content_hash`.
3. Refuse to overwrite: if the destination exists, return a conflict with both hashes.
4. Journal `INTENT` (op `restore`), `fsync`.
5. Copy the payload back through the workspace `os.Root` to a temp name in the destination
   directory, flush it, verify its hash, then `Root.Rename` onto the destination.
6. Journal `FS_APPLIED`; index the note; `INDEX_APPLIED`; `COMPLETED`.
7. Remove the entry directory (`Root.RemoveAll` on the application-data root) only after
   `COMPLETED`.

Recovery: destination hash equals `content_hash` and the entry still exists → complete step 7.
Destination absent → not applied; the entry is intact and the restore can be retried or
abandoned. Destination present with a different hash → quarantine; never overwrite.

### 7. Consequences

- The most dangerous operation in the product now has a written, testable protocol for every
  interruption point on both platforms.
- Cross-volume deletes cost one full copy and one verification read; same-volume deletes cost
  two directory operations.
- Windows carries a documented durability residual that the design compensates for by never
  trusting journal state, rather than by claiming a guarantee it cannot request.
- `E_DURABILITY_UNVERIFIED` is a new typed failure: a delete that cannot be made durable is
  refused, and the note stays where it is.

### Related review findings

C3. Cross-references: `docs/DATABASE.md` §11; `docs/ARCHITECTURE.md` §9; permission checks in
`docs/DESIGN-WORKSPACE-ACCESS.md` §9.

## Amendment 4 — Final destructive boundary

**Accepted on 2026-11-28.** The X8 hash can change before path-based X9 removal. Demonstrate a platform
primitive that either keeps the observed source protected through removal or preserves any
displaced bytes through the operation. App-level writer exclusion and re-hashing alone cannot
establish this against an independent writer. Apply the same requirement during replay, and
at the final destructive boundary for rename or same-volume publication when applicable.

If the target cannot meet the boundary, leave the source and any already published trash
entry in place and return `E_DURABILITY_UNVERIFIED` with recoverable evidence. Do not treat
an incomplete removal as a completed delete. Choose the supported primitive after P1-WRITE-02
and P1-TRASH-01. The existing publication ordering and last-copy requirement still apply.

Retain recoverable trash in v1.0. A completed restore can retire its entry. Both manual purge
and automatic expiry are deferred. Use the entry ID and current workspace capabilities for
restore authorization. The manifest uses the field list in Amendment 3 §2 without a restore token.
