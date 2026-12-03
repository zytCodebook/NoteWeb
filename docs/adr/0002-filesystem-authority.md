# ADR-0002: Filesystem Is the Source of Truth

- Status: Amendments 1–3 accepted on 2026-11-28. Amendment 4 formally accepted by the Owner on 2026-12-02. [Owner approval](../../review-evidence/2026-12-02-p1-release/approval.json)
- Date: 2026-11-24
- Decisions: D1, D2 (and the cloud-replica clause of D11-B); scope decisions S7, S11, S12

## Context

Users keep notes as plain files they already trust. If the database owns content, an outage
or a lost database destroys work, external edits become invisible, and the tool becomes
another silo. "Local-first" must mean the filesystem is authoritative.

## Decision

1. **Markdown files are canonical.** Body, title, tags, aliases, and any declared note ID
   live in the file or its YAML front matter. Front matter is optional; note identity is
   path-based (see Amendment 1, refined by Amendment 2).
2. **MySQL is a derived index.** Every table can be truncated and rebuilt by `reindex`.
3. **Workspace registration lives in filesystem configuration**, not in a table, so a lost
   database never loses registrations.
4. **A cloud replica is derived.** If the cloud and the local device disagree about content,
   the local device wins and the replica is regenerated. Incoming content is never silently
   discarded; conflicting versions are preserved per ADR-0012.
5. No feature may introduce a fact that exists only in MySQL. Anything that needs one
   requires a new ADR.

## Consequences

- `reindex` is a first-class command and a recovery path.
- External edits are detected by content hash and mtime, then re-indexed.
- Front matter is a stable public contract; changing its schema requires migration of files.
- Search freshness depends on reindexing; acceptable for a local tool.
- When MySQL is unavailable, reads continue from files and the UI degrades (D2).

## Alternatives rejected

- Database as source of truth: breaks local-first and Git ownership.
- Split authority (content on disk, tags only in DB): drift and unrecoverable metadata.
- Dual-write with last-writer-wins: silent data loss.

## Related

ADR-0003, ADR-0011, ADR-0012; `docs/DATABASE.md`.

## Amendment 1 — 2026-11-25

Approved by the project owner. Clarifies note identity so that arbitrary Markdown files
remain indexable.

- **File identity is `(workspace_id, rel_path)`.** The database adds an internal surrogate
  primary key (`notes.id`); no file-provided value is ever a primary key.
- **`frontmatter_note_id` is optional and non-unique.** It is stored when present, for future
  cross-device correlation, and never required.
- **Front matter is optional.** A plain `.md` file indexes with null front matter.
- **Indexing never writes to user files**: no front-matter injection, no normalization, no
  mtime change.
- Identity across rename, copy and duplicate follows the rules in `docs/DATABASE.md` §3.
- The rest of this ADR is unchanged: files stay canonical and MySQL stays disposable.

## Amendment 2 — 2026-11-25

Approved by the project owner. Replaces path **string** identity with a hashed canonical path
identity, and states that internal database IDs are not permanent document identities
(review findings C1 and M1).

### Why the original file-identity clause was insufficient

`(workspace_id, rel_path)` describes a location but does not define when two paths *are* the
same location. That decision was implicitly delegated to the MySQL collation
(`utf8mb4_0900_ai_ci`), which is case-insensitive and accent-insensitive, applies Unicode
collation weights unrelated to any filesystem, and therefore merges `cafe.md` with `café.md`
and `A.md` with `a.md` even on a byte-exact Linux volume. A database collation must never
decide filesystem identity.

### Decision

1. **`rel_path` remains the stored original relative path.** It is for display, diagnostics and
   filesystem access. It is not an identity, and it is declared `utf8mb4_bin` so that no
   collation-based equality is silently available.
2. **`path_key_hash` `BINARY(32)` is the identity.** It is `SHA-256` over a documented
   canonical path representation: `MAGIC`, a profile id, and NUL-terminated folded segments,
   in order, with the workspace root excluded. The byte-level definition is normative in
   `docs/DATABASE.md` §3.2.
3. **`UNIQUE (workspace_id, path_key_hash)`.** The old `UNIQUE (workspace_id, rel_path)` is
   dropped; `rel_path` is not unique.
4. **Case, Unicode and profile.** Identity folding is chosen per volume from a recorded
   `path_key_profile`: `win-ci` (case-insensitive, **no** normalization, because NTFS is not
   normalization-insensitive), `posix-ci` (NFC plus simple lowercase, for APFS/HFS+ and
   case-insensitive mounts), `posix-cs` (exact bytes, for ext4/XFS/btrfs). Only simple 1:1 case
   mapping is used; full case folding is forbidden because it expands (`ß` → `ss`) and no
   filesystem does.
5. **Collisions are detected and preserved.** On a unique-key conflict the index recomputes the
   canonical bytes from the existing row's `rel_path` and compares bytes, not hashes. Equal
   bytes mean the same location (upsert by `id`). Different bytes mean a genuine hash collision
   or a profile change: the row is rejected with `E_PATH_KEY_COLLISION`, nothing is merged, and
   a diagnostic records both paths. Profile drift fails closed and requires a reindex.
