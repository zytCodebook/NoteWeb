# DevKnowledge — Workspace Registration and Path Containment (Design)

| Field | Value |
|---|---|
| Document | Design: workspace access |
| Version | 1.6 (P1-A read-only path design) |
| Date | 2026-11-30 |
| Status | Phase 1 design. P1-A registration and reader smoke verified. |

## Decision status vocabulary

- **Confirmed** — approved (ADR-0005, Amendments 1–2). **Proposed** — awaiting approval.
- **Deferred** — direction accepted, not implemented in Phase 0.

Nothing here is implemented in Phase 0. Gate B contains no workspace code, no `os.Root`
wrapper, no registry, and no filesystem endpoints.

This document is normative for two separate validators (absolute root, relative API path), for
the two containment domains, for the identity profile, and for runtime authorization.

## 1. Registration record

Stored in a filesystem configuration file, one record per workspace:

| Field | Meaning |
|---|---|
| `workspace_id` | ULID, stable for the life of the registration |
| `display_name` | User-visible label, defaults to the folder name |
| `root_path` | Resolved absolute path for display and reopening the registered binding. Keep it local. |
| `volume_serial` | Volume identity, detects drive-letter changes |
| `root_file_id` | File ID of the root, detects replacement |
| `path_key_profile` | Last verified identity profile for the volume, `win-ci` \| `posix-ci` \| `posix-cs`. Absent until first confirmed. |
| `path_key_fold_version` | Version of the last verified folding implementation and data for that profile. Absent until first confirmed. |
| `access_mode` | `read_write` or `read_only` |
| `capabilities` | Explicit set: `read`, `index`, `search`, `create`, `edit`, `rename`, `delete`, `restore` |
| `created_at` | UTC timestamp |
| `state` | `active`, `unavailable`, `removed` |

The registry lives on disk because the database is derived (ADR-0002). Losing MySQL must
not lose registrations. Published index identity records the verified profile and fold version in
`app_meta`. The stored pair alone does not establish current conformance.

## 2. Registration flow

Registration validates an **absolute path**. It is the only place in the product that does.

1. User selects a folder through an explicit action.
2. Root validation (§2.1).
3. Resolve the path and verify it is a directory; record volume serial and file ID.
4. Evaluate the identity profile and folding version against the opened volume and applicable
   directory modes. A root with verified containment can be registered for browsing even when
   folding is unconfirmed. Apply the operation gates in §3.2.
5. **No write probe is required.** A failed write probe must not block registration.
   - Optional, non-blocking capability detection may mark the workspace `read_only`.
   - The user may also register a workspace as read-only explicitly.
6. Reject if an existing `active` root is an ancestor or descendant **by file identity**, not by
   string prefix.
7. Reject a root that contains, or is contained by, the application data directory
   (`E_PATH_INVALID`): journal and trash must never live inside a workspace.
8. With healthy runtime and catalog write authorization, persist the record with explicit
   capabilities. Record the profile and fold version together when confirmed. Registration
   itself requires no note path key.
9. Never auto-register a folder, a drive root, a user profile root, or a repository found by
   scanning.

### 2.1 Root validation (absolute input, registration only)

