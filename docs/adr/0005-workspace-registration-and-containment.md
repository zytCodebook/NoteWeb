# ADR-0005: Workspace Registration and Path Containment

- Status: Accepted (amendments 1–2, 2026-11-25)
- Date: 2026-11-24
- Decisions: D5 (A+), D6; refinements R4, R10; scope decisions S17, S18 · Implementation deferred to the initial v1.0 phase

## Context

The application reads and writes user files directly. A single traversal bug is a
catastrophic local vulnerability. Windows path semantics (case-insensitivity, symlinks,
junctions, 8.3 aliases, UNC and device prefixes, alternate data streams) make naive prefix
checks unsound. Registration also determines what "registered workspace" means for a future
cloud service.

## Decision

> **Amended 2026-11-25 — see Amendment 1.** Lexical validation now precedes Win32 path
> resolution; absolute `GetFullPathNameW` results are never passed to `os.Root`. Read-only
> workspace capability is added.

### Registration (local)

- Explicit user action; no scanning or auto-registration.
- Store `workspace_id` (ULID), display name, canonical root, volume serial, root file ID,
  creation time, and state in filesystem configuration (ADR-0002).
- Reject nested or duplicate roots by file identity, not string prefix.
- Never register a drive root, user profile root, or a folder the user did not select.

### Containment

- All access goes through `os.Root` anchored at the registered root. *(The version floor in
  this clause is superseded by Amendment 2: the minimum is Go 1.25, not 1.24.)*
- Canonicalize before opening: `GetFullPathNameW`, expand 8.3 with `GetLongPathNameW`.
- After opening, compare volume serial and file ID; the opened handle is authoritative.
- Reject device prefixes, UNC paths, alternate data streams, and any resolution outside the
  root, including symlinks, junctions, and case variants.
- Client-supplied absolute paths are never accepted.

### Cloud binding (deferred)

- Bind workspace IDs to authorized devices; store no local absolute paths in the cloud.
- Enable remote access or sync per workspace with recorded consent.
- A cloud user gains no filesystem access without a live authorized connector.

## Consequences

- `fsroot` becomes the only package allowed to construct workspace paths; reviews enforce it.
- A documented escape-test matrix is an acceptance condition, not optional coverage.
- TOCTOU is reduced but not eliminated; the post-open handle check is the decision point.
- Cross-platform behavior differs; Windows is the primary tested platform.

## Alternatives rejected

- String prefix comparison: defeated by junctions, symlinks, case, and 8.3 names.
- Accepting client absolute paths: discards containment entirely.
- OS-level sandbox per workspace: disproportionate in Phase 0/v1.0; possible later.

## Related

ADR-0004, ADR-0014; `docs/DESIGN-WORKSPACE-ACCESS.md`.

## Amendment 1 — 2026-11-25

Approved by the project owner. Replaces the validation order and adds read-only workspaces.

### Validation order

