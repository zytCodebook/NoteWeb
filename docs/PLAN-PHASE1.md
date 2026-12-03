# DevKnowledge — Phase 1 Delivery and Verification Plan

| Field | Value |
|---|---|
| Status | Confirmed delivery sequence and verification baseline |
| Date | 2026-11-28 |
| Scope | Initial v1.0 local workbench |

The [PRD](PRD.md#7-functional-requirements) remains the source of scope. Phase 1 starts
after Gate B sign-off. These increments sequence the existing scope. Estimate each slice
after collecting prototype evidence for its dependencies and identifying the available test
platforms. Release dates and personnel allocation remain open.

## 1. Delivery slices

| Slice | Build and demonstrate | Depends on | Requirements and acceptance |
|---|---|---|---|
| P1-A Workspace and reader | Register an existing folder, browse its tree and render Markdown with local links. Check path containment, read-only behavior and readable degraded mode. Add Workbench entry points and recent reading state. | Gate B, FS and app-data evidence | FR-1–FR-5, FR-9, FR-15–FR-19, FR-24, FR-29. AC-01 workspace registration/read-only portion, AC-02 reader portion, AC-05 recent-position portion. |
| P1-B Save and editor | Edit and save an existing or blank note, restore a draft, handle external conflicts, attach images, and switch tabs and layouts without losing state. Local browsing remains usable during an index outage. | P1-A, concurrency and UI evidence | FR-3–FR-5, FR-9, FR-11, FR-20–FR-27, FR-30, AC-02–AC-04 |
| P1-C Search and freshness | Search all four fields under workspace and tag scope. Detect changes made outside the app. Rebuild the index and show freshness when reconciliation is pending. | P1-A and P1-B, search evidence | FR-5–FR-6, FR-20, FR-28, complete AC-01 with the previous slices |
| P1-D Projects and rules | Bind projects, open scoped documents, combine rule inputs, and copy or download the previewed `AGENTS.md`. Save execution evidence in existing Markdown. | P1-A, P1-B, app-data evidence | FR-31–FR-36, AC-05–AC-06 |
| P1-E Restore and Git | Recover deleted notes, show read-only Git status/history, and run the complete local acceptance suite, including explicit migration and degraded startup. | P1-A–P1-D, filesystem and recovery evidence | FR-7–FR-11, FR-15, AC-07 and suite replay |

FR-12–FR-14 remain deferred to the future hybrid phase. Maintain traceability from
[FR and AC IDs](PRD.md#91-v10-product-acceptance) through the [API design](DESIGN-WORKBENCH.md#5-workbench-document-and-search-endpoints)
or ADR invariant to the test IDs and evidence below.

## 2. Test specification

| Test ID | Layer and scope | Fixture and action | Expected evidence | Links |
|---|---|---|---|---|
| P1-FS-01 | Unit and OS integration | Register sibling and overlapping folders. Exercise Windows reparse tags and a placeholder fixture. On Linux exercise mount boundaries. Follow an in-scope Markdown link and a link that escapes to a sibling. | Tagged placeholders are skipped or rejected without hydration. Disallowed roots and paths receive typed failures. Legal exact-name reads work and escaping links are blocked. | FR-1–FR-4, FR-15, AC-01, ADR-0005 |
| P1-FS-02 | Unit and OS integration | Check exact v2 bytes and distinct keys across fold revisions. Compare enumeration and case/normalization on real volumes. Read separate enumerated names with folding unconfirmed. Simulate index version drift with a persisted draft. | Enable keys only after conformance. Unconfirmed folding and drift block affected index access and keyed writes. Safe reads remain available. Rebuild publishes profile, version, rows and generation together. Drafts recover via a validated original path or remain available for manual resolution. | FR-3–FR-5, ADR-0002 Amendment 3, [workspace access](DESIGN-WORKSPACE-ACCESS.md#32-canonical-path-keys-and-degraded-operation) |
| P1-WRITE-01 | Unit and integration | Start two app writers pointing to the same app-data root, using different ports. Then try the maintenance CLI while serving. End the holder and retry. | Only one holds the writer role. Contention precedes mutations. The lock can be reacquired after exit. | FR-10–FR-11, ADR-0003, ADR-0008 |
| P1-WRITE-02 | OS integration and fault injection | Save a known note. Arrange for an external writer to modify or replace it around the final check. Repeat with a missing source, supported file metadata and held handles. | No silent overwrite of external content. Either a valid save preserves the required state or the conflict remains recoverable. Capture observed OS behavior. | FR-11, FR-25–FR-27, AC-04 |
| P1-APP-01 | Unit and integration | Fail before and after catalog/draft publication, attempt stale autosave after discard, leave staging records, load an unknown format and restore a quiesced backup. | A valid catalog survives. Stale writes and unsupported formats return typed errors. Referenced assets and private permissions survive. Restored drafts recover their original source and attachment references. | FR-1, FR-17, FR-23, FR-26, FR-31–FR-35 |
| P1-EDIT-01 | Unit and browser system | Run AC-02–AC-04. Check just below and at layout thresholds and keyboard focus restoration. Test attachment type and size boundaries, filename collisions, interrupted publication, Save as Copy, and cross-directory operations with invalidated relative images. | Drafts and positions survive failures. Canonical Markdown references only published images. Failed cross-directory operations preserve the original. Compare, copy, and discard remain distinct. | FR-19–FR-27, FR-29–FR-30, AC-02–AC-04 |
| P1-RENDER-01 | Browser system and contract regression | Open an existing note fixture with raw HTML and authored SVG, plus blocked URLs, a remote image and a Mermaid diagram. Inspect source, rendered DOM, requests and fallback. | Allowed content renders. Unsupported markup and images have an inert fallback. No executable user content or automatic external request. Original Markdown is unchanged. | FR-23–FR-24, FR-29, AC-02, PRD privacy and security |
| P1-SEARCH-01 | MySQL integration and contract | Create separate notes that match solely on filename, title, tag, and body. Include a single Chinese character, mixed Chinese/Latin, duplicate names, tag filters, and forbidden scopes. | Each allowed hit appears once with a correct plain-text snippet. Unreadable sources, snippets, and metadata are excluded. | FR-6, FR-20, FR-28, AC-01 |
| P1-SEARCH-02 | Integration and benchmark | Reconcile prior edits on startup, then external create/edit/delete/rename, watcher overflow, unavailable roots, and an outage during retry. Measure a 10,000-note corpus. | Events converge to disk after recovery. Unavailable roots keep the last index and surface pending freshness. Record cold-index time and search latency including the single-character fallback. | FR-6, FR-28, PRD performance |
| P1-INDEX-01 | Integration and fault injection, `TestIndexFailureLeavesFSApplied` | Fail the index transaction after a canonical save. Restore index availability and replay. | `FS_APPLIED` and pending state persist without a committed marker, then converge once with unchanged file bytes. | FR-11, FR-25, ADR-0003 |
| P1-INDEX-02 | MySQL integration and regression | Build a known index. Inject failure before commit, then simulate interruption after commit before cleanup. Read rows, profile, version, and generation together. | Observe old rows and old metadata before publication or new rows and new metadata after. No mixed generation. Rebuild from a fresh database restores expected hits. | FR-5–FR-6, PRD success metric 2 |
| P1-META-01 | Unit and MySQL integration | Include an oversized display title, advisory note ID, tag and link alongside valid notes. Run reindex in strict mode. | Valid notes and valid metadata remain searchable. Rejected metadata is diagnosed, and file bytes remain unchanged. | FR-5–FR-6, FR-20, FR-28 |
| P1-MIG-01 | Unit, MySQL integration, and workbench smoke | Use clean unapplied, clean older, dirty, and clean newer MySQL fixtures. Read a note and its draft, attempt note Save and draft autosave, compare persisted workspace, app state and migration metadata, and check the maintenance lock. | Reads work. Writes and mutating replay pause, existing bytes and open buffers are preserved, and startup leaves schema and migration metadata unchanged. Health and the UI show the cause and guidance defined in ADR-0008. | FR-9–FR-10, FR-26, PRD success metric 3, ADR-0008 Amendment 2 |
| P1-PROJECT-01 | Browser system and contract | Bind and rebind a project, edit with a stale revision, open a read-only shortcut, update global rules, and copy/download references containing spaces and Markdown punctuation. | Invalid shortcuts require reselection. Stale writes preserve newer state. Valid links resolve, preview and export bytes agree, and existing `AGENTS.md` is unchanged. | FR-15, FR-17, FR-31–FR-36, AC-05–AC-06 |
| P1-TRASH-01 | OS integration, fault injection and system | Inject interruption at each publication/restore boundary on same and separate volumes. Replace the source immediately before removal during live execution and replay. Restore to an occupied path. | Last recoverable bytes survive. Unsupported final boundaries return `E_DURABILITY_UNVERIFIED` and leave evidence. Restore respects permissions and conflicts. Recovery is idempotent. | FR-8, FR-11, FR-15, AC-07, ADR-0007 Amendment 4 |
| P1-GIT-01 | Unit, integration and regression | Exercise an eligible repository root, unborn HEAD, a registered subdirectory beside a changed sibling, external repository metadata and objects, missing Git, a repository override in the parent environment, and timeout. Compare worktree, index, config, refs and staging before and after. | Only eligible roots run status/log. Paths are framed and scope-checked. An unborn branch provides status and empty history. Unsupported cases give typed reasons and preserve note workflows. Repository and staging state remain unchanged. | FR-7, AC-07, ADR-0006 Amendment 2 |
| P1-RELEASE-01 | Clean-build system acceptance | Use the embedded binary with a disposable database and workspace fixtures. Run AC-01–AC-07. Stop MySQL and verify read/browse and typed write rejection. | Record runtime, platform, binary identity, commands, and results by AC ID. The owner can reproduce the release verdict. | FR-9–FR-10, AC-01–AC-07 |

### 2.1 Minimum unit cases for the settled decisions

| Parent test | Unit input | Assertion |
|---|---|---|
| P1-FS-01 | Readable sibling directories, an overlapping registered root, and an internal tagged placeholder | Accept the legal sibling. Reject overlap. Skip the placeholder without opening its data. |
| P1-FS-02 | Encode the same validated path under two fold versions | Output matches the specified NUL-delimited bytes for each version. Hashes differ, and a mismatched version blocks index use. |
| P1-APP-01 | Draft at version 4, discard accepted, then an autosave with expected version 4 | Return a draft-version conflict. The post-discard version persists and no draft is recreated. |
| P1-APP-01 | Load a valid older catalog and then a catalog with an unsupported higher format version | Apply the supported migration through safe publication. Reject the unknown version with an actionable reason and its bytes intact. |
| P1-WRITE-02 / P1-TRASH-01 | Source changed after the last check, or the final-boundary guarantee cannot be established | Do not apply a destructive mutation. Return the specified conflict or durability failure and keep the recoverable evidence. |
| P1-EDIT-01 | A valid boundary-sized raster fixture and fixtures exceeding either image bound or using a disallowed type | Admit the valid image. Return a typed error for the others before publishing or inserting a saved reference. |
| P1-EDIT-01 | Change a staged asset name to an occupied destination during publication | Preserve the occupied file. Report conflict and retain the draft, or verify an identical prior publication belonging to the same operation before reuse. |
| P1-PROJECT-01 | Rebind a project with one invalid old shortcut and one unresolved old export reference | Require shortcut reselection, clear the active export selection, preserve the open document session. |
| P1-PROJECT-01 | Submit a catalog update with a stale revision and export an in-scope path containing spaces or parentheses | The newer record survives. Encoded references resolve to the intended file and Copy and Download return the same bytes. |
| P1-SEARCH-01 | A single Chinese character omitted by tokenization and a separate match in an unreadable workspace | The literal branch returns the authorized hit even if another branch matches. The unreadable note and its snippet do not appear. |
| P1-GIT-01 | Repository-root, subdirectory, and external-metadata cases, with inherited repository overrides | The preflight enables only the verified root. The child process uses the trusted executable and intended repository. |
| P1-GIT-01 | NUL-framed status paths containing spaces or line breaks, followed by malformed or unverifiable records | Preserve valid path boundaries, and reject invalid output without returning unverified paths. |

## 3. Risk validation

Run these prototypes against disposable data after Gate B and before implementing the
dependent slice. Record the setup, platform versions, test IDs, timings or failure evidence,
and the decision. A failed check keeps the dependent implementation decision open.

| Risk | Evidence required to proceed | If the check fails |
|---|---|---|
| Workspace identity and containment | P1-FS-01/02 on a real Windows volume and Linux. Report policies for junctions, 8.3 aliases, OneDrive placeholders, bind mounts, and version drift. For a macOS claim, include APFS folding and same/cross-volume recovery evidence on macOS. | Keep unsupported entries inaccessible and revise the platform design or obtain scope approval. |
| External replacement and crashes | P1-WRITE-02, P1-INDEX-01/02, P1-TRASH-01. A deterministic test can reach each destructive boundary and verify recoverable bytes. | Change the primitive or document a narrower supported operation with owner review. |
| Search | P1-SEARCH-01/02. Run on a documented machine with actual query fixtures. Report median, p95, max, and the PRD targets of under 60 s for cold indexing and under 300 ms for the acceptance queries. | Try the derived token-table candidate and remeasure. Any coverage or performance change requires a PRD decision. |
| Editor and render safety | P1-EDIT-01 and P1-RENDER-01 with both themes, layouts, tabs and keyboard focus. Measure bundle or interaction issues when comparing libraries. | Revise renderer/layout or bring a concrete scope tradeoff to the owner. |
| Local persistence and ownership | P1-APP-01 and P1-WRITE-01. Verify private permissions, atomic publication, format upgrade, and restoration after an interrupted operation. | Fix the storage or locking design before storing user state. |

### 3.1 P1-A progress

On 2026-11-30 the baseline checks passed for the frozen frontend install, type check and build,
and Go test, vet and build. The baseline run skipped real MySQL cases. A disposable Markdown
workspace with an in-scope relative link and a sibling link is available for reader acceptance.

Real Windows NTFS and Ubuntu ext4 prototypes exercised P1-FS-01/02, P1-WRITE-01 and P1-APP-01.
The Windows tests rejected Go Unicode uppercase as a path-key candidate. The Windows system table
matched the observed single-character BMP equivalence classes on two NTFS volumes. The opt-in
probe needs a writable scratch directory on the target volume. Ordinary direct reads of the volume
table were denied. Per-volume runtime conformance and index-version drift remain open. A separate
prototype opened distinct files by the spellings returned by rooted directory enumeration, without
using a fold table. File-lock and catalog publication primitives passed process-termination checks.
The embedded reader now registers a workspace in the local catalog and reads the tree and Markdown
by enumerated names. Windows Edge smoke testing verified in-root and sibling-escape links with
MySQL 8.4.13. After stopping MySQL, reads worked in the existing process and after restart, while
registration returned `503 E_DB_UNAVAILABLE`. Application entry checks covered Windows junctions,
8.3 aliases, offline placeholders and a WSL Linux same-device bind mount. P1-RENDER-01 passed in
Edge. The Workbench restored an exact-name reading location after restart and during a MySQL
outage. P1-FS-02 adds versioned path keys, workspace-level index gating and a recoverable
path-only rebuild. The automated application regression exercises an unconfirmed volume,
profile and generation drift, a failed rebuild and a successful rebuild. Ordinary Windows
runtime activation still depends on proof of the registered NTFS volume rules. The database
transaction subtest runs against a disposable MySQL 8.4 schema when configured.

Step 2 adds P1-WRITE-01 binary-process regression for writer contention, read-only migration
status and lock reacquisition after process termination. P1-APP-01 exercises private record
publication, explicit backup restoration and typed rejection of unsupported or malformed
catalog and reading records. P1-MIG-01 covers the four pending schema states through the
reader API, verifies the exact read bytes and recent position, and checks that rejected
writes leave the private and workspace files intact. The MySQL 8.4 suite repeats the migration
matrix and writer exclusion when `DEVKNOWLEDGE_TEST_MYSQL_DSN` is configured. Draft-specific
storage and workbench cases in the plan require their corresponding implementation.

Step 3A adds backend workspace access updates, draft tombstones, staged raster validation,
guarded NTFS creation and replacement, and save reconciliation. The automated regression
covers external modification and disappearance before replacement, file and image-name
collisions, a failed index commit, and replay without a second workspace write. Migration
`000003` adds a save-only note projection and operation markers. Run the optional MySQL 8.4
suite to verify the transaction and deduplication against a disposable schema. Workbench
editing and layout validation continue in Step 3B. Confirm canonical-write support separately
before enabling it on additional filesystems. Ordinary Windows PowerShell passed the Go
suite and vet, plus targeted E: NTFS tests for the writer guard, writable mappings, the
editor API and `FS_APPLIED` replay. Linux cross-build passed. The MySQL 8.4 integration and
real SMB support were not exercised on this run.

Step 3B connects the browser editor, multi-tab workspace sessions, draft recovery,
conflict handling, preview layouts, staged images and theme selection. The reader and
preview share the server renderer and browser decoration. `node scripts/verify-p1b-editor.mjs`
drives Edge against an isolated embedded binary, local MySQL and temporary NTFS workspaces
without adding browser automation dependencies. The script accepts `P1B_MYSQL_BIN` and
`P1B_EDGE` overrides for the local executable locations.

On 2026-12-01, Edge 158.0.4370.45 with an isolated MySQL 8.0.42 instance passed the
embedded-binary AC-02–AC-04 smoke. The run verified 1200/960 viewport thresholds, an
880-pixel usable editor threshold, Dark/Light surfaces, Esc focus return, staged-image
preview and publication, multi-tab caret restoration, cross-restart draft recovery,
external edit comparison, copying, discarding and an edit that arrived during Save.
Read-only access, dirty schema and database outage each preserved the browser buffer.
The restricted runner required `P1B_EDGE_RESTRICTED_RUNNER=1` for the temporary profile,
which runs Edge without its process sandbox and restricts browser name resolution to
loopback. Normal runs use the browser sandbox. Type-check, embedded build, Go test and
vet passed. The frozen install was blocked by access to pnpm's Windows user store lock,
so the build used the existing dependencies. The dependency lockfile and dependency set
were unchanged. MySQL 8.4 integration remains a separate fixture run.

### 3.2 Step 4A search backend

Migration `000004` adds the ngram index, strict derived metadata and workspace-scoped
relations. `devknowledge reindex [--workspace <id>]` settles save-journal operations under
the writer lock before rebuilding. The derived rows and generation metadata commit together.
The local catalog generation gate pauses search if catalog publication is interrupted.

`TestDerivedSearchMySQL` passed on isolated MySQL 8.0.42. It covered an upgrade from
`000003`, strict metadata diagnostics, all four fields, direct ngram matching, single Han
character and mixed-script fallback, independent tag filters, cursor pagination, project
directory filtering through an injected binding, cross-workspace foreign keys, rollback,
catalog generation drift, external edit/rename/delete, retry after injected database
unavailability, and last-index retention for an unavailable root. A native Windows watcher
test verified delivery for a nested external edit. The integration fixture used a verified
test path-key profile. Production volume confirmation retains the P1-FS-02 gate.

Use `DEVKNOWLEDGE_TEST_MYSQL_DSN` with an isolated verification account and run
`go test -count=1 -v -run '^TestDerivedSearchMySQL$' ./internal/httpapi` to repeat the SQL
regression. MySQL 8.4 remains a separate fixture run.
[Verification record](../review-evidence/2026-11-30-p1a-probes/REPORT.md#p1-a-入口渲染与最近阅读复验)

### 3.3 Step 4B search UI and benchmark

Edge 158.0.4370.45 passed the embedded-binary search flow for AC-01. The run covered
Workbench and workspace scopes, Ctrl+K, Esc focus restoration, four search fields,
single-character fallback, multiple tags, pagination, stale response rejection, and
source navigation. External edits became searchable through reconciliation. Selecting
an updated hit refreshed a clean tab or preserved an unsaved buffer in Conflict state.
Unavailable and unconfirmed workspaces displayed `pending` and contributed no hits.

On 2026-12-01 the 10,000-note run on Windows build 26200, an Intel i7-14650HX
(24 logical processors), 32 GiB RAM, and isolated MySQL 8.0.42 with `ngram_token_size=2`
took **28.128 s** to build from an empty index. Timings are end-to-end loopback search
requests with 21 samples per query, after one warm-up per query.

| Query | Median (ms) | p95 (ms) | Max (ms) |
|---|---:|---:|---:|
| Filename | 174.695 | 264.086 | 287.681 |
| Title | 149.327 | 222.106 | 272.295 |
| Tag name | 142.599 | 229.228 | 234.257 |
| Body ngram | 143.633 | 227.470 | 230.506 |
| Single Han character | 135.435 | 200.769 | 229.223 |
| Keyword with repeated tag filters | 70.209 | 114.722 | 155.790 |
| Tag-only filter | 35.276 | 55.615 | 65.898 |

Earlier runs exceeded the 60 s rebuild budget and the 300 ms search target. After
separating read-only search from the reconciliation writer, validating directory modes
without reopening each note, batching rebuild inserts and short-circuiting unchanged
reconciliation, the final run met both goals, including the maximum observed latency.
Keep ngram with literal fallback for this configuration. The evidence gives no reason
to add a derived token table for this workload. The synthetic verified roots use a
test-only byte-exact profile; the unrelated unconfirmed root uses production volume
verification. MySQL 8.4 and production NTFS table confirmation remain separate evidence.

[Step 4B benchmark and Edge evidence](../review-evidence/2026-12-01-p1c-search/REPORT.md)

### 3.5 P1-D projects and rules

Step 5 implements the Project Center, private project and rule storage, scoped
document shortcuts and search, and the composed `AGENTS.md` preview and export.
The Windows implementation checks passed on 2026-12-01.

| Acceptance | Evidence |
|---|---|
| P1-PROJECT-01 | The Go HTTP tests covered stale project and rule revisions, unchanged active catalog and backup after rejection, directory identity replacement, rebind and shortcut reselection, scope rejection and degraded reads. Edge confirmed stale revision recovery, reference clearing, tab preservation and shortcut reselection after rebind. |
| AC-05 | Edge created and edited a project, bound a subdirectory, opened task and test shortcuts, resumed a recent project document at its reading position, and confirmed read-only inheritance. The shared tree and real MySQL search excluded a matching sibling. An out-of-scope relative note link opened through Personal Knowledge. |
| AC-06 | Edge saved execution evidence with the shared Markdown editor and exported grouped global and project rules. The escaped reference resolved relative to the suggested placement. Preview text, clipboard text read back through Edge, and downloaded UTF-8 bytes matched. The original workspace `AGENTS.md` kept its exact bytes. An unbound project could also export. |

The run used Windows x64 build 26200, Go 1.26.6, Node 24.16.0, pnpm 12.23.0,
Edge 158.0.4370.45 and isolated MySQL 8.0.42 with ngram token size 2. The
embedded verification build uses the test-only byte-exact profile for fixture roots.
The restricted headless Edge runner used a temporary profile, disabled the
browser sandbox, and resolved only loopback hosts. `TestDerivedSearchMySQL`
also passed against isolated MySQL 8.0.42
with the real catalog binding, including the similarly named sibling directory.

The frontend type-check and build, `go test -count=1 ./...` and `go vet ./...`
passed. Reproduce the browser run with `node scripts/verify-p1c-search.mjs project <new-report.json>`
after building the frontend. The owner still controls release acceptance.
[Edge P1-D results](../review-evidence/2026-12-01-p1d-project-final.json)

### 3.6 P1-E backend (Step 6A)

The rename, trash, restore, Git status and Git log endpoints are implemented.
Windows x64 build 26200, Go 1.26.6, Git for Windows 2.54.0.windows.1 and an isolated
MySQL 8.0.42 were used for this run.

| Check | Result |
|---|---|
| P1-TRASH-01 | Windows service tests interrupted same-volume NTFS movement and cross-volume publication from E: to C: at the journal, entry, manifest, payload and projection boundaries. They verified last-copy preservation, idempotent replay and retention of the original trash copy when an independent writer blocked or replaced the source before removal. Restore tests covered an occupied name, an external replacement with identical bytes, and replay across staged publication, index commit and entry retirement. |
| Rename | Windows tests verified case-only movement with unchanged file identity and exact Markdown bytes, replay before and after the rename, and cross-directory image mismatch with the original draft intact. HTTP tests verified read-only and degraded write gates, revision conflict and both restore hashes. |
| P1-GIT-01 | The real Git fixture exercised an unborn branch, staged and unstaged changes, bounded history, a registered subdirectory, missing Git, and inherited Git overrides. Fixture snapshots matched across all worktree and metadata files, including hashes and modification times. Additional tests rejected external metadata, linked worktrees, alternate object stores, expired requests, and malformed NUL-framed records. |
| MySQL projection | `TestDerivedSearchMySQL` used the registered workspace and the mutation service. Ordinary and case-only rename preserved the note primary key, delete removed the projection, restore reindexed the same bytes, and the four operation markers were present. Case-only SQL verification uses a synthetic fold profile. |

Required checks passed with `go test -count=1 ./...` and `go vet ./...`. For the real
database check, set `DEVKNOWLEDGE_TEST_MYSQL_DSN` to an isolated verification fixture
and run `go test -count=1 -v -run '^TestDerivedSearchMySQL$' ./internal/httpapi`.
A Linux amd64 cross-build passed. Runtime evidence in this section covers Windows.

Windows can move an already-private payload on the same volume. Files whose ACL
is unsuitable for private recovery use the verified-copy protocol even on the
same volume. POSIX destructive publication remains disabled until a final
boundary can exclude independent writers or preserve displaced bytes. The
current backend returns `E_DURABILITY_UNVERIFIED` on that path.
Step 6B adds the UI and exercises the release scenarios in §4.1.

## 4. Automation and completion evidence

Start with repeatable Windows and Linux verification, including Go tests, supported race
checks, frontend type-check/build and focused tests, MySQL integration, and a browser smoke
that uses the embedded binary. Run deterministic fault tests against isolated fixtures.
Record dependency scanning results and disposition. Run the 10,000-note benchmark in a known
environment and keep its measurements distinct from fast per-change checks. Use the local runner
for the initial release. Use Playwright Test with Chromium for browser system checks, running
the embedded binary with disposable app data, workspaces and MySQL. Use a fresh browser context
per test. Pin the test tooling when implementing the runner. Hosted CI and broader platform
claims are deferred. See [Playwright web server](https://playwright.dev/docs/test-webserver) and
[browser context isolation](https://playwright.dev/docs/browser-contexts).

A slice is complete when its listed tests pass on the applicable platforms, risks that affect
it have evidence and disposition, and its docs and requirement mappings agree. The owner
replays release acceptance from a clean build and can check the actual expected outcome.
DeepSeek can independently review fixture/spec coverage within the existing read-only role.
The owner decides support claims for unverified platforms.

### 4.1 Step 6B release verification

The Windows Workbench supports Rename, Trash and Restore, and read-only Git.
The same clean embedded production build was exercised in Edge against isolated
MySQL and temporary workspace fixtures. AC-02 through AC-06 passed. The core
AC-07 flow passed, including rename with edit resolution, occupied restore
conflict, byte-exact restoration, real Git status and paginated history, and
the registered-subdirectory reason. The verified Git snapshot was unchanged.
Stopping MySQL preserved reading and rejected writes with
`503 E_DB_UNAVAILABLE`.

At this stage `P1-RELEASE-01` remained open. Both production NTFS workspaces reported
`path_key_fold_unconfirmed`, leaving the AC-01 keyword and tag cases incomplete
on the production executable. Those cases passed in the tagged fixture with
synthetic profiles. The missing-Git UI case used a simulated response and the
backend reason was verified in Go. The installed production executable's
native missing-Git branch remains unexercised. The race build was unavailable
because CGO was disabled and no C compiler was installed.

[Release evidence, commands and binary fingerprint](../review-evidence/2026-12-01-p1-release/REPORT.md)

### 4.2 Step 7A Docker MySQL 8.4.13 re-verification

The initial restricted session was denied Docker engine access. After the
fixture's root host was aligned with the TCP readiness address, the Owner
completed all six replays on 2026-12-02. The reports agree on Docker MySQL
8.4.13, ngram token size 2, `utf8mb4` and `utf8mb4_0900_ai_ci`. Image ID
`sha256:8c233bad33d520a7aae1c1e619c3a9775f4a1ba2d463d692fada04ec7f40be00`.
The production binary SHA-256 was
`29baf01724c78f46f6a738a9d1c51f35ab3cc4d9beb88c6c27aaeeeb243d87ca`.
The test fixture binary SHA-256 was
`65066dbe13a70755fa20425b850652f23cb5c279b05926817ad78602e41ead88`.

Go tests passed in 36.149 s with seven packages reporting `ok`, and vet
passed in 1.363 s. Edge 158.0.4370.45 verified AC-02 through AC-04 and
preserved reads during the real Docker disconnect. The creation endpoint
returned `503 E_DB_UNAVAILABLE`. Core AC-05, AC-06, AC-07 and P1-PROJECT-01
passed, including the unchanged snapshot of 39 Git fixture files.

The 10,000-note cold index took **43,531 ms** with a synthetic byte-exact
profile on generated NTFS roots. The regular index, storage and HTTP
handlers served 21 samples per query. All 147 samples were below 300 ms.

| Query | Median (ms) | p95 (ms) | Max (ms) |
|---|---:|---:|---:|
| Filename | 120.781 | 141.755 | 172.399 |
| Title | 115.450 | 131.481 | 138.751 |
| Tag | 113.062 | 125.268 | 138.162 |
| Body ngram | 118.130 | 140.715 | 144.177 |
| Single Han character | 112.098 | 165.338 | 201.570 |
| Keyword with tag filters | 86.070 | 123.896 | 125.505 |
| Tag-only | 50.713 | 97.954 | 102.023 |

At Step 7A, production AC-01 still needed non-elevated NTFS `$UpCase`
confirmation. The fixture replay passed AC-01 search with synthetic profiles.
The native missing-Git scenario remained outstanding for production AC-07.
The frozen pnpm install and `go test -race` were not rerun. The final
dispositions are recorded in §4.3.

[Step 7A report and six raw host outputs](../review-evidence/2026-12-02-p1-mysql84/REPORT.md)

### 4.3 Step 7B Windows release closeout

On 2026-12-02 the Owner authorized the Windows NTFS confirmation policy
in ADR-0002 Amendment 4. The native non-elevated Go probe selected `win-ci`
with fold version
`ntfs-rtlupcase-sha256-41c26bc7a12bdaeb26025c93118697c7e3ef81ee048b00fe5cce2a472e0e0742`.
The earlier untagged local replay passed AC-01 on Windows build 26200
with Edge 158.0.4370.45 and MySQL 8.0.42. Its output remains in
`.devknowledge/p1-step7b-local-release-final.json`.

Frontend type-check and build, the production Go build,
`go test -count=1 ./...` and `go vet ./...` passed. The HTTP tests exercised
source-version drift, rebuilding and collision rejection, and isolated local
MySQL 8.0.42 verified the collision under the projection lock. The Windows
directory-mode test rejects nonzero flags and query failures. The native
case-sensitive-child test skipped because this session could not set that
attribute on its disposable directory.

The HTTP integration tests exercise `git_missing` on both real Git routes
and preserve note reads, drafts and canonical note creation on Windows.
The installed trusted Git makes the native missing-Git branch unavailable
in the local production replay, and Windows Sandbox is disabled on the host.
The Owner signed off the native missing-Git evidence gap as `accepted-risk`.

The Owner completed the final five host replays on Docker MySQL 8.4.13
with `ngram_token_size=2`. Image ID
`sha256:8c233bad33d520a7aae1c1e619c3a9775f4a1ba2d463d692fada04ec7f40be00`.
The production executable SHA-256 is
`d401a8cb33a1615e26fc4c6561bfd176213af26f914f738dbb7228fd7835c645`.
The fixture executable SHA-256 is
`c3cc186407b0d249aac9b10133cb99dd10a232165bb8910339d9d4676184d92c`.
The Go suite passed in 52,297 ms with seven packages reporting `ok`.
Vet passed in 3,701 ms. The editor replay passed AC-02 through AC-04
and confirmed reads and `503 E_DB_UNAVAILABLE` write rejection after a
real Docker disconnect. Production AC-01 passed keyword and tag-only
search, workspace scope and same-name differentiation under non-elevated
Windows. Core AC-05 through AC-07 and P1-PROJECT-01 passed, including the
unchanged snapshot of 39 Git fixture files. The project replay also passed
AC-05, AC-06 and P1-PROJECT-01.

The `WorkspacePanel.vue` restore fix releases the write lock and emits
`restored` before waiting for the Trash list refresh. The host replay
passed the Restore/Escape check and returned focus to the Trash trigger.
The fixture benchmark cold-indexed 10,000 notes in **28,594 ms**. All
147 query samples were below 300 ms. The highest p95 was 181.578 ms for
title search, and the largest single sample was 196.113 ms for filename search.

On 2026-12-02 (Asia/Shanghai), the Owner formally approved and closed
`P1-RELEASE-01` with “正式签收”, completing Phase 1 initial release acceptance
on Windows 11 x64. The Owner accepted ADR-0002 Amendment 4 and signed off
`AC-07 trusted_git_present` as `accepted-risk`. The Owner also accepted
the toolchain dispositions. `pnpm install --frozen-lockfile` was not rerun
after the local store lock denied access, and the frontend checks used
workspace-installed dependencies. `go test -race` was not rerun because
`gcc` was unavailable. The regular Go suite and vet passed against Docker
MySQL 8.4.13.
[Owner approval](../review-evidence/2026-12-02-p1-release/approval.json) ·
[Final Docker release report and five raw outputs](../review-evidence/2026-12-02-p1-release/REPORT.md) ·
[Windows confirmation policy](adr/0002-filesystem-authority.md#amendment-4--non-elevated-windows-ntfs-confirmation) ·
[Owner decision ledger](DECISION-LEDGER.md#7-v10-决策与验收总表)