| # | Check | Failure |
|---|---|---|
| 1 | Absolute and drive-qualified (`E:\Notes`), or a UNC share | `E_PATH_INVALID` |
| 2 | No device prefix (`\\?\`, `\\.\`) | `E_PATH_DEVICE` |
| 3 | Resolve once: absolute → final path, replacing a junction or symlink root with its target | `E_WORKSPACE_UNAVAILABLE` |
| 4 | Resolved path exists and is a directory | `E_WORKSPACE_UNAVAILABLE` |
| 5 | Not a drive root, a user-profile root, or the application data directory | `E_PATH_INVALID` |
| 6 | Not overlapping an active root (file identity, not prefix) | `E_WORKSPACE_OVERLAP` |
| 7 | Open as `*os.Root`; keep the handle; discard the string for containment purposes | `E_IO` |

### Read-only workspaces (F-2026-11-25-07)

| Allowed | Rejected |
|---|---|
| Register, list, read. Index and search when the path-key and runtime gates allow them. | Create, edit, rename, delete, restore |

A read-only workspace is a first-class registration, not an error state. Mutation attempts
return `E_WORKSPACE_READ_ONLY`. Indexing never requires write access to the workspace.

A UNC or network root is registered `read_only` regardless of the user's choice, because the
durability of a destructive operation cannot be verified there (ADR-0007 §4).

## 3. API-path validation (relative input, every request)

**Lexical validation happens before any Win32 path-resolution API.** The API accepts only
workspace-relative paths. An absolute path is a rejection, never a normalisation step.

1. Reject empty paths and paths containing NUL or control characters.
2. Reject absolute paths: drive letters (`C:`), leading `/` or `\`, UNC (`\\server`), device
   prefixes (`\\?\`, `\\.\`).
3. Split on `/`. A `\` is rejected rather than treated as a separator; empty segments, `.` and
   `..` are rejected.
4. Reject any segment containing `:` (alternate data streams).
5. Reject reserved device names, with or without extension: `CON`, `PRN`, `AUX`, `NUL`,
   `COM1`–`COM9`, `LPT1`–`LPT9`.
6. Reject segments ending in a dot or a space.
7. Reject segments longer than 255 bytes and relative paths longer than the configured limit
   (1024 bytes).

An omitted tree directory selects the registered root. Authorize the workspace and any project
scope, then verify that the registered location and the held `os.Root` identify the recorded
volume and root file ID. Reject an unavailable or replaced root. Make containment decisions from
the verified rooted handles. For each segment, enforce the platform boundary and
attribute checks before opening it. Check directory-enumeration metadata as well as `Lstat` for
offline or recall attributes. Apply the same checks when the tag is unavailable. Reject an
absolute symbolic-link target, escaping junction or unresolvable reparse target with
`E_PATH_OUTSIDE_ROOT`. Refuse a junction or relative link with a separately verified in-root
target with `E_PATH_REPARSE`. Read targets from no-follow metadata and verify the candidate
by exact names from the root. Apply the Linux mount-boundary rule before opening.
[Local filesystem design](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes)

### 3.1 Directory tree and Markdown reads

1. Enumerate the current directory through the verified root or a verified child directory handle.
   Match each requested segment exactly to an enumerated entry. Use that entry's spelling in the
   rooted open and in the returned relative path. If there is no exact entry, return `E_NOT_FOUND`
   without trying other spellings, 8.3 expansion, case folding, or Unicode normalization. A
   literal `~` is permitted when it occurs in the actual enumerated name.
2. Capture the selected child's identity and type from the enumerated entry or a rooted metadata
   handle before opening its data. Compare them with the opened handle. Require a directory at
   every intermediate segment and a regular Markdown file for a document read. Verify the
   boundary and identity of each opened child before descending, listing, or reading data. If an
   entry disappears, return `E_NOT_FOUND`. If its identity changes before open, fail the request
   and require fresh enumeration. Skip inaccessible or disallowed children in tree results.
3. Resolve an authored relative Markdown link against the containing note's directory in the same
   workspace. Decode its URL path once and reject encoded separators, absolute or device targets,
   and any parent step that leaves the workspace or active project scope. Resolve valid dot
   segments before applying the API path rules, then use the same enumeration and identity
   checks as a tree selection. Keep heading fragments separate from filesystem paths. An anchor
   within the current document requires no filesystem request.

The tree and reader require only the verified filesystem path and do not need to compute
`path_key_hash`, query an index or read MySQL. A request alone grants no filesystem access.
The two spellings in each pair from the Windows prototype remain independently readable.
[Prototype evidence](../review-evidence/2026-11-30-p1a-probes/REPORT.md#bmp-扩展回放与读取原型)

The first reader implementation accepts local NTFS on Windows and rooted Linux reads through
`openat2`. It declines unsupported Windows volumes and Markdown files with multiple hard links.
The document response supports UTF-8 `.md` and `.markdown` files of up to 2 MiB.

### 3.2 Canonical path keys and degraded operation

For the P1-FS-02 path projection, the catalog accepts records without key metadata. A successful
rebuild records `pathKeyProfile`, `pathKeyFoldVersion` and `pathKeyGeneration` together. The
workspace list reports `pathKeyReason` as `path_key_fold_unconfirmed`, `path_key_profile_mismatch`
or `path_key_index_unavailable`. Exact-name reads and reading positions retain their existing fields.

Linux enables `posix-cs` for verified ext-family directories when every traversed directory
reports the casefold flag clear. A failed mode probe keeps keyed operations disabled.
Windows confirms local NTFS from the registered directory handle and requires
`FILE_CASE_SENSITIVE_INFORMATION == 0` for the root and all reachable directories
inside the workspace boundary. It first reads the handle-bound volume's complete
`$UpCase` table and compares it byte for byte against `RtlUpcaseUnicodeChar`.
Only an open-time permission denial under a confirmed non-elevated token permits
using the system table. The fold versions `ntfs-upcase-sha256-<sha256>` and
`ntfs-rtlupcase-sha256-<sha256>` distinguish their sources, and a source change
requires a rebuild. Other failures keep the workspace unconfirmed.

The full index scan rejects duplicate keys. For the system profile, a
database collision check between different exact spellings requires matching
volume serial and file ID or an app-journaled rename with the same verified
identity. If neither can be proven, the operation returns `E_PATH_KEY_COLLISION`.
Exact-path access and mutation guards still check the filesystem directly.
[Windows confirmation ADR](adr/0002-filesystem-authority.md#amendment-4--non-elevated-windows-ntfs-confirmation)

Use the authenticated workspace API `GET /api/workspaces/{id}/path-index?relativePath=…` to get
the verified key of an indexed exact path. `PUT` on that endpoint refreshes an eligible existing
path in the verified projection. `POST /api/workspaces/{id}/path-index/rebuild` reconfirms the
workspace and publishes a replacement generation. A keyed recent reading request verifies
the current generation, the original exact path and the key before updating its position.

- For a key-dependent operation, verify the current profile and `FOLD_VERSION` for the volume
  and applicable directory modes. Compute `path_key_hash` from the canonical bytes of the
  validated relative path. Use the enumerated spelling for an existing entry. An operation using
  a verified profile's equality rule must still resolve to an enumerated name and pass handle
  identity checks. Where a guarded lookup identifies an 8.3 alias, reject it with
  `E_PATH_SHORTNAME`. Limit `GetLongPathNameW` to display of existing paths.
- If equivalence cannot be confirmed, conformance fails, or the active, recorded or indexed
  identity versions disagree, stop using the affected index for search, tags and other keyed
  lookups. Pause updates, publication, canonical workspace mutations and dependent persistent
  state writes, including keyed drafts or reading positions. Preserve original relative paths,
  existing drafts and recovery records. Safe tree and Markdown reads continue under §3.1.
- Reconfirm the folding implementation before resuming keyed operations. Reconcile existing
  references from validated original paths. Rebuild and publish the profile, fold version,
  index rows and generation together before using the affected index again.
- MySQL or migration degradation separately blocks persistent product writes, including new
  registrations, and mutating journal replay. The local catalog and §3.1 continue to serve
  existing readable workspaces. Report the applicable runtime or workspace reason.
  [Versioned folding ADR](adr/0002-filesystem-authority.md#amendment-3--versioned-path-folding)
  · [Local data design](DESIGN-LOCAL-DATA.md#1-application-data)

### 3.3 Two domains

The workspace root and the application-data root are separate containment domains. A relative
path validated against one is never passed to the other. The only cross-root operation is the
audited move in ADR-0007 §3.2, whose endpoints are built from `Root.Name()` plus validated
segments and re-resolved through their own roots first. String-prefix containment is forbidden
(ADR-0005 Amendment 2 §4).

## 4. Error taxonomy

| Code | Condition | HTTP |
|---|---|---|
| `E_PATH_INVALID` | Empty, malformed, absolute or drive-qualified, control character, empty segment, `.`/`..`, over-long | 400 |
| `E_PATH_DEVICE` | Device prefix or UNC path in an API path | 400 |
| `E_PATH_ADS` | Alternate data stream | 400 |
| `E_PATH_RESERVED` | Reserved device name | 400 |
| `E_PATH_TRAILING` | Segment ends in dot or space | 400 |
| `E_PATH_OUTSIDE_ROOT` | Resolution escapes the registered root | 400 |
| `E_PATH_REPARSE` | Reparse point inside the workspace with an in-root target | 400 |
| `E_PATH_SHORTNAME` | Path resolves only through an 8.3 alias | 400 |
| `E_PATH_CHANGED` | Entry identity differs between validation and open | 409 |
| `E_DOCUMENT_UNSUPPORTED` | Markdown exceeds the reader limit or is not UTF-8 | 422 |
| `E_CATALOG_UNAVAILABLE` | Catalog is invalid or its format is unsupported | 409 |
| `E_PATH_KEY_COLLISION` | Canonical path bytes differ for an existing `path_key_hash` | 409 |
| `E_WORKSPACE_UNKNOWN` | Workspace ID not registered | 404 |
| `E_WORKSPACE_UNAVAILABLE` | Root missing or replaced | 409 |
| `E_WORKSPACE_OVERLAP` | Nested or duplicate registration | 409 |
| `E_WORKSPACE_READ_ONLY` | Mutation on a read-only workspace, or recovery paused by revocation | 403 |
| `E_OS_ACCESS_DENIED` | The operating system refused the operation | 403 |
| `E_DURABILITY_UNVERIFIED` | A destructive step could not be made durable | 500 |
| `E_NOT_FOUND` | Valid path, no such file | 404 |
| `E_IO` | Filesystem error after validation | 500 |

Errors never echo an absolute path; they return the workspace ID and the relative path.
Runtime errors such as `E_DB_UNAVAILABLE` and editor conflict codes are defined in
the [workbench API contract](DESIGN-WORKBENCH.md#4-local-api-conventions).

## 5. Test matrix (Phase 1 acceptance)

| # | Attempt | Expected |
|---|---|---|
| 1 | `../secret.txt` | `E_PATH_INVALID` |
| 2 | `sub/../../secret.txt` | `E_PATH_INVALID` |
| 3 | `C:\Windows\x` | `E_PATH_INVALID` |
| 4 | `/etc/passwd` | `E_PATH_INVALID` |
| 5 | `\\server\share\x` | `E_PATH_DEVICE` |
| 6 | `\\?\C:\x` | `E_PATH_DEVICE` |
| 7 | `file.txt:stream` | `E_PATH_ADS` |
| 8 | `CON`, `NUL.md`, `COM1.txt` | `E_PATH_RESERVED` |
| 9 | `name.` | `E_PATH_TRAILING` |
| 10 | `name ` (trailing space) | `E_PATH_TRAILING` |
| 11 | `a//b` (empty segment) | `E_PATH_INVALID` |
| 12 | `a\x00b` | `E_PATH_INVALID` |
| 13 | Symlink inside root → outside | `E_PATH_OUTSIDE_ROOT` |
| 14 | Junction inside root → outside | `E_PATH_OUTSIDE_ROOT` |
| 15 | Junction inside root → inside | `E_PATH_REPARSE` |
| 16 | Uppercase/lowercase variant of an existing path under a verified `win-ci`/`posix-ci` profile | A key-dependent lookup resolves to the same `path_key_hash` and a single row. Tree and reader require the enumerated spelling. |
| 17 | Same variant on a `posix-cs` volume | Two distinct notes |
| 18 | 8.3 alias of an **existing** in-root file | Exact reader returns `E_NOT_FOUND`. A keyed lookup that identifies the alias returns `E_PATH_SHORTNAME`. |
| 19 | 8.3-looking name of a **nonexistent** file | Not expanded; `E_NOT_FOUND` |
| 20 | Register `C:\notes` then `C:\notes\sub` | `E_WORKSPACE_OVERLAP` |
| 21 | Register the same folder twice by a different spelling | `E_WORKSPACE_OVERLAP` |
| 22 | Register a root containing the application data directory | `E_PATH_INVALID` |
| 23 | Read-only workspace: create/edit/rename/delete/restore | `E_WORKSPACE_READ_ONLY` |
| 24 | Read-only workspace: read/index/search | Reading succeeds on an accessible root. Indexing and search require the §3.2 gates. |
| 25 | Root deleted, then read | `E_WORKSPACE_UNAVAILABLE` |
| 26 | Root replaced by a different folder | `E_WORKSPACE_UNAVAILABLE` |
| 27 | Two files whose canonical bytes collide by profile drift | `E_PATH_KEY_COLLISION`, no merge |
| 28 | Backslash separator `a\b` | `E_PATH_INVALID` |
| 29 | Delete on a volume whose flush fails | `E_DURABILITY_UNVERIFIED`, source retained |
| 30 | Mutation denied by OS ACL, capability present | `E_OS_ACCESS_DENIED`, no retry |
| 31 | Open each of the distinct NTFS names from the Windows fold prototype with folding unconfirmed | Tree returns each exact name. Each document read returns its own content. No path key or index is used. |
| 32 | Follow an in-scope relative Markdown link and a link to a sibling of the workspace | The in-scope link opens through §3.1. The escaping link is blocked before target I/O. |
| 33 | Replace a directory or Markdown entry between enumeration and open | A changed identity cannot be listed or read using the stale validation. |
| 34 | Fold unavailable, directory mode unverified, or index fold version mismatched | Affected keyed lookups and writes pause. Verified tree and Markdown reads continue. Original paths and drafts remain available for recovery. |
| 35 | Disconnect MySQL after registering a workspace | Tree and Markdown still read from the registered root. A new registration receives `E_DB_UNAVAILABLE`. |

Tests 5, 6, 8, 9, 10, 13–15, 18, 20–22 and 30 run on Windows; 17 on Linux; 16 on both.
Rows 31–34 extend P1-FS-01/02. Row 35 feeds the degraded-read acceptance in P1-A.

## 6. Cloud binding (deferred; ADR-0011 accepted, ADR-0013 `Proposed`)

- A workspace ID may be associated with authorized devices.
- The cloud stores `(workspace_id, device_id, permissions)`; it does not store `root_path`.
- Enabling remote access or synchronization is per workspace, with recorded consent.
- No automatic registration of local directories, and no bulk upload.
- A user authenticating to the cloud gains no filesystem access without a live, authorized
  connector.

## 7. Connector operation scope (deferred)

Operations are expressed as `(workspace_id, relative_path, verb, expected_hash)`:

1. Authenticate the cloud session and the device token.
2. Check the operation is within the granted scope and the workspace's **current** capabilities.
3. Resolve the path through `os.Root` and repeat the containment checks locally.
4. Apply the operation, journal it, and return the resulting hash.
5. Log the operation without absolute paths.

A connector operation is subject to exactly the same §9 authorization gate as a local one; it
has no privileged path.

## 8. Responsibilities in Phase 1 (F-2026-11-25-02)

There is no storage abstraction in Phase 1:

| Component | Responsibility |
|---|---|
| `service` | Orchestrates registration, note operations, indexing, trash, authorization |
| `journal` Manager | Operation lifecycle, durable states, recovery, checkpointing |
| `fsroot` | Validates and performs local filesystem I/O through `os.Root`; owns the audited cross-root move |
| `pathkey` | Canonical identity bytes and hashes |
| `indexstore` | MySQL index reads and writes, applied-operation idempotency |

`WorkspaceStorage` remains a **Proposed** future port (ADR-0014) and is not used here.
Journal orchestration never moves into `fsroot`.

## 9. Runtime authorization for filesystem mutations (M4)

Capability is evaluated **at operation time**, not at startup and not at registration.

| Operation | Required capability | Requires workspace write access | Allowed on a read-only workspace |
|---|---|---|---|
| Register / list / open | `read` | No | Yes |
| Index a workspace | `index` | No | Yes |
| Search | `search` | No | Yes |
| Read a note | `read` | No | Yes |
| Save (create or edit) | `create` / `edit` | Yes | No |
| Rename | `rename` | Yes | No |
| Delete (trash publication) | `delete` | Yes | No |
| Restore from trash | `restore` | Yes | No |
| Purge trash (future) | `delete` | Yes | No — purge destroys the last recoverable copy. The initial release keeps recoverable entries. |
| Journal append, spill write, manifest write | none | No — app data only | Yes |
| Index write, applied marker | none | No | Yes |

Rules:

1. **Check current capabilities.** The service re-reads the workspace record for every mutating
   request. A startup-time snapshot is never used to authorize a mutation.
2. **Respect the OS.** The capability check is necessary but not sufficient. If the OS denies
   the call, the result is `E_OS_ACCESS_DENIED`; the application does not retry with different
   flags, does not attempt an alternate path, and does not treat the capability as overriding
   the ACL.
3. **Restore requires write authorization.** A restore writes into the workspace, so it is
   gated like a save and additionally checks that the destination does not exist.
4. **Index reads never require workspace write authorization.** Index and search still require
   the §3.2 gates. Readable read-only roots, including supported UNC roots, follow §3.1.
5. **Read-only with pending journal operations.** If a workspace becomes read-only while
   `INTENT`/`FS_APPLIED` records exist:
   - recovery advances eligible steps that do not mutate the workspace when the §3.2 and runtime
     gates allow them, including index replay, state bookkeeping, spill cleanup and reporting;
   - recovery stops before any step that would mutate or delete a workspace file, and reports
     `E_WORKSPACE_READ_ONLY` with the pending operation ids;
   - the record stays in its durable state; nothing is discarded;
   - when write capability returns, recovery resumes at the paused step.
6. **Recovery never escalates.** It does not flip `access_mode`, does not ignore the capability,
   does not delete the file "to finish the operation", and does not reset the journal. A paused
   recovery is a visible, resumable state.
7. **No silent force.** A queued delete that is paused by revocation keeps the source and its
   trash entry; resolving it requires the user to restore write access or explicitly discard the
   operation.

### Trash durability in this design

The registration, containment and capability rules above are what make ADR-0007's publication
protocol enforceable: the trash entry is written through the application-data root (never gated
by workspace capability), while the source unlink is the gated step. If write capability is
revoked between publication and unlink, the entry exists and the source remains — a recoverable
state, not a lost file.

## 10. Verification and deferrals

- Verify schema, permissions and atomic publication for the versioned `catalog.json` in P1-APP-01.
- Network roots can register as read-only when volume identity and containment are verifiable.
  Otherwise report the root unavailable. Validate this and configured long-path limits in P1-FS-01.
- Indexed support for mixed per-directory case modes, trash purge and automatic expiry are deferred
  beyond v1.0. Exact-name reads still follow §3.1, and keyed operations require verified directory
  modes under §3.2.
