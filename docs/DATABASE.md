# DevKnowledge — Database Design

| Field | Value |
|---|---|
| Document | Database Design |
| Version | 1.8 (v1.0 identity and search decisions) |
| Date | 2026-11-28 |
| Status | Gate A approved on 2026-11-28 |

## Decision status vocabulary

- **Confirmed** — approved (accepted ADR). **Proposed** — awaiting approval.
- **Deferred** — direction accepted, not implemented in this phase.

## 1. Cardinal invariant

**MySQL is a derived index. It never holds a fact that cannot be rebuilt from Markdown
files or filesystem configuration.** Deleting the database and running
`devknowledge reindex` must restore full functionality — including for files that contain no
front matter at all.

Consequences, all **Confirmed** (ADR-0002, Amendments 1–3):

- Note bodies and titles come from files.
- Tags, aliases and an optional `note_id` may live in YAML front matter.
- **Front matter is optional.** A plain `.md` file with no front matter must index.
- The workspace registry lives in a filesystem config file, not in a table.
- Journal and trash state live on disk.
- Every table below is disposable.

**Cloud schema is out of scope.** A future cloud database is a separate store with separate
migrations. It must never become the authority for content (ADR-0011 accepted boundary;
ADR-0012 `Proposed`).

## 2. Scope by phase

| Phase | Schema |
|---|---|
| Phase 0 (Gate B) | `schema_migrations` (tool-owned) and `app_meta` only — enough to prove connectivity and the migration pipeline |
| Phase 1 (Initial v1.0) | `notes`, `tags`, `note_tags`, `links`, `applied_operations` |
| Phase 2 (Future hybrid) | Separate cloud schema, not designed here |

No tables are created in Stage A. This document is design only.