1. **Lexical validation first**, before any Win32 call: reject absolute paths, drive letters,
   UNC, `\\?\` and `\\.\` prefixes, ADS (`:` in a segment), reserved device names (`CON`,
   `NUL`, `COM1`…), trailing dots or spaces, empty segments, `.`/`..`, control characters,
   and over-long segments.
2. Paths reaching the filesystem are **workspace-relative** and are joined **inside
   `os.Root`**; absolute results from `GetFullPathNameW` are never passed to it.
3. Containment is enforced by `os.Root` resolution — never by string-prefix comparison.
   Symlink and junction escapes fail at open.
4. 8.3 expansion is not a validation step. `GetLongPathNameW` may be used only for display or
   for existing paths, never for a name that may not exist.
5. Overlap and replacement checks compare volume serial and file ID, not strings.

### Read-only workspaces

- A workspace records `access_mode` and explicit `capabilities`.
- Read-only workspaces may be registered, listed, indexed, searched and read.
- Create, edit, rename and delete are rejected with `E_WORKSPACE_READ_ONLY`.
- Registration never requires a successful write probe.

### Consequences

- `DESIGN-WORKSPACE-ACCESS.md` §3 and §5 are the normative sequence and test matrix.
- Prefix-based checks are forbidden; a review finding if found.

## Amendment 2 — 2026-11-25

Approved by the project owner. Separates absolute-root validation from relative-path
validation, fixes the Go baseline, and defines the two-root model and the Windows semantics
that the design depends on (review finding M2).

### 1. Two validators, never one

| Validator | Input | Runs | Rules |
|---|---|---|---|
| **Root validator** (registration only) | one absolute filesystem path chosen by the user | when a workspace is registered, re-registered, or re-opened | §1.1 |
| **API-path validator** (every request) | one workspace-relative path from a client | every filesystem operation | Amendment 1 §1, `DESIGN-WORKSPACE-ACCESS.md` §3 |

They are separate functions with separate tests. The API-path validator never sees an absolute
path, and the root validator never sees client input. Passing an absolute path to the API-path
validator is a rejection (`E_PATH_INVALID`), not a normalisation step.

#### 1.1 Absolute workspace-root validation

1. The value must be absolute (`E:\Notes`, or a UNC share — see §4). Drive-relative
   (`C:Notes`), rooted-without-drive (`\Notes`), and relative paths are rejected.
2. Device prefixes (`\\?\`, `\\.\`) are rejected; the path is not a device namespace handle.
3. Resolve once: `filepath.Abs` then `filepath.EvalSymlinks`-equivalent resolution through the
   OS, so a junction root is replaced by its target.
4. The resolved path must exist and be a directory (`E_WORKSPACE_UNAVAILABLE` otherwise).
5. Record the resolved path for display, **plus** volume serial and root file ID. Identity
   checks use the file ID pair, never the string.
6. Reject a drive root, a user-profile root, and a folder that overlaps an existing active root
   by **file identity** — same volume serial and same file ID, or an ancestor/descendant
   determined by walking file IDs, never by string prefix.
7. Open the directory as an `*os.Root` and keep the handle; the resolved string is never used
   for a later containment decision.

### 2. Go baseline: minimum 1.25

The previous floor (Go 1.24) was wrong: several methods this design requires did not exist
until 1.25. The required surface, verified against the toolchain's own API manifest:

| `os.Root` API | First release | Required by |
|---|---|---|
| `os.OpenRoot`, `(*Root) Open`, `Create`, `OpenFile`, `Stat`, `Lstat`, `Mkdir`, `Remove`, `OpenRoot`, `Name`, `Close`, `FS` | Go 1.24 | opening, reading, writing, stat, enumeration |
| `(*Root) Rename` | **Go 1.25** | atomic replace and same-volume trash move |
| `(*Root) MkdirAll` | **Go 1.25** | trash entry and journal spill directories |
| `(*Root) RemoveAll` | **Go 1.25** | purging an emptied trash entry |
| `(*Root) ReadFile`, `WriteFile`, `Readlink`, `Link`, `Symlink`, `Chmod`, `Chown`, `Chtimes`, `Lchown` | Go 1.25 | manifest read/write, reparse-point inspection |

- **Minimum supported version: Go 1.25.** `go.mod` declares `go 1.25`; the build fails on
  anything older rather than silently missing `Root.Rename`.
- Verification evidence, recorded at Gate B task B1: `go doc os.Root` must list every method in
  the right-hand column, and a compile-time assertion file must reference each one. The
  required set was checked during this documentation pass against `$GOROOT/api/go1.24.txt` and
  `$GOROOT/api/go1.25.txt` of Go 1.26.6; B1 repeats the check on the pinned toolchain.
- Do not use a newer-only API without raising the floor here first.

### 3. Two roots, one primitive

The process holds two `*os.Root` handles: the **workspace root** and the **application-data
root** (`<appdata>/DevKnowledge/<instance>`). They are separate containment domains.

- A relative path from one domain is never passed to the other's methods.
- `Root.Rename` is intra-root only; it cannot move a file between the roots.
- The **only** cross-root move is the audited primitive in ADR-0007 §3.2, which derives both
  endpoints from `Root.Name()` plus validated relative segments and re-resolves both through
  their own roots before acting. It exists for trash publication and restore, and nowhere else.
- Copying between roots streams through a buffer using `Root.Open` on each side; it never
  materialises an absolute path in `service`.
- Journal spills, manifests and trash entries are written through the application-data root
  only. A workspace read-only state never blocks them.

### 4. String-prefix containment is forbidden

- Containment is `os.Root` resolution plus the post-open file-ID check. A comparison of path
  strings (`strings.HasPrefix`, `filepath.Rel` used as a containment test, case-folded prefix
  matching) is **forbidden** and is a review finding.
- Overlap detection at registration uses volume serial and file ID.
- The single place a string is composed is the cross-root primitive, from trusted root names and
  validated segments; that string is never used to decide containment.
- Rationale: prefixes are defeated by junctions, symlinks, case variants, 8.3 aliases, UNC
  spellings and trailing-dot normalisation. Filesystem identity answers the question; strings do
  not.

### 5. Supported Windows path semantics

| Aspect | Supported behavior |
|---|---|
| Separator | API paths use `/` only. A `\` is rejected (`E_PATH_INVALID`), never silently converted |
| Case | Case-insensitive, case-preserving on default volumes; identity profile `win-ci` |
| Case-only rename | Allowed; same identity; stored spelling updated |
| Unicode | Not normalised (NTFS is not normalization-insensitive); two spellings are two files |
| Long paths | Supported through root-relative opens up to the configured limit (relative path ≤ 1024 bytes). Beyond `MAX_PATH`, success depends on the OS long-path policy; failure is `E_PATH_INVALID` with a long-path hint, never a truncated path |
| Trailing dot or space | Rejected |
| Reserved device names | Rejected lexically; `os.Root` also refuses them on Windows |
| ADS (`:` in a segment) | Rejected |
| UNC / network roots | Permitted **read-only**: indexing and reading work; every mutation and every delete is refused if durability cannot be verified (`E_DURABILITY_UNVERIFIED`), because content flush on a share cannot be guaranteed (ADR-0007 §4) |
| Drive-relative (`C:notes`) | Rejected |
| Device namespace (`\\?\`, `\\.\`) | Rejected |

### 6. 8.3 short names and junctions: supported vs unsupported

**8.3**

- Supported: enumeration returns the long name and that name is the identity. A user who sees
  the real names in the UI never meets the alias namespace.
- Unsupported: addressing a note *by* its 8.3 alias. Such a request is rejected
  (`E_PATH_SHORTNAME`) instead of creating a second row for one file.
- Unsupported: creating new files by short name, expanding a short name for a non-existent
  target, and using `GetLongPathNameW` as a validation step. Short-name generation on the volume
  is irrelevant to the application.

**Junctions, symlinks, mount points**

- Supported: the registered root may itself be a junction or symlink. It is resolved to its
  target at registration, and identity uses volume serial and file ID.
- Unsupported: a reparse point **inside** a workspace. Any segment that is one is rejected —
  `E_PATH_OUTSIDE_ROOT` if its target escapes the root or is absolute, `E_PATH_REPARSE` if it
  stays inside — because one file reachable by two names would have two identities, and because
  `os.Root` explicitly "does not prohibit traversal of filesystem boundaries, Linux bind
  mounts, /proc special files".
- Unsupported: mount points and volume mount points inside a workspace; they are skipped during
  enumeration and reported, never indexed.
- Unsupported in v1.0: per-directory case sensitivity (the WSL/NTFS flag). It is detected when
  enumeration observes two names in one directory that fold to the same `win-ci` key; the
  affected entries are reported and skipped rather than indexed under a wrong identity. A future
  amendment may add a `win-cs` profile.

### 7. Consequences

- A missing `Root.Rename` is a compile error, not a runtime surprise.
- Cross-root moves are one auditable function instead of scattered absolute-path calls.
- Network workspaces degrade to read-only by design rather than pretending durability.
- The 8.3 and junction rules are testable from the existing matrix
  (`DESIGN-WORKSPACE-ACCESS.md` §5), with the alias case added there.

### Related review findings

M2. Normative sequences: `docs/DESIGN-WORKSPACE-ACCESS.md` §2–§4; identity profiles:
`docs/DATABASE.md` §3.3.
