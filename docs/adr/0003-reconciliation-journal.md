# ADR-0003: Durable Reconciliation Journal

- Status: Accepted (amendments 1–3, 2026-11-25)
- Date: 2026-11-24
- Decisions: D3; refinements R2, R8; scope decisions S13, S14

## Context

A save touches two stores that cannot share a transaction: the filesystem and MySQL. A
crash between them leaves them inconsistent. In-memory pending state is lost on crash, so
recovery would be guesswork.

## Decision

> **Amended 2026-11-25 (Amendment 2).** The state names below are superseded by
> `INTENT → FS_APPLIED → INDEX_APPLIED → COMPLETED`; recovery rules are in Amendment 2.

Maintain an append-only journal under the application data directory (Amendment 1):

- One JSON object per line: `{seq, op, workspace_id, rel_path, note_id, before_hash,
  after_hash, state, ts}`.
- CRC32 per line; a corrupt tail is truncated at the last valid record.
- `fsync` before the operation is acknowledged to the client.
- State machine: `intent → fs_applied → indexed → committed`.
- On startup, replay from the last checkpoint; replay is idempotent keyed by
  `(seq, note_id)`.
- Compaction only after `committed`, keeping the last checkpoint.

Ordering for a save: journal `intent` → atomic file write → journal `fs_applied` → index
update → journal `indexed` → journal `committed`. A failure after `fs_applied` leaves a
durable record that `reindex` and replay can repair.

## Consequences

- Content safety is independent of database availability.
- Journal replay is the recovery path after a crash; `reindex` remains the full rebuild.
- Journal grows until compaction; bounded by checkpoints.
- Journal state is file-backed and excluded from Git and indexing.

## Alternatives rejected

- In-memory pending queue: lost on crash.
- Database transactions for both stores: impossible with a filesystem participant.
- No journal, repair by scanning: cannot distinguish intent from accident.

## Related

ADR-0002, ADR-0007, ADR-0008; `docs/ARCHITECTURE.md` §9.

## Amendment 1 — 2026-11-25

Approved by the project owner.

- The journal root moves **outside every registered workspace**: under the application data
  directory, one file per workspace.
  - Windows: `%LocalAppData%\DevKnowledge\<instance>\journal\<workspace_id>.jsonl`
  - macOS: `~/Library/Application Support/DevKnowledge/<instance>/journal/`
  - Linux: `$XDG_STATE_HOME/devknowledge/<instance>/journal/`
- The checkpoint lives beside the journal.
- Rationale: the journal must never appear in the user's Git worktree, must not require
  `.gitignore` or `.git/info/exclude` changes, and must not fail when the workspace is
  read-only.
- Record format, CRC, fsync discipline, state machine, idempotent replay, and compaction are
  unchanged.
- On startup, the journal is replayed per workspace; a missing checkpoint or corrupt tail
  triggers a full reindex (`docs/DATABASE.md` §11). *(The checkpoint rule in this sentence is
  superseded by Amendment 3 §5: a missing checkpoint alone replays from the first record, and
  only a structurally damaged or missing journal requires a full reindex.)*

## Amendment 2 — 2026-11-25

Approved by the project owner. Defines operation states and recovery; defers compaction
optimization (F-2026-11-25-04, F-2026-11-25-09).

### States

`INTENT → FS_APPLIED → INDEX_APPLIED → COMPLETED`

The lowercase states in the original decision are superseded by these names.

### Recovery, per operation

**Save** — compare the file hash with `before_hash` and `after_hash`:
- `after_hash` → resume at `INDEX_APPLIED`;
- `before_hash` → filesystem not applied; re-apply from `INTENT`, or abandon;
- neither → ambiguous: quarantine the record and leave the file untouched.

**Rename** — verify source and destination:
- destination with the expected hash and source absent → complete;
- both absent, or both present → ambiguous; quarantine; delete neither.

**Delete** — reconcile workspace source with the external trash manifest:
- source absent + valid manifest → complete;
- source present + valid entry → discard the entry, keep the source;
- mismatch → ambiguous; quarantine.

> **Superseded by Amendment 3 §2.** The delete bullet "source present + valid entry → discard
> the entry" conflates two different states: an entry that was never published, and an entry
> that was published but whose unlink did not stick. Amendment 3 distinguishes them and
> completes the unlink in the second case. The rename rule gains one same-`path_key` exception
> for case-only renames.

### Ordering

- Filesystem recovery runs first; index replay is a separate phase.
- If MySQL is unavailable: complete filesystem recovery, leave records at `FS_APPLIED`, defer
  index replay, and resume when the database returns.
- Ambiguous records are preserved for manual recovery. Nothing is overwritten.

### Durability scope

- Implement essential durability: fsync before acknowledgement, CRC per record, replay,
  checkpointing.
- Aggressive compaction (rewriting the journal, multi-generation segments) is **deferred**;
  compact only completed prefixes.

### Record identity

- Each record carries an `operation_id`; replay idempotency is keyed by
  `(seq, operation_id)`.
- The internal `notes.id` may be recorded as `note_pk` when known; it is not a portable
  identity and must not be the only way to locate a file.
- The original `note_id` field in the record format is superseded.

## Amendment 3 — 2026-11-25

Approved by the project owner. Completes the operation-specific recovery specification,
makes index application idempotent at the database, and defines damaged-journal handling
(review finding C2). Amendment 2 named the states; this amendment makes each state transition
checkable against the disk.

### 1. Save: recoverable after-content before replacement

A save must never depend on a temporary file inside the workspace surviving a crash. The
intended content is published to application data **before** the filesystem replacement:

1. Journal `INTENT` with `before_hash`, `after_hash`, `path_key` and the `spill` name; `fsync`.
2. Write `<journal>/spill/<operation_id>.after`; `fsync` the spill file.
3. Replace the target atomically inside the workspace `os.Root` (temp file in the same
   directory, flush, `Root.Rename`).
4. Journal `FS_APPLIED`; `fsync`. Index apply. `INDEX_APPLIED`. `COMPLETED`. Delete the spill.

Both hashes are mandatory. `before_hash` for a file that did not exist is recorded as the
**all-zero digest sentinel** (`0x00` × 32), which SHA-256 cannot produce for real content. It is
not the empty-file digest, so "absent" and "empty" remain distinguishable.

### 2. Recovery compares actual disk state

Recovery hashes the file and compares against the record. It never advances a record on the
strength of the recorded state alone, because the state write and the effect it describes are
separate writes. **Disk state is authoritative:** when a recorded state claims more progress
than the disk supports — the normal outcome of a Windows rename that a power loss discarded —
the record is regressed to the state the disk supports, reported, and re-processed.

**Save**

| Disk state | Action |
|---|---|
| `after_hash` | Resume at index application |
| `before_hash` | Re-apply from the spill, after verifying `SHA-256(spill) == after_hash` **and** re-hashing the target immediately before replacing it |
| `before_hash`, spill unavailable or corrupt | Abandon; the file never changed and nothing is ambiguous |
| neither hash | Quarantine; file untouched |
| absent, `before_hash` was the all-zero sentinel | Re-apply from spill |
| absent, `before_hash` was a real digest | Quarantine; never re-create silently |

**Rename**

| Source | Target | Action |
|---|---|---|
| present, hash `== source_hash` | absent | Re-apply the rename |
| absent | present, hash `== source_hash` | Applied; index the new path |
| present, hash `== source_hash` | present, same `path_key` | Case-only rename on a case-insensitive profile; treat as applied and update the spelling |
| present | present, different `path_key` | Quarantine; delete neither |
| present | present, target hash ≠ `source_hash` | Quarantine; **never overwrite the target** |
| present, hash ≠ `source_hash` | any | Quarantine; source changed after the intent |
| absent | absent | Quarantine |

**Delete**

| Source | Trash object | Action |
|---|---|---|
| present, hash `== source_hash` | absent | Publication incomplete: **do not delete**; republish or abandon |
| present, hash `== source_hash` | valid, payload hash `== source_hash` | Published but unlink did not stick: complete the unlink |
| absent | valid, payload hash `== source_hash` | Finish the index step |
| present, hash ≠ `source_hash` | any | Abandon; newer state; never publish, never delete |
| present | missing, corrupt, or payload hash ≠ `source_hash` | Quarantine; never delete the source, never purge |
| absent | absent | Quarantine; retain the index row and report the note unavailable |

### 3. Historical operations never overwrite newer filesystem state

- For one `path_key`, only the highest-`seq` unfinished record is actionable; every lower-`seq`
  unfinished record for that key becomes `SUPERSEDED` and may not touch the filesystem.
- A record whose observed disk state matches neither of its recorded hashes is never re-applied.
- Recovery only ever *reads* user content, with one exception: completing an unapplied save from
  a spill, and only while the target still hashes to `before_hash`.

### 4. Idempotent index application

Index changes for one operation are applied **exactly once**, keyed by `operation_id`:

```sql
BEGIN;
  INSERT INTO applied_operations (operation_id, workspace_id, applied_at) VALUES (?, ?, UTC_TIMESTAMP(6));
  -- duplicate key → already applied → ROLLBACK, report a no-op
  <index DML>
COMMIT;
```

- The index DML **and** the applied-operation marker commit in one MySQL transaction. There is
  no multi-store transaction; the journal is the durable record of intent.
- The marker is inserted first, so a partial failure rolls it back with the DML.
- Retrying an already-committed operation is a no-op: the duplicate `operation_id` aborts before
  any DML, and the journal record advances to `COMPLETED`.
- **The table is rebuildable.** It is derived bookkeeping, deleted by a full reindex, and never
  backed up; index DML is itself idempotent (upsert by identity), so clearing the table is safe.

### 5. Damaged tail, damaged checkpoint, preserved ambiguity

- **Torn/invalid tail:** truncate at the last valid record boundary after CRC, JSON and `seq`
  validation. Never cut a record. Report the discarded range.
- **Structurally damaged journal** (a CRC-valid record failing validation, or a `seq` gap): do
  not truncate. Copy it aside to `<journal>/damaged/`, stop recovery, and require a full reindex.
- **After truncation:** run a verification sweep that re-hashes indexed notes, because the
  effects of the discarded suffix are unknowable.
- **Damaged or missing checkpoint:** replay from the first record in the journal. Compacted
  prefixes contain only `COMPLETED`/`SUPERSEDED` records, so this is sufficient. A lost
  checkpoint alone never forces a reindex; a missing journal with a populated index does.
- **Ambiguity is preserved, not resolved:** a quarantined record is written with its evidence
  to `<appdata>/…/quarantine/<workspace_id>/<operation_id>.json`, is never compacted or
  rewritten, is surfaced in diagnostics, and keeps the note `pending` in the UI. Resolution is
  manual and recorded. Nothing is overwritten.

### Consequences

- The journal is now sufficient to finish or refuse every operation after an arbitrary crash,
  and the decision is checkable by anyone holding the file, the record and the manifest.
- Spill files consume space equal to in-flight content and are deleted at `COMPLETED`.
- A crash can no longer create a silent partial index: either both the DML and the marker
  commit, or neither does.
- Quarantine is a first-class, visible state rather than an implicit "try again later".

### Related review findings

C2. Protocol details: `docs/DATABASE.md` §11; operation flows: `docs/ARCHITECTURE.md` §9.