6. **8.3 short names are not identity.** Indexing records the enumerated long name. A request
   that the OS resolves only through an 8.3 alias is rejected (`E_PATH_SHORTNAME`) rather than
   creating a second row for one file. `GetLongPathNameW` is never used for a non-existent
   target.
7. **Reparse points inside a workspace are rejected** (`E_PATH_REPARSE`), and reparse targets
   that escape the root are `E_PATH_OUTSIDE_ROOT`. A file reachable by two names would have two
   identities. The registered root may itself be a junction; it is resolved once and identified
   by volume serial and file ID.
8. **`frontmatter_note_id` stays nullable and non-unique.** Unchanged from Amendment 1.
9. **Internal `notes.id` is not a permanent document identity.** It is a database-local
   surrogate, never written to files, never exported, never accepted from a client as an
   identity claim, and **reassigned by a full reindex**, which deletes and reinserts rows.
   Clients detect this through `app_meta.index_generation:<workspace_id>`.
10. **Rebuild uses transactional `DELETE` in foreign-key dependency order, never `TRUNCATE`.**
    `notes` and `tags` are foreign-key parents; truncation would fail or silently disable
    referential checks. The order is `note_tags → links → tags → notes → applied_operations`.
11. **External rename association is best effort and is not identity.** When exactly one row
    vanishes and exactly one new row shares its content hash — or when a declared
    `frontmatter_note_id` matches exactly one vanished row — derived tags and links may be
    carried forward. Ambiguity means no association. Two files are never merged, and content is
    never rewritten.

### Consequences

- Indexing and search are correct on case-sensitive and case-insensitive volumes without a
  second code path: the profile, not the platform branch, carries the difference.
- A case-only rename on a case-insensitive volume preserves the row and updates the spelling.
- A profile change, or a lost `app_meta` profile row, makes the index unusable until reindexed;
  this is intended and fails closed.
- Two files that differ only in Unicode normalization coexist on Windows and index as two
  notes; on macOS they are one file and one note, matching the platform.
- No migration path preserves `notes.id` across a reindex, and no design may assume one.

### Related review findings

C1 (path identity), M1 (identity and rebuild alignment). Byte-level details:
`docs/DATABASE.md` §3, §6, §7. Enforcement: `docs/DESIGN-WORKSPACE-ACCESS.md` §3.

## Amendment 3 — Versioned path folding

**Accepted on 2026-11-28.** The initial v1.0 `dk.pathkey.v2` encoding includes a NUL-delimited `FOLD_VERSION`
between `PROFILE_ID` and the folded segments. The version identifies the exact fold and
normalization implementation and its data. Record it in the local registry and alongside the
index profile. Disagreement or a failed supported-volume conformance check blocks use of the
old index. Rebuild and publish profile, folding version, rows and generation together after
selecting and validating the implementation. Preserve the original path and drafts while
reconciling any version-dependent references. This supersedes the pre-implementation v1 encoding.
Select the exact folding implementation using P1-FS-02 on supported volumes. A profile without
conformance evidence remains unavailable for index publication and canonical mutations.

## Amendment 4 — Non-elevated Windows NTFS confirmation

On 2026-12-02 (Asia/Shanghai) the Owner formally accepted this policy
for the Phase 1 release, including FileID verification and collision rejection.
[Owner approval](../../review-evidence/2026-12-02-p1-release/approval.json)

Verify the registered root identity and confirm a local NTFS volume from the
directory handle. Reject remote or unidentified drives and require
`FILE_CASE_SENSITIVE_INFORMATION == 0` for the root and every reachable
directory within the workspace boundary. Continue to reject unsafe entries
under the existing traversal rules.

First attempt to open the handle-bound volume's `$UpCase`. Read exactly
65,536 little-endian UTF-16 entries (131,072 bytes) and compare every byte
with the system mapping from `ntdll.dll!RtlUpcaseUnicodeChar`. A match uses
`ntfs-upcase-sha256-<sha256>`. Only an open-time permission denial
(`ERROR_ACCESS_DENIED` or an error matching `fs.ErrPermission`) in a confirmed
non-elevated process permits the system table. It uses
`ntfs-rtlupcase-sha256-<sha256>`. A failed token check, unsupported volume
or directory mode, any other open error, a failed read, or a mismatch fails
closed.

A source change is version drift even if the table bytes agree. Rebuild the
projection before reusing derived keys. A complete scan rejects duplicate
keys before publication and rechecks the file identities before committing
a rebuilt generation. With the system table, equal folded bytes at different
spellings also require proof of the same volume serial and file ID inside
the database projection transaction. An app-journaled rename may prove the
source identity at the destination after the exact old spelling disappears.
Without that proof, return `E_PATH_KEY_COLLISION` and preserve both files
and the prior projection. Resolve ambiguity before rebuilding. The fold
provides no authority to open, overwrite, or delete a workspace file.