Project metadata, global and project rules, and drafts have device-local sources. Their
storage verification is tracked in the [architecture](ARCHITECTURE.md#13-detailed-design-verification).
The MySQL schema remains a derived index.

## 3. Note identity (C1)

This section is normative. It replaces path-string identity with a hashed canonical path
identity, because a collation-based comparison cannot express filesystem identity.

### 3.1 Three identities, none interchangeable

| Concept | Definition | Permanent? |
|---|---|---|
| **File identity** | `(workspace_id, path_key_hash)` — the physical location of a note, hashed from a canonical path representation (§3.2) | Yes, while the path and the identity profile are unchanged |
| **Internal identity** | `notes.id`, `BIGINT UNSIGNED AUTO_INCREMENT` | **No.** Database-local, reassigned by a full reindex (§7) |
| **Declared identity** | `notes.frontmatter_note_id`, optional, nullable, non-unique | No. Advisory metadata only |

Rules:

1. The MySQL primary key is the internal `id`. No file-provided value is ever a primary key.
2. `UNIQUE (workspace_id, path_key_hash)` enforces one row per file location.
3. `rel_path` stores the **original relative path as observed**, for display, diagnostics and
   filesystem access. It is not an identity and is not used for uniqueness or lookup.
4. Files without front matter, and files without `note_id`, index normally.
5. Indexing is strictly read-only on user files: it never creates, injects, rewrites, or
   normalizes front matter, and never touches mtime.
6. Store a nonempty string `frontmatter_note_id` verbatim when it fits the derived column.
   Treat unrepresentable values as absent for indexing and record a diagnostic. Duplicate
   values are allowed and reported. The original metadata remains in the Markdown file.
7. **Internal `notes.id` is never treated as a permanent document identity.** It is not
   written to files, not exported, not stored in the registry, not embedded in URLs the user
   can bookmark across a reindex, and not accepted from a client as an identity claim.

### 3.2 Canonical path identity representation

`path_key_hash` is `BINARY(32)`:

```
path_key_hash = SHA-256( PATH_KEY_BYTES )
```

`PATH_KEY_BYTES` is built from the workspace-relative path segments in order, using a
length-free but unambiguous encoding, because segments may never contain NUL (validation
rejects it in `DESIGN-WORKSPACE-ACCESS.md` §3):

```
PATH_KEY_BYTES = MAGIC 0x00 PROFILE_ID 0x00 FOLD_VERSION 0x00 FOLD(s1) 0x00 … FOLD(sn) 0x00

MAGIC        = "dk.pathkey.v2"        ASCII, 13 bytes
PROFILE_ID   = "win-ci" | "posix-ci" | "posix-cs"
FOLD_VERSION = stable non-empty NUL-free ASCII identifier of the implementation and data
FOLD         = profile-specific, below
```

Properties, all deliberate:

- The **workspace root is not part of the representation**; `workspace_id` scopes it. Moving
  or re-registering the root under the same workspace does not change note identity.
- Segments are NUL-terminated and NUL-free, so `[a]` and `[a, ""]` cannot collide, and no
  escaping or length prefix is required.
- `MAGIC`, `PROFILE_ID`, and `FOLD_VERSION` are inside the hash so a representation, profile,
  or folding revision change invalidates the previous keys.
- The hash is computed from the **validated segment list**, never from a raw string with
  separators, so `a//b`, `a/./b` and `a/b` are not reachable as distinct inputs.

### 3.3 Identity profiles: case and Unicode

Filesystem identity is a property of the **volume**, not of MySQL. The profile is selected at
registration and recorded in the workspace registry as `path_key_profile`; it is also copied
to `app_meta` (§4) so a mismatch is detectable.

| Profile | Volumes | `FOLD(s)` | Case behavior |
|---|---|---|---|
| `win-ci` | Windows NTFS/ReFS defaults | `s` unchanged, then **simple uppercase** mapping (1:1 per code point, locale-invariant) | Case-insensitive, case-preserving |
| `posix-ci` | macOS APFS/HFS+ defaults; case-insensitive Linux mounts | `NFC(s)`, then **simple lowercase** mapping (1:1) | Case-insensitive, normalization-insensitive |
| `posix-cs` | Linux ext4/XFS/btrfs defaults | `s` unchanged (exact UTF-8 bytes) | Case-sensitive, byte-exact |

Why not `utf8mb4_0900_ai_ci`:

- `ai_ci` is case-insensitive **and accent-insensitive**. It would treat `café.md` and
  `cafe.md` as the same key on a Linux volume where they are two distinct files, and would
  merge `Résumé.md` with `Resume.md` on any volume.
- It applies Unicode collation weights, which are unrelated to NTFS upcase or APFS
  normalization.
- Therefore **no uniqueness, lookup or comparison of filesystem identity uses a MySQL
  collation**. `rel_path` is declared `utf8mb4_bin` so any accidental string comparison is at
  least code-point exact, and identity itself is always the hash.

Deliberate consequences:

- **Windows is not normalization-insensitive, so `win-ci` does not normalize.** NTFS treats
  NFC and NFD spellings as different names; NFC-folding them would merge two real files. The
  two spellings hash differently and index as two notes.
- **`posix-cs` never folds case or normalizes.** `A.md` and `a.md` on Linux are two notes.
- **Simple (1:1) case mapping is used, never full case folding.** Full folding can expand one
  code point into several (`ß` → `ss`), which no filesystem does; expansion would make
  distinct names collide.
- A case-only rename on `win-ci`/`posix-ci` keeps the same `path_key_hash`, so it updates
  `rel_path` to the newest spelling and preserves the row (and `id`). It is not a
  delete-and-insert.

**Confirmed:** [ADR-0002 Amendment 3](adr/0002-filesystem-authority.md#amendment-3--versioned-path-folding)
uses the v2 encoding in §3.2. Store the verified `path_key_profile` and `path_key_fold_version` in
the registry and published index metadata in `app_meta`. The active implementation must match the
registry version and conform to the current volume and applicable directory modes before publishing
keys. Exact-name tree and Markdown reads use the filesystem without a path key.
[Workspace access design](DESIGN-WORKSPACE-ACCESS.md#31-directory-tree-and-markdown-reads)
On mismatch, preserve workspace files and drafts with their original paths, block old index use,
and reconcile private references by revalidating the original path. Keep ambiguous references
recoverable for explicit resolution. Publish the rebuilt rows and index metadata in one database
transaction, then publish the verified profile, fold version and generation in the local catalog.
The index becomes available when all three agree across the runtime, database and catalog.
P1-FS-02 selects the exact pinned folding table and proves conformance before enabling the profile.

The P1-FS-02 implementation uses `workspace_path_index` (migration 2) for the path projection.
It locks the workspace metadata when reading or updating a keyed row, then verifies the generation
again inside the transaction. A rebuild replaces only that workspace's projection and publishes
`path_key_profile:<id>`, `path_key_fold_version:<id>`, and `index_generation:<id>` in the same
transaction. If catalog publication fails after the commit, the generation mismatch blocks the
index until a successful retry. The full note, tag and link index described in §7 is a later slice.

### 3.4 Collision handling

A hash collision is either a genuine SHA-256 collision or a **profile mismatch** (rows hashed
under a different representation). Both are handled identically, because both are unsafe to
merge.

On a unique-key conflict for `(workspace_id, path_key_hash)`:

1. Read the existing row's `rel_path` and `id`.
2. Recompute `PATH_KEY_BYTES` from `split(existing.rel_path)` under the workspace's current
   profile.
3. Compare the recomputed **canonical bytes** with the candidate's canonical bytes — not the
   hashes. Under the system-table NTFS profile, byte equality at different spellings
   also requires a handle-based file identity check.
4. **Equal** → the same file location. Treat as an upsert by `id`; update the mutable columns
   and store the newly observed `rel_path` spelling. If the system-table profile cannot
   prove the same file identity or verify it through an app-journaled rename, reject
   with `E_PATH_KEY_COLLISION`.
5. **Not equal** → the same 32-byte hash names two different canonical paths, or the index was
   built under another profile. Reject with `E_PATH_KEY_COLLISION`, write no row, merge
   nothing, and record a diagnostic containing `workspace_id`, both relative paths, the
   profile id and both canonical byte strings.

A rejected row is never silently dropped: the note remains readable from the filesystem, the
index reports the note as unindexed, and the condition is surfaced in reindex output. Because
a real SHA-256 collision is astronomically unlikely, the practical cause is a profile change,
and the documented remedy is a full reindex (§7).

**Profile drift fails closed.** On startup, if the index's profile or folding version differs
from the registry, or the registry's version differs from the active implementation, the
workspace's index is treated as unusable
(`schema=pending`, reason `path_key_profile_mismatch`) and a reindex is required before writes
or search are served. A missing `app_meta` row for an existing workspace is treated the same
way.

### 3.5 Windows 8.3 short names

- **8.3 short names are not part of path identity.** Identity is always derived from the
  long name observed by directory enumeration.
- Indexing enumerates entries through `os.Root` and records the enumerated name; it never
  synthesizes or expands a short name.
- A key-dependent lookup must resolve to an enumerated name using the verified profile. Reject
  an identified 8.3 alias with `E_PATH_SHORTNAME` (400). The exact-name reader returns
  `E_NOT_FOUND` when the requested spelling is absent from the enumeration.
- `GetLongPathNameW` is limited to display of existing paths. No short-name expansion is performed
  anywhere in the index path. [Path-key gate](DESIGN-WORKSPACE-ACCESS.md#32-canonical-path-keys-and-degraded-operation)
- A newly created name that literally contains `~` (for example `notes~1.md`) is a normal
  name and gets its own identity. It is not treated as an alias of anything.

### 3.6 Junctions, symlinks and reparse points

- **The registered root may itself be a junction or symlink.** It is resolved once at
  registration; the registry stores the resolved path plus volume serial and file ID, and
  identity checks use the file ID, never a path string.
- **A reparse point inside a workspace is not a valid note path.** `fsroot` resolves each
  segment with `Root.Lstat` and native attribute checks. Reject detected reparse points:
  - target outside the root, absolute, or unresolvable → `E_PATH_OUTSIDE_ROOT` (400);
  - target inside the root → `E_PATH_REPARSE` (400), because one file reachable by two names
    would have two identities.
- Directory enumeration skips reparse-point entries; they are neither indexed nor followed.
  This is deliberate: Go documents that `os.Root` methods "do not prohibit traversal of
  filesystem boundaries, Linux bind mounts, /proc special files", so containment policy cannot
  be delegated to `os.Root` alone. Rejecting reparse points inside the workspace, plus the
  post-open file-ID check, is the compensating control.
- Mount points and volume mount points inside a workspace are unsupported for the same reason
  and are reported by reindex as skipped entries, not as notes.
  The [filesystem design](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes)
  defines the evidence needed for tag-aware and mount-aware checks.

### 3.7 Identity across rename, copy and duplicate (M1)

| Event | Behavior |
|---|---|
| **Rename inside the app** | Same row: `rel_path` updated, `path_key_hash` recomputed, `id` preserved **within the current index generation**. Tags, links and aliases stay attached. |
| **Case-only rename** | Same `path_key_hash` on `win-ci`/`posix-ci`; `rel_path` updated to the new spelling; `id` preserved. |
| **Rename outside the app** | Old path disappears, new path appears. Reindex removes the old row and inserts the new one, so `id` is **reassigned**. Association is best effort only: if exactly one vanished row and exactly one new row share the same `content_hash`, and the new file has no conflicting `frontmatter_note_id`, the index may carry tags and links forward. A `frontmatter_note_id` that matched exactly one vanished row is an alternative association key. Ambiguity (two candidates, or a conflicting declared id) means **no association**: a new row, no merge. |
| **Association is not identity** | Carrying tags forward never makes `id` portable, never merges two files, and never rewrites content. A user-visible note keeps its file and its path; only derived metadata is reattached. |
| **Copy a file** | New path → new row with a new `id`. If the copy carries the same `frontmatter_note_id`, both rows store it; the collision is reported, not repaired. |
| **Duplicate content** | Separate rows, keyed by path. Content hashes are not identities. |
| **Delete** | Row removed only after the trash entry is durably published and the source is gone (ADR-0007, Amendment 3). |
| **Full reindex** | Every row for the workspace is deleted and reinserted (§7). All internal `id` values may change. Nothing may depend on them across a reindex. |

`frontmatter_note_id` exists to support future cross-device correlation (ADR-0012
`Proposed`). It is not needed for correctness today and is never unique.

## 4. Tables (Phase 1, design)

### `app_meta`

| Column | Type | Notes |
|---|---|---|
| `key` | VARCHAR(191) PK, `utf8mb4_bin` | e.g. `instance_id`, `created_at`, `path_key_profile:<workspace_id>`, `path_key_fold_version:<workspace_id>`, `index_generation:<workspace_id>` |
| `value` | VARCHAR(1024), `utf8mb4_bin` | Opaque |

`index_generation:<workspace_id>` increases monotonically and becomes visible in the same
commit as each successful full reindex. Internal consumers can use it to invalidate cached
row references.

### `notes`

Migration `000003` creates the save projection subset of `notes` and the idempotency table
`applied_operations`. Migration `000004` adds search metadata and the ngram index, plus
workspace-scoped tags and links. Reconciliation checks current path-key metadata in the same
transaction that inserts a save operation marker and upserts the derived data.

| Column | Type | Notes |
|---|---|---|
| `id` | BIGINT UNSIGNED PK AUTO_INCREMENT | Internal surrogate; volatile across reindex; never leaves the database |
| `workspace_id` | CHAR(26) | Registered workspace ID (ULID) |
| `path_key_hash` | BINARY(32) NOT NULL | Canonical path identity (§3.2) |
| `rel_path` | VARCHAR(1024) `utf8mb4_bin` | Original workspace-relative path, `/` separators, as observed |
| `filename` | VARCHAR(255) `utf8mb4_bin` | Derived basename including extension, even when the display title differs |
| `frontmatter_note_id` | VARCHAR(26) NULL, `utf8mb4_bin` | Optional `note_id` from front matter, advisory and non-unique |
| `title` | VARCHAR(512) | From front matter, else first heading, else filename |
| `body_text` | LONGTEXT | Markdown body excluding recognized front matter, derived, used for search |
| `content_hash` | CHAR(64) | SHA-256 of file bytes |
| `size_bytes` | BIGINT UNSIGNED | Observed size |
| `mtime_ns` | BIGINT | Filesystem mtime for change detection |
| `front_matter` | JSON NULL | Parsed front matter snapshot, null when absent |
| `indexed_at` | DATETIME(6) | Last successful index time |

Constraints and indexes:

```sql
UNIQUE KEY uq_notes_path  (workspace_id, path_key_hash)
KEY        idx_notes_rec  (workspace_id, indexed_at)
KEY        idx_notes_fmid (frontmatter_note_id)          -- non-unique by design
```

The first `FULLTEXT` implementation and its coverage are specified in §8.

There is no `index_state` column: pending state is derived from the journal (§11).

### `tags`

| Column | Type | Notes |
|---|---|---|
| `id` | BIGINT UNSIGNED PK AUTO_INCREMENT | Internal |
| `workspace_id` | CHAR(26) | Scope |
| `name` | VARCHAR(128) `utf8mb4_bin` | Normalized application-side: NFC + lowercase |

`UNIQUE (workspace_id, name)`. Normalization is application-side so tag identity does not
depend on the database collation either.

### `note_tags`

| Column | Type | Notes |
|---|---|---|
| `workspace_id` | CHAR(26) | Part of both foreign keys and the primary key |
| `note_pk` | BIGINT UNSIGNED | FK → `notes.id`, `ON DELETE RESTRICT` |
| `tag_pk` | BIGINT UNSIGNED | FK → `tags.id`, `ON DELETE RESTRICT` |

Primary key `(workspace_id, note_pk, tag_pk)`. Composite foreign keys enforce that the
note and tag belong to the same workspace.

### `links`

| Column | Type | Notes |
|---|---|---|
| `id` | BIGINT UNSIGNED PK AUTO_INCREMENT | Internal |
| `workspace_id` | CHAR(26) | Scope |
| `source_note_pk` | BIGINT UNSIGNED | FK → `notes.id`, `ON DELETE RESTRICT` |
| `target_note_pk` | BIGINT UNSIGNED NULL | Resolved target, null when unresolved; FK → `notes.id`, `ON DELETE RESTRICT` |
| `target_path_key` | BINARY(32) | Canonical key for resolving the in-workspace Markdown target |
| `target_text` | VARCHAR(512) `utf8mb4_bin` | Original link target |

`UNIQUE (source_note_pk, target_text)`, index on `target_note_pk`.

`ON DELETE RESTRICT` is deliberate: an out-of-order delete fails loudly instead of silently
cascading, which is what makes the dependency order in §7 verifiable.

Both link foreign keys include `workspace_id`. Each complete projection publishes
`projection_version:<workspace_id>` with the same generation as the three path-key keys.
Search gates on the complete projection marker to keep rows upgraded from the partial
`000003` projection out of results until a verified rebuild publishes them.

### `applied_operations`

| Column | Type | Notes |
|---|---|---|
| `operation_id` | CHAR(26) PK | Journal `operation_id`; the idempotency key |
| `workspace_id` | CHAR(26) | Scope, for per-workspace rebuild and cleanup |
| `applied_at` | DATETIME(6) | UTC |

`KEY idx_applied_ws (workspace_id, applied_at)`.

Purpose: exactly-once application of a journal operation's index effect (§11.6). It is
**derived** — it can be discarded and rebuilt; losing it costs nothing but replay clarity.

## 5. Conventions

- Engine InnoDB; charset `utf8mb4`.
- Default collation `utf8mb4_0900_ai_ci` for human-readable columns (`title`, `body_text`).
- **All path-like columns** (`rel_path`, `target_text`, `app_meta.key`, `app_meta.value`,
  `tags.name`) use `utf8mb4_bin`; filesystem identity never depends on a collation.
- Timestamps stored UTC (`DATETIME(6)`), rendered in the user's zone.
- Internal IDs are database-local; workspace IDs are ULIDs generated at registration.
- No absolute filesystem path is ever stored in a column. The workspace root lives only in the
  registry file (§1).
- `rel_path` uses `/` separators regardless of OS.
- No foreign keys across workspaces; all queries filter by `workspace_id`.

Validate lengths before writing derived rows. Use a character-safe prefix for an oversized
display title and record a diagnostic. Omit out-of-range advisory IDs, individual tags, and
derived link edges whose exact targets do not fit their columns. Keep the note row, raw
Markdown body and valid metadata. Never truncate path identity or link/tag identity keys.
Report workspace-relative context without logging note text. A malformed optional metadata
field must not roll back an otherwise valid workspace rebuild.

## 6. Index generation

Every applied mutation belongs to a **generation** for its workspace:

- Publish `app_meta` keys `index_generation:<workspace_id>`, `path_key_profile:<workspace_id>`,
  and `path_key_fold_version:<workspace_id>` in the same transaction as the replacement rows.
- A full per-workspace rebuild can reassign every `notes.id` and advances that workspace's
  generation. Any internal reader that relies on a row handle reads rows and generation from
  the same database snapshot. The API exposes canonical document references (§3), never row IDs.
- `reindex --workspace` is a full rebuild of the selected workspace. Incremental reconciliation
  can change rows for individual paths. Internal caches resolve those paths by canonical key.

## 7. Rebuild procedure (C1)

```
devknowledge reindex [--workspace <id>]
```

**`TRUNCATE` is forbidden on any table referenced by a foreign key.** `notes` and `tags` are
referenced by `note_tags` and `links`, so truncation would either fail or silently disable
referential checks. The rebuild uses a transactional `DELETE` in dependency order instead.

### 7.1 Steps

1. Stop `serve` and acquire exclusive maintenance ownership under the
   [writer-exclusion design](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes).
   Log `reindex.start` in the application log. **First settle pending intents:**
   run filesystem recovery for every non-`COMPLETED` record (ADR-0003 Amendment 3 §2) so the
   rebuild observes a decided filesystem. Records that remain `QUARANTINED` are excluded from
   the rebuild and keep their evidence; they are never resolved by reindexing.
2. Open one MySQL transaction for the workspace (default isolation `REPEATABLE READ`).
3. **Delete in foreign-key dependency order** — children before parents:

   ```sql
   DELETE FROM note_tags WHERE note_pk IN (SELECT id FROM notes WHERE workspace_id = ?);
   DELETE FROM links     WHERE workspace_id = ?;
   DELETE FROM tags      WHERE workspace_id = ?;
   DELETE FROM notes     WHERE workspace_id = ?;
   DELETE FROM applied_operations WHERE workspace_id = ?;
   ```

   The exact form is a `DELETE … JOIN`/`IN` subquery per table; the order is the requirement.
   `applied_operations` has no inbound foreign key and is deleted last.
4. Walk each registered root through `os.Root`; skip `.git/`, ignored patterns and
   reparse-point entries (§3.6). Journal and trash live outside the root, so they are never
   walked.
5. For each file: validate the relative path, compute `PATH_KEY_BYTES` and `path_key_hash`
   under the workspace profile, parse front matter **read-only**, and insert the note row.
   Files without front matter are indexed with `front_matter = NULL` and
   `frontmatter_note_id = NULL`.
6. Second pass: insert `tags`, `note_tags` and `links`, resolving link targets by
   `path_key_hash`.
7. Verify, inside the same transaction: note count equals files seen; every stored
   `path_key_hash` recomputes from its stored `rel_path`; every `content_hash` matches a
   re-read of the file; unresolved links and duplicate `frontmatter_note_id` values are
   reported. Any failure rolls the whole transaction back, leaving the previous index intact.
8. In the rebuild transaction, upsert the workspace's `path_key_profile` and `path_key_fold_version`
   keys in `app_meta` and increment its `index_generation` while holding writer exclusion.
   `COMMIT` once to publish rows and identity metadata together.
9. Clear completed journal records for the workspace that are already reflected in the new
   index; leave `INTENT`/`FS_APPLIED`/`QUARANTINED` records untouched.
10. Release exclusive maintenance ownership on exit.

### 7.2 Properties

- **No `TRUNCATE`** on `notes`, `tags`, `note_tags`, `links`, `applied_operations`.
- **All internal IDs may be reassigned.** `DELETE` does not reset `AUTO_INCREMENT`, so new
  rows continue above the previous maximum — the values change, and no ordering, identity or
  bookmark meaning may be inferred from them.
- **Rebuilt from canonical Markdown only.** The rebuild reads no index row and no journal
  record as content truth; the journal only supplies pending-state bookkeeping.
- A failure before commit preserves the previous rows, generation, profile, and folding version.
  A failure after commit leaves all four at the new values. Rerunning is safe and idempotent.
- Rebuilding rows writes only the derived store. Pre-rebuild journal recovery can complete a
  previously authorized file operation through its existing recovery checks.
- A per-workspace rebuild (`--workspace`) touches only that workspace's rows.

## 8. Search design (N3)

The [PRD](PRD.md#7-functional-requirements) defines the search contract in FR-6 and FR-28:
keyword matches in filenames, titles, tags, and Markdown bodies, workspace scope and tag
filters, and results with context and a highlighted snippet.

**Confirmed coverage.** A keyword can match the basename (`filename`), display `title`, a
`tags.name` joined through `note_tags`, or `body_text`. Apply readable workspace scope and
the selected tag filters to every branch. Merge by canonical note key and paginate the
combined result. Tag filtering is independent of keyword matching on a tag.

**Selected first implementation for validation.** Use InnoDB `FULLTEXT (title, body_text) WITH PARSER ngram`
for title/body candidates, plus parameterized literal matching for filename and tag name.
The [ngram parser documentation](https://dev.mysql.com/doc/refman/8.4/en/fulltext-search-ngram.html)
describes the token-size and query behavior that the prototype must verify.
For query forms that tokenization omits or incompletely covers, including a single Chinese
character, include a literal title/body branch with the same scope and tag filters even when
`FULLTEXT` finds other rows. Keep this engine for release if it meets the coverage, scope,
snippet, and 10,000-note performance checks in P1-SEARCH-01/02. If it fails, prototype the
derived token table under the same checks. Record the result and exact configuration in
the [Phase 1 search evidence](PLAN-PHASE1.md#3-risk-validation) before freezing the engine.

Step 4A uses a bounded keyset page ordered by workspace ID and canonical path hash. Cursors
bind the normalized query, scope, and workspace generations. Before returning a hit or tag,
the service checks the exact rooted file and verifies that its bytes still match the index.
Project scope resolves `projectId` against the private catalog and its registered workspace
and directory identity. Search applies the exact directory prefix at query time and verifies
each returned file under the workspace root. An unresolved binding receives `E_PROJECT_SCOPE`.

Step 4B checks directory modes under held ancestor handles before querying the index.
The reader checks index scope and publication markers through read-only MySQL snapshots,
so an ongoing reconciliation can finish its transaction while queries use the previous
committed generation. Rebuild sends bounded batches of derived rows through the original
workspace transaction. The note count, disk verification and generation publication still
precede the commit. The [Step 4B evidence](PLAN-PHASE1.md#33-step-4b-search-ui-and-benchmark)
records the latency distribution and search-engine decision.

Select the matching field deterministically and compute a bounded snippet from its indexed
text. Resolve highlighting in the application against original text, mapping any normalized
match boundaries back to complete characters. Return plain text segments with match flags.
No raw HTML highlight is returned. A filename-only or tag-only hit uses that matching field.

Apply [external-change reconciliation](DESIGN-LOCAL-DATA.md#3-index-freshness) to filename,
metadata, and body updates. Search results carry the workspace freshness state when a scan
or retry is pending.

## 9. Migrations (M3)

- `golang-migrate`, embedded via `iofs`, numbered `000001_*.up.sql` and `000001_*.down.sql`.
- **The supported CLI surface is `devknowledge migrate up` and `devknowledge migrate status`.
  There is no `devknowledge migrate down` in the specified CLI**, and no document, test or
  acceptance criterion may invoke it. `migrate down` was previously referenced in
  `PLAN-PHASE0.md` and is removed (see that document's §6 and §7.1).
- `.down.sql` files may still be authored, because golang-migrate's own tooling is the
  documented manual rollback path; the application never executes them. Rolling back requires
  an operator running the upstream tool deliberately, recorded as an incident step.
- `devknowledge migrate up` applies schema changes. `devknowledge migrate status` reads
  migration state. Startup never runs DDL.
  The migration tool manages `schema_migrations`. The Gate B migration creates `app_meta`.
  Stop the serving process before an upgrade and acquire the shared writer lock.
- [ADR-0008 Amendment 2](adr/0008-migrations-and-degraded-startup.md#amendment-2--migration-state-handling-2026-11-28)
  confirms read-only startup with a distinct reason for clean unapplied, clean older, dirty,
  or newer-than-supported schemas. Show `migrate up` only for clean unapplied or older schemas.
  A dirty schema requires inspection and an operator-led forward fix or rebuild of the derived
  store. A newer schema requires a compatible binary. Startup and recovery never force a version.
- Prefer one DDL operation per migration version where practical. When an upgrade can
  partially succeed, document the validation, resume, or forward-fix path. Preserve the
  separate app-data sources before rebuilding the database. Validate clean, dirty, older,
  and newer states in the [Phase 1 verification plan](PLAN-PHASE1.md).
- `AutoMigrate` is forbidden outside tests.
- Every migration documents its rollback procedure in the file header; where no safe
  down-migration exists, the header says so and prescribes restore-from-rebuild instead.
- Cloud migrations, when they exist, live in a separate directory and database.

## 10. Backup and recovery

- Note content: the user's own file backups and Git.
- Index: no backup required; rebuild is the recovery path.
- Registry: a small config file; documented for manual backup.
- Trash: retain recoverable items in v1.0. Purge and automatic expiry are deferred.
- Journal: retained until compaction; see §11.
- `applied_operations`: no backup required; derived (§11.6).

## 11. Journal-derived state and crash recovery (C2)

Pending work is **not** stored in MySQL. It is derived from the durable journal (ADR-0003,
Amendments 2–3).

### 11.1 Location and format

Application data directory, per workspace:

- Windows: `%LocalAppData%\DevKnowledge\<instance>\journal\<workspace_id>.jsonl`
- macOS: `~/Library/Application Support/DevKnowledge/<instance>/journal/`
- Linux: `$XDG_STATE_HOME/devknowledge/<instance>/journal/`

One JSON object per line, CRC32 per line, `fsync` before acknowledgement:

```
{seq, operation_id, op, workspace_id, rel_path | from_rel_path+to_rel_path,
 before_hash, after_hash, path_key, spill, state, ts, crc32}
```

`spill` names the durable after-content spill file for a save (§11.3). `operation_id` is a
ULID and is the idempotency key.

Step 3A stores one bounded CRC-framed JSONL stream per save operation under private app data.
Each transition publishes the entire small stream by replacement. Completed streams and
their spills are retired after `COMPLETED`. A replacement also preserves a private before
spill. If a guarded NTFS replacement is interrupted while the canonical file is absent,
the operation is quarantined and the original may be recovered from the operation-named
workspace sibling and private spill. Replay leaves a changed canonical file untouched.
`FS_APPLIED` replay only checks the filesystem and applies index work. An unconfirmed
path-key profile leaves the save pending until its canonical metadata can be confirmed.

### 11.2 States

`INTENT → FS_APPLIED → INDEX_APPLIED → COMPLETED`

Three additional terminal bookkeeping states live outside that chain:

| State | Meaning |
|---|---|
| `SUPERSEDED` | A newer operation for the same `path_key` exists; this record must never touch the filesystem again |
| `ABANDONED` | Recovery deliberately declined to act (for example the file changed after the intent); the filesystem is untouched |
| `QUARANTINED` | State is ambiguous; the record and its evidence are preserved for manual resolution |

### 11.3 Save: durable after-content before replacement

Order, with the durability requirement at each step:

1. Build the new bytes; compute `after_hash`; hash the current file as `before_hash`. If the file
   does not exist, `before_hash` is recorded as the **all-zero digest sentinel** (`0x00` × 32),
   which SHA-256 cannot produce for real content. The empty-file digest is a different value, so
   "did not exist" and "existed and was empty" stay distinguishable.
2. Journal `INTENT` with both hashes, `path_key` and the spill name; `fsync`.
3. **Write the after-content to `<journal>/spill/<operation_id>.after`; `fsync` the spill
   file.** This is the recoverable copy: the filesystem replacement has not happened yet, so
   recovery has a durable source for the intended content.
4. Replace the target atomically inside the workspace `os.Root`: write a temp file in the same
   directory, flush it, then `Root.Rename` onto the target.
5. Journal `FS_APPLIED`; `fsync`.
6. Apply the index change and the `applied_operations` marker in one transaction (§11.6).
7. Journal `INDEX_APPLIED`, then `COMPLETED`; `fsync`. Delete the spill file.
8. If step 6 fails, the record stays at `FS_APPLIED` and the note is derived as
   `pending_reindex`; no database column exists for that.

### 11.4 Per-operation recovery

Recovery compares **actual disk state** with the recorded hashes. It never trusts a recorded
state alone, because a crash can occur between the state write and the effect it describes.

**Save** — hash the file at `rel_path`:

| Disk state | Interpretation | Action |
|---|---|---|
| `== after_hash` | Replacement happened | Resume at index application (`§11.6`), then `COMPLETED` |
| `== before_hash` | Replacement did not happen | Re-apply from the spill: verify `SHA-256(spill) == after_hash`, re-hash the target immediately before replacing to confirm it is still `before_hash`, then replace and continue |
| `== before_hash`, spill missing or its hash ≠ `after_hash` | Replacement did not happen and the intended content was never durably captured | `ABANDONED`; file untouched; reported. Nothing is ambiguous, so nothing is quarantined |
| Neither hash | Ambiguous (external edit or partial write) | `QUARANTINED`; file untouched; manual resolution |
| File absent, `before_hash` was the all-zero sentinel | Create did not happen | Re-apply from spill, then continue |
| File absent, `before_hash` was a real digest | File vanished after the intent | `QUARANTINED`; never re-create silently |

**Rename** — `from_rel_path` → `to_rel_path`, expected content `source_hash`:

| Source | Target | Interpretation | Action |
|---|---|---|---|
| exists, hash `== source_hash` | absent | Not applied | Re-apply the rename, then index |
| absent | exists, hash `== source_hash` | Applied | Index the new path, then `COMPLETED` |
| exists, hash `== source_hash` | exists, same `path_key` (case-only rename on a case-insensitive profile) | Same file resolvable under both spellings | Treat as applied: update `rel_path` spelling, index, then `COMPLETED` |
| exists | exists, different `path_key` | Both present | `QUARANTINED`; **delete neither** |
| exists | exists, target hash ≠ `source_hash` | Unexpected target | `QUARANTINED`; **never overwrite the target** |
| exists, hash ≠ `source_hash` | any | Source changed after the intent | `QUARANTINED`; never rename |
| absent | absent | Ambiguous | `QUARANTINED` |

**Delete** — source `rel_path` with hash `source_hash`, trash entry `<trash>/<ws>/<ulid>/`:

| Source | Trash object | Interpretation | Action |
|---|---|---|---|
| exists, hash `== source_hash` | absent | Publication never completed | **Do not delete.** Retry the publication from the source (§11.5), or `ABANDONED` if the operation is superseded |
| exists, hash `== source_hash` | manifest valid, payload hash `== source_hash` | Published; unlink did not stick | Apply ADR-0007 Amendment 4 before source removal. Preserve both objects if the operation cannot safely proceed. |
| absent | manifest valid, payload hash `== source_hash` | Fully applied | Finish the index step, then `COMPLETED` |
| exists, hash ≠ `source_hash` | any | File changed after the intent (newer state) | `ABANDONED`; keep the source; never publish or delete |
| exists | manifest missing, corrupt, or payload hash ≠ `source_hash` | Contradictory | `QUARANTINED`; **never delete the source**, never purge |
| absent | absent | Ambiguous | `QUARANTINED`; the index row is retained and the note is reported unavailable |

**General rules**

- **Disk state is authoritative over recorded state.** A record whose state claims more progress
  than the disk supports is regressed to the supported state, reported, and re-processed.
- Filesystem recovery runs first; index replay is a separate phase.
- **Historical operations never overwrite newer filesystem state.** A record whose disk state
  no longer matches its recorded hashes is quarantined or abandoned; it is never re-applied
  over the newer bytes.
- For one `path_key`, records are processed in `seq` order and **only the highest-`seq`
  unfinished record is actionable**; every lower-`seq` unfinished record for the same
  `path_key` becomes `SUPERSEDED` and is forbidden from touching the filesystem.
- Ambiguous records are preserved with their evidence and never auto-resolved.

### 11.5 Interruption handling in the trash publication protocol

The ordered publication protocol and its per-interruption recovery table are normative in
ADR-0007, Amendment 3, and summarized in `ARCHITECTURE.md` §9. The database side only needs the
resulting rule: a delete's index row is removed **only** after the trash object and manifest
are durably published and the source is gone.

The Step 6A recovery record binds rename to the observed source identity and
restore to the identity of its flushed workspace stage. Equal content alone
cannot authorize retiring an entry if an independent writer created the
destination. Rename keeps the indexed note row across key changes and refreshes
its path and metadata. A later filesystem operation can supersede a pending
index mutation. Replay preserves newer disk state and leaves reconciliation to
project the current paths.

### 11.6 Idempotent index application (operation-level exactly-once)

Index changes are applied exactly once per `operation_id`, using the database's own
transaction, never a multi-store transaction:

```sql
BEGIN;
  INSERT INTO applied_operations (operation_id, workspace_id, applied_at)
       VALUES (?, ?, UTC_TIMESTAMP(6));
  -- duplicate-key on operation_id → already applied → ROLLBACK, report no-op
  <index DML for this operation: notes / tags / note_tags / links>
COMMIT;
```

Properties:

- **One transaction covers both the index changes and the applied-operation marker.** A crash
  before `COMMIT` leaves neither; a crash after leaves both.
- **The marker is inserted first.** A failure part-way through the DML rolls the marker back
  with it, so a later retry is a genuine first application, not a silent partial one.
- **Retrying an already-committed operation is a no-op.** The duplicate `operation_id` aborts
  the transaction before any DML runs. The journal record is then simply advanced to
  `COMPLETED`; nothing is re-applied.
- **The table remains rebuildable.** It is derived bookkeeping: a full reindex deletes it
  (§7.1 step 3), and correctness does not depend on it, because every index mutation is an
  upsert keyed by `(workspace_id, path_key_hash)` or by a natural key. Rebuilding it therefore
  requires no backup and no journal rewrite.
- Index DML is written to be idempotent on its own (upsert by identity, `INSERT IGNORE` for
  link and tag joins) so that a cleared `applied_operations` cannot cause duplicate rows.

### 11.7 Damaged journal tail

Read records sequentially and validate, per record: CRC32, JSON syntax, required fields,
`seq` strictly increasing, and `workspace_id` matching the file.

- **Invalid or partial tail** (the common torn-write case): truncate the file at the byte
  offset of the last valid record. Truncation happens at a record boundary only; a record is
  never cut in half. The truncated region is reported.
- **A valid record that fails structural validation, or a `seq` gap**, is not a torn tail. The
  journal is then considered structurally damaged: it is copied aside to
  `<journal>/damaged/<ulid>.jsonl`, recovery stops for that workspace, and a full reindex is
  required. Nothing is truncated.
- **After truncation**, the effects of the discarded suffix are unknowable, so recovery ends
  with a verification sweep: re-hash indexed notes and mark mismatches for reindex. A
  workspace whose sweep is clean continues normally.
- Truncation is bounded by the sweep: any effect of a discarded record is detectable by
  re-hashing, so truncation never hides an applied change.

### 11.8 Damaged or missing checkpoint

The checkpoint (`<workspace_id>.checkpoint`) is an optimization, not a source of truth:
`{version, workspace_id, seq, digest, ts, crc32}`.

- **Invalid or missing** → replay from the **first record in the journal**, not from a full
  reindex. Compaction removes only `COMPLETED`/`SUPERSEDED` prefixes, whose replay is a no-op,
  so replaying the remainder is sufficient and safe.
- **Checkpoint `seq` greater than the highest record present**, or otherwise inconsistent with
  the journal → treat as damaged and replay from the first record.
- **Full reindex is required** only when the journal itself is missing while the index contains
  rows, or when §11.7 structural damage applies. A lost checkpoint alone never forces a
  reindex.

### 11.9 Ambiguous-state preservation

- A `QUARANTINED` record is written with its evidence to
  `<appdata>/DevKnowledge/<instance>/quarantine/<workspace_id>/<operation_id>.json`: the record,
  both observed hashes, the file's current hash, the trash manifest if any, and a timestamp.
- Quarantined records are never rewritten, never compacted, and never resolved automatically.
- They are surfaced in diagnostics and in the reindex/recovery report, and they keep the note
  `pending` in the UI rather than pretending it is consistent.
- Resolution is manual, by the documented procedure in `ARCHITECTURE.md` §10: the operator
  inspects the preserved evidence, decides which side is authoritative, and the record is then
  closed. No command silently decides.

### 11.10 Compaction

- Only `COMPLETED` and `SUPERSEDED` prefixes are compacted, and only after the checkpoint
  covers them.
- `QUARANTINED` and `ABANDONED` records are never removed by compaction.
- Aggressive compaction (journal rewriting, multi-generation segments) is **Deferred** (F-2026-11-25-09).

### 11.11 Database down during recovery

- Complete the filesystem phase, leave records at `FS_APPLIED`, and defer index replay.
- When MySQL returns, replay index steps through §11.6 and advance to `COMPLETED`.
- A note in that window is readable from its file and reported `pending`; search may omit it.

## 12. Local MySQL setup

MySQL 8.4 LTS is the [approved baseline](adr/0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28)
for Gate B and initial v1.0. See the [local setup guide](LOCAL-MYSQL-SETUP.md) for Docker and
Windows-native setup, the DSN, and connection and migration verification.
