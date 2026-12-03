# DevKnowledge — Decision Ledger (D1–D13, S1–S22)

| Field | Value |
|---|---|
| Document | Decision ledger |
| Version | 1.7 (v1.0 decision and verification table) |
| Date | 2026-11-28 |
| Status | Gate A approved on 2026-11-28 |

## Status vocabulary

- **Confirmed** — approved by the project owner and recorded in an Accepted ADR.
- **Confirmed (target)** — approved as target architecture; explicitly not implemented yet.
- **Confirmed (direction)** — the constraint is approved; its ADR stays `Proposed` because
  implementation details are not approved.
- **Deferred** — direction accepted, implementation deferred to a later phase.
- **Proposed** — awaiting approval (ADR `Proposed`).

## 1. Decisions

| ID | Decision | Status | ADR | Notes |
|---|---|---|---|---|
| D1 | Markdown files are the canonical content source; MySQL is a rebuildable derived index | Confirmed | ADR-0002 (Amd 1–3) | No fact may exist only in MySQL. Identity uses versioned canonical path bytes. |
| D2 | Degraded read-only mode when MySQL is unavailable | Confirmed | ADR-0002, ADR-0008 | Applies to local and cloud API |
| D3 | Filesystem-first writes with a durable reconciliation journal | Confirmed | ADR-0003 (Amd 1–3) | Journal in app data; explicit states, per-operation recovery, idempotent index application |
| D4 | Security architecture for local, cloud, and connector | Confirmed | ADR-0004 | A+ scope: Host/Origin, CSRF, RBAC, device identity |
| D5 | Explicit workspace registration, no nesting or overlap; cloud binding by device | Confirmed | ADR-0005 (Amd 1–2) | Local implementation deferred to Phase 1 |
| D6 | `os.Root` containment with Windows escape tests | Confirmed | ADR-0005 (Amd 1–2) | Canonicalize 8.3; reject ADS/UNC/device paths; Go 1.25 floor (S17) |
| D7 | Optional read-only Git on eligible registered worktree roots | Confirmed | ADR-0006 (Amd 1–2) | Repository metadata and objects stay within the eligible root. No Git mutations. |
| D8 | Filesystem trash with restore and final destructive-boundary protection | Confirmed | ADR-0007 (Amd 1–4) | Preserve recoverable bytes. Purge and expiry are deferred. |
| D9 | Explicit migrations and read-only startup when MySQL is unavailable or the schema is unready | Confirmed | ADR-0008 (Amd 1–2) | No startup DDL. The CLI surface is `up` and `status` (S20). Recovery guidance follows the schema state. |
| D10 | Agent governance: one writer, scoped authorizations | Confirmed | ADR-0009 (Amd 1) | Stage A exception and follow-up passes recorded |
| D11-A | Local runtime: single binary, embedded UI, loopback, direct workspace access | Confirmed | ADR-0010 | Phase 1 |
| D11-B | Cloud runtime: Go on cloud host, Compose recommended, HTTPS, separate stores | Confirmed (target) | ADR-0011 | Provider/IdP/tenancy/DB vendor unresolved |
| D11-C | Local connector: outbound, device identity, operation-scoped | Deferred | ADR-0013 (`Proposed`) | Phase 2 |
| D12 | Remote live access and cloud replica access are separate capabilities | Confirmed (direction) | ADR-0012 (`Proposed`) | Remote needs device online; replica works offline |
| D13 | Sync is per-workspace opt-in, conflict-detecting, never silently overwriting | Confirmed (direction) | ADR-0012 (`Proposed`) | Git Remote preferred transport, separate ADR |

D12 and D13 are approved **constraints**. ADR-0012 remains `Proposed` because the conflict
resolution user experience and the transport decision are not approved. A proposed ADR here
describes unimplemented detail, not an unapproved constraint.

## 2. Scope decisions

| ID | Decision | Status | Where recorded |
|---|---|---|---|
| S1 | Deployment is local-first hybrid: local runtime now, cloud target later | Confirmed | ADR-0010, ADR-0011 |
| S2 | Workspace access (Stage C) is excluded from Phase 0 | Confirmed | `docs/PLAN-PHASE0.md` §8 |
| S3 | Gate A (documents) must be approved before Gate B (engineering) starts | Confirmed | `docs/PLAN-PHASE0.md` §2 |
| S4 | Journal and trash live outside workspaces, in the application data directory | Confirmed | ADR-0003 Amendment 1, ADR-0007 Amendment 1 |
| S5 | No `notes.index_state` column; pending state is journal-derived | Confirmed | `docs/DATABASE.md` §11 |
| S6 | No `.gitignore` or `.git/info/exclude` modification by the application | Confirmed | ADR-0006, ADR-0007 Amendment 1 |
| S7 | **Superseded by S11.** Note identity was defined as internal `notes.id` plus `(workspace_id, rel_path)`; `frontmatter_note_id` optional and non-unique; indexing never writes files | Superseded (identity clause) | ADR-0002 Amendment 2; `docs/DATABASE.md` §3 |
| S8 | Read-only workspaces are first-class: register/list/index/search/read allowed; mutations rejected; no write probe required | Confirmed | ADR-0005 Amendment 1; PRD FR-15 |
| S9 | Phase 1 layering is service / journal Manager / fsroot / indexstore; `WorkspaceStorage` is not a v1.0 abstraction | Confirmed | ADR-0014 (`Proposed`, scope clarification); ARCH §5 |
| S10 | Journal states are `INTENT → FS_APPLIED → INDEX_APPLIED → COMPLETED`, with per-operation recovery and FS-before-index replay | Confirmed | ADR-0003 Amendment 2; DATABASE §11 |
| S11 | **Note identity is `UNIQUE (workspace_id, path_key_hash)`** over a documented canonical path representation with a per-volume identity profile; `rel_path` is stored, not identity; collisions are compared by canonical bytes; `utf8mb4_0900_ai_ci` is never identity | Confirmed | ADR-0002 Amendment 2; `docs/DATABASE.md` §3 |
| S12 | **Internal `notes.id` is not a permanent document identity**; a full reindex reassigns it and bumps `index_generation`; no design may persist or depend on it | Confirmed | ADR-0002 Amendment 2 §9; `docs/DATABASE.md` §6–§7 |
| S13 | **A save persists recoverable after-content to a journal spill before replacing the file**, records `before_hash`/`after_hash`, and recovery compares actual disk state; ambiguity is quarantined, never resolved silently | Confirmed | ADR-0003 Amendment 3 §1–§3; `docs/DATABASE.md` §11 |
| S14 | **Index application is idempotent per `operation_id`**: index DML and the `applied_operations` marker commit in one MySQL transaction; a retry is a no-op; the table is rebuildable | Confirmed | ADR-0003 Amendment 3 §4; `docs/DATABASE.md` §11.6 |
| S15 | **Trash invariant: the source is never deleted before a recoverable trash object and its manifest are durably published**; separate same-volume and cross-volume protocols; every interruption point has a recovery rule | Confirmed | ADR-0007 Amendment 3 §1–§5 |
| S16 | **Windows and POSIX durability are specified separately and are not claimed equivalent**; where a guarantee cannot be obtained the destructive step fails closed (`E_DURABILITY_UNVERIFIED`) | Confirmed | ADR-0007 Amendment 3 §4 |
| S17 | **Go 1.25 is the minimum**; every required `os.Root` method is asserted at build time; 1.24 is insufficient (`Root.Rename`, `MkdirAll`, `RemoveAll`, `ReadFile`, `WriteFile`) | Confirmed | ADR-0005 Amendment 2 §2; ADR-0001 Amendment 1; `README.md` |
| S18 | **Two containment domains**: workspace and application data are separate `os.Root` handles; one audited cross-root move; string-prefix containment is forbidden | Confirmed | ADR-0005 Amendment 2 §3–§4; `docs/DESIGN-WORKSPACE-ACCESS.md` §3.1 |
| S19 | **Git status/log disable optional index writes** (`--no-optional-locks`, `GIT_OPTIONAL_LOCKS=0`, `core.fsmonitor=false`), verified by byte-identical `.git` state | Confirmed | ADR-0006 Amendment 1 |
| S20 | **The migration CLI is `migrate up` and `migrate status` only.** There is no `migrate down`; rollback is an operator action with the upstream tool, or drop-and-rebuild | Confirmed | ADR-0008 Amendment 1; `docs/PLAN-PHASE0.md` §6 |
| S21 | **pnpm with `pnpm-lock.yaml` is the only package manager and lockfile**; `npm`/`yarn` lockfiles and `npm ci` are unsupported | Confirmed | ADR-0001 Amendment 1; `docs/PLAN-PHASE0.md` §5 |
| S22 | **Runtime authorization for filesystem mutations**: current capabilities are checked at operation time, the OS is a second authority, restore requires write, index reads do not, and recovery never forces unauthorized mutations | Confirmed | `docs/DESIGN-WORKSPACE-ACCESS.md` §9; ARCH §9.0 |

## 3. Amendment log

| Date | ADR | Change | Approval |
|---|---|---|---|
| 2026-11-25 | ADR-0002 | Note identity clarified: internal ID + path; front matter optional; no file writes | Project owner |
| 2026-11-25 | ADR-0003 | Amendment 1: journal location in application data directory | Project owner |
| 2026-11-25 | ADR-0003 | Amendment 2: explicit states, recovery rules, compaction deferred | Project owner |
| 2026-11-25 | ADR-0005 | Amendment 1: lexical-first validation, relative paths, read-only workspaces | Project owner |
| 2026-11-25 | ADR-0007 | Amendment 1: trash outside workspaces | Project owner |
| 2026-11-25 | ADR-0007 | Amendment 2: Windows/POSIX cross-volume and durability differences | Project owner |
| 2026-11-25 | ADR-0014 | Scope clarification: remains Proposed; not a v1.0 abstraction | Project owner |
| 2026-11-25 | ADR-0009 | Amendment 1: one-writer policy and Stage A exception | Project owner |
| 2026-11-25 | ADR-0001 | **Amendment 1**: `internal/pathkey` added to the layout; pnpm + `pnpm-lock.yaml`; Go 1.25 floor restated | Project owner |
| 2026-11-25 | ADR-0002 | **Amendment 2**: `path_key_hash` identity, identity profiles, collision comparison, 8.3/reparse rules, ID volatility, DELETE-ordered rebuild | Project owner |
| 2026-11-25 | ADR-0003 | **Amendment 3**: save spill, per-operation recovery matrices, idempotent index application, damaged tail/checkpoint, quarantine preservation | Project owner |
| 2026-11-25 | ADR-0005 | **Amendment 2**: root vs API-path validators, Go 1.25 floor, two roots, no prefix containment, Windows 8.3/junction policy | Project owner |
| 2026-11-25 | ADR-0006 | **Amendment 1**: `--no-optional-locks`, `GIT_OPTIONAL_LOCKS=0`, verification of unchanged `.git` state | Project owner |
| 2026-11-25 | ADR-0007 | **Amendment 3**: crash-safe publication protocol, same/cross volume, platform durability, safe fallback, restore | Project owner |
| 2026-11-25 | ADR-0008 | **Amendment 1**: `migrate down` removed from the CLI; fixture replaces it | Project owner |
| 2026-11-25 | ADR-0014 | Supersession notice: original Decision text marked superseded for scope; status stays `Proposed` | Project owner |
| 2026-11-28 | ADR-0001 | Amendment 2: [MySQL 8.4 LTS approved](adr/0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28) for Gate B and initial v1.0 | Project owner |
| 2026-11-28 | ADR-0008 | Amendment 2: [Migration state handling](adr/0008-migrations-and-degraded-startup.md#amendment-2--migration-state-handling-2026-11-28) approved | Project owner |
| 2026-11-28 | ADR-0002 | Amendment 3: [Versioned path folding](adr/0002-filesystem-authority.md#amendment-3--versioned-path-folding) | Project owner adopted recommendation |
| 2026-11-28 | ADR-0006 | Amendment 2: [Git workspace scope](adr/0006-git-read-only.md#amendment-2--git-workspace-scope) | Project owner adopted recommendation |
| 2026-11-28 | ADR-0007 | Amendment 4: [Final destructive boundary](adr/0007-trash-and-restore.md#amendment-4--final-destructive-boundary) | Project owner adopted recommendation |
| 2026-11-28 | ADR-0004 | Amendment 1: [Local rendering boundary](adr/0004-security-architecture.md#amendment-1--local-rendering-boundary) | Project owner adopted recommendation |
| 2026-11-28 | ADR-0010 | Amendment 1: [Local state and release baseline](adr/0010-local-runtime-and-packaging.md#amendment-1--local-state-and-release-baseline) | Project owner adopted recommendation |

No new ADR was created. Numbering, titles and historical decision text are preserved; every
change above is an appended, dated amendment.

## 4. ADR status distribution

| Range | Status | Count |
|---|---|---|
| ADR-0001 … ADR-0009 | Accepted | 9 |
| ADR-0010 … ADR-0011 | Accepted | 2 |
| ADR-0012 … ADR-0014 | Proposed | 3 |
| **Total** | | **14** |

ADR-0014 remains `Proposed`. Its **status is unchanged**; only its internal wording is marked
superseded by its own scope clarification. No ADR moved between Accepted and Proposed in this
pass.

See the [ADR index](adr/README.md) for the current amendment status of each decision.

## 5. Review findings and dispositions

The Codex engineering review of the Gate A set raised three critical, six major and three minor
findings. Each is closed by a document change or by a recorded decision; nothing is closed by
deferral alone.

| ID | Finding | Disposition | Evidence |
|---|---|---|---|
| C1 | Database path identity relied on path strings and MySQL collation | **Fixed** | ADR-0002 Amd 2; DATABASE §3, §5, §7; S11, S12 |
| C2 | Journal recovery was not operation-specific; index application not idempotent | **Fixed** | ADR-0003 Amd 3; DATABASE §11; ARCH §9; S13, S14 |
| C3 | Trash publication not proven crash-safe; fsync equivalence assumed | **Fixed** | ADR-0007 Amd 3; ARCH §9; DESIGN §9; S15, S16 |
| M1 | Identity/rebuild semantics inconsistent across documents | **Fixed** | DATABASE §3.7, §6, §7; ADR-0002 Amd 2 §9–§11; S12 |
| M2 | Windows path semantics and Go baseline unspecified; prefix containment possible | **Fixed** | ADR-0005 Amd 2; DESIGN §2.1, §3; S17, S18 |
| M3 | Gate B verification contract incomplete (npm, `migrate down`, fixtures, session tests, assets, PowerShell, skips) | **Fixed** in R-2, with follow-up fixes in §5.1 | PLAN §5–§7; ADR-0008 Amd 1; S20, S21 |
| M4 | Runtime workspace permissions undefined for mutations | **Fixed** | DESIGN §9; ARCH §9.0; S22 |
| M5 | MySQL setup lacked Docker/Windows split and a recovery sequence | **Fixed** | LOCAL-MYSQL-SETUP §1–§7 |
| M6 | Git status could write `.git/index` | **Fixed** | ADR-0006 Amd 1; PLAN row 27; S19 |
| N1 | ADR-0014 wording implied a v1.0 deliverable | **Fixed** | ADR-0014 supersession notice and wording disposition; ARCH §5 |
| N2 | Security-model permission summary diverged from `AGENTS.md` | **Fixed** | SECURITY-MODEL §8; AGENTS §1.1, §4 |
| N3 | PRD and DATABASE disagreed on search-engine maturity | **Fixed** | PRD §7, §10; DATABASE §8 (both `Proposed`) |

### 5.1 Gate A follow-up review (2026-11-27)

DeepSeek Harness provided a read-only review. Its report gave a pre-change tree SHA-256 of
`6b9dea47d4dd96185b8232f0bd91f3b5ad77b3bf80bbcafea9150ca507edc6c3` for 28 files.
Codex applied the document changes below. Owner approval was pending at the time of this review.

| ID | Severity | Finding and disposition | Evidence | Owner | State |
|---|---|---|---|---|---|
| F-2026-11-27-01 | Major | The session test disallowed its own issuing header. The revised contract allows the value in the single issuing `Set-Cookie` and checks the other headers, body, and built SPA. | [PLAN §7.5](PLAN-PHASE0.md#75-session-non-disclosure-verification-row-23), [SECURITY §4](SECURITY-MODEL.md#4-local-mode-controls) | Codex | Fixed |
| F-2026-11-27-02 | Major | The schema fixture assumed a later production migration, and the mid-index failure fixture exercised startup rejection. F2 now uses a reachable empty database, with a unit case for an older applied version. Mid-index failure is a Phase 1 case. | [PLAN §7.1](PLAN-PHASE0.md#71-fixtures-and-execution-order-m3), [Phase 1 verification](DESIGN-WORKBENCH.md#phase-1-verification-candidates) | Codex | Fixed |
| F-2026-11-27-03 | Minor | Recovery and verification mixed commands from different phases. F3 tests the Gate B migration and health path. The MySQL guide separates the Phase 1 index rebuild, and the schema-pending banner uses `devknowledge migrate up`. | [PLAN §7.1](PLAN-PHASE0.md#71-fixtures-and-execution-order-m3), [MySQL §6.1](LOCAL-MYSQL-SETUP.md#61-gate-b-connection-and-migration-verification), [ARCH §8](ARCHITECTURE.md#8-runtime-states) | Codex | Fixed |
| F-2026-11-27-04 | Major | The audit had no database metadata result. Both read-only checks passed on the selected Docker instance. The table query returned zero rows and the count remained zero after restart. | [PLAN §11.1](PLAN-PHASE0.md#111-gate-a-database-evidence) | Codex | Fixed |

### 5.2 Feasibility review (2026-11-27)

IDs in this section are qualified by the feasibility review (`FA-B-*`, `FA-M-*`). The
review's 28-file pre-change manifest SHA-256
`257705dad79c71d5361598479a713bfc11f15ed0aa32718db554811637015cf7` was reproduced with the
document-manifest procedure in [AGENTS.md](../AGENTS.md#3-deepseek-harness-review-protocol).
The earlier 11-27 review in §5.1 remains a separate evidence record. A fixed documentation
finding records a coherent design. Runtime correctness requires the named tests.

The local `pnpm --version` probe returned `11.25.0`. Frontend package compatibility and the
fresh-build sequence still require the Gate B verification.

| ID | Severity | Disposition and evidence | Owner | State |
|---|---|---|---|---|
| FA-B-01 | blocking | The owner agreed on 2026-11-28 to proceed with the available evidence. The [historical evidence table](#historical-november-25-evidence) records the accepted gaps and what remains unverified for each finding. | Owner | accepted-risk |
| FA-B-02 | blocking | The owner [approved MySQL 8.4 LTS](adr/0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28) on 2026-11-28. The 8.0 check remains historical preflight evidence. Gate B will verify the 8.4 environment. | Owner | fixed |
| FA-B-03 | blocking | [Database search design](DATABASE.md#8-search-design-n3) covers filename, title, tags and body, including the short-term fallback and field snippets. Engine selection and measured performance remain in P1-SEARCH-01/02. | Codex | fixed |
| FA-B-04 | blocking | [Rebuild](DATABASE.md#71-steps) publishes rows, profile, fold version, and generation in one transaction, with snapshot-consistent reads. Verify interruption boundaries in P1-INDEX-02. | Codex | fixed |
| FA-M-01 | major | [Index freshness](DESIGN-LOCAL-DATA.md#3-index-freshness) adopts startup scans, watcher hints, periodic reconciliation, and visible pending state. Verify convergence and tune cadence in P1-SEARCH-02. | Codex | fixed |
| FA-M-02 | major | [Writer exclusion](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes) requires one writer per canonical app-data instance and makes mutating maintenance exclusive. Verify platform locks in P1-WRITE-01. | Codex | fixed |
| FA-M-03 | major | [Local data](DESIGN-LOCAL-DATA.md#1-application-data) uses a private versioned JSON catalog, durable draft records, version-aware replacement, and backup. Verify publication, permissions and recovery in P1-APP-01. | Codex | fixed |
| FA-M-04 | major | [Rendering policy](SECURITY-MODEL.md#local-markdown-rendering) defines shared inert fallbacks, CSP and network behavior. Verify the actual bundle and content fixtures in P1-RENDER-01. | Codex | fixed |
| FA-M-05 | major | [Filesystem design](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes) requires preserving external edits at the destructive boundary or refusing the operation. Verify supported primitives and metadata in P1-WRITE-02 and P1-TRASH-01. | Codex | fixed |
| FA-M-06 | major | [Portability](PRD.md#8-non-functional-requirements) adopts Windows 11 for initial release and keeps tagged placeholders unavailable. Verify native tag and mount classification in P1-FS-01. | Owner / Codex | fixed |
| FA-M-07 | major | [Path identity](DATABASE.md#33-identity-profiles-case-and-unicode) uses a versioned encoding and blocks mismatched metadata. P1-FS-02 still selects and validates the exact fold table on real volumes. | Codex | fixed |
| FA-M-08 | major | The approved [migration handling](DATABASE.md#9-migrations-m3) defines clean pending, dirty, and newer schema behavior. Runtime verification remains due in Gate B row 13 and P1-MIG-01. | Codex | fixed |
| FA-M-09 | major | [Derived metadata limits](DATABASE.md#5-conventions) distinguish display truncation from identity preservation. Verify oversized values in P1-META-01. | Codex | fixed |
| FA-M-10 | major | [Git scope](adr/0006-git-read-only.md#amendment-2--git-workspace-scope) permits only eligible registered worktree roots. Verify typed unavailability, scope and unchanged state in P1-GIT-01. | Owner / Codex | fixed |
| FA-M-11 | major | [Gate B automation](PLAN-PHASE0.md#76-verification-runner-and-optional-ci) and [Phase 1 evidence](PLAN-PHASE1.md#4-automation-and-completion-evidence) use repeatable local checks. Hosted CI is deferred. Implementation and results remain due in each phase. | Codex | fixed |
| FA-M-12 | major | [Phase 1 sequence](PLAN-PHASE1.md#1-delivery-slices) and initial Windows 11 scope are defined. Estimate effort only after prototype evidence. The release date is unscheduled. | Codex / Owner | fixed |
| FA-M-13 | major | [Review protocol](../AGENTS.md#3-deepseek-harness-review-protocol) and [Gate B verification](PLAN-PHASE0.md#76-verification-runner-and-optional-ci) use a clean manifest-verified export when Git metadata is absent. Repository initialization and commits are deferred. | Owner / Codex | fixed |
| FA-M-14 | major | [Review policy](../AGENTS.md#4-gemini-desktop-review-protocol) explicitly assigns the full Gate A set to local owner review and the allowlisted subset to Gemini. | Codex | fixed |

#### Historical November 25 evidence

On 2026-11-28, the project owner agreed to proceed using the available evidence for `FA-B-01`
(“按照现有的即可”). The repository and the three audit excerpts supplied by the owner record
the remediation authorization, subsequent reviews, and some design changes. The original report,
original severities, and complete closure records remain unavailable in those sources.

Review of the current baseline can proceed from the current documents and recorded verification
plans. The dispositions below apply to the missing historical evidence. Original closure and
technical verification retain their own status.

| Historical ID | Available evidence and remaining gap | Original closure | Evidence disposition |
|---|---|---|---|
| F-2026-11-25-01 | [Remediation authorization](../AGENTS.md#12-stage-a-exception-recorded) names the batch. The item-specific finding and disposition are unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-02 | [Workspace access design §8](DESIGN-WORKSPACE-ACCESS.md#8-responsibilities-in-phase-1-f-2026-11-25-02) records the service, journal, and fsroot boundaries. The original finding and review result are unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-03 | [Remediation authorization](../AGENTS.md#12-stage-a-exception-recorded) names the batch. The item-specific finding and disposition are unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-04 | [ADR-0003 Amendment 2](adr/0003-reconciliation-journal.md#amendment-2--2026-11-25) links the item to journal implementation details. The original disposition is unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-05 | [Remediation authorization](../AGENTS.md#12-stage-a-exception-recorded) names the batch. The item-specific finding and disposition are unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-06 | [ADR-0007 Amendment 2](adr/0007-trash-and-restore.md#amendment-2--2026-11-25) and [Amendment 3](adr/0007-trash-and-restore.md#amendment-3--2026-11-25) specify cross-volume publication and durability. The original review result is unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-07 | [ADR-0005 Amendment 1](adr/0005-workspace-registration-and-containment.md#amendment-1--2026-11-25) and the [workspace access design](DESIGN-WORKSPACE-ACCESS.md#read-only-workspaces-f-2026-11-25-07) specify read-only access. The original review result is unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-08 | [Remediation authorization](../AGENTS.md#12-stage-a-exception-recorded) names the batch. The item-specific finding and disposition are unavailable. | unverified | `accepted-risk` |
| F-2026-11-25-09 | [ADR-0003 Amendment 2](adr/0003-reconciliation-journal.md#amendment-2--2026-11-25) and [DATABASE §11.10](DATABASE.md#1110-compaction) record deferral of aggressive compaction. The original review result is unavailable. | unverified | `accepted-risk` |

### 5.3 Second feasibility review (2026-11-27)

The audit's 30-document hash `563169079d3bc80a1ac984ebfdc47ba62ee0c339a657bf63d363f21c004c9f27`
matched the tree before this remediation. The exact reviewed path set, before/after hashes,
and local document diff are recorded alongside the frozen snapshots. They are separate from
the Gemini upload allowlist.

[Before manifest](../review-evidence/2026-11-27-second-review/before.json) ·
[After manifest](../review-evidence/2026-11-27-second-review/after.json) ·
[Document diff](../review-evidence/2026-11-27-second-review/changes.diff).

Local probes with network disabled returned `pnpm --version` = `11.25.0`,
`corepack --version` = `0.35.0`, and `corepack pnpm --version` = `12.23.0`. These observations
describe different launchers. B4 will pin the chosen version and record the invocation.

| ID | Severity | Disposition and evidence | Owner | State |
|---|---|---|---|---|
| N-01 | blocking | The [runbook](LOCAL-MYSQL-SETUP.md) reflects the MySQL 8.4 LTS decision and records the separate 8.0 preflight instance. Gate B will verify the recorded 8.4 release, connection and migration. | Owner | fixed |
| N-02 | major | The owner approved [ADR-0008 Amendment 2](adr/0008-migrations-and-degraded-startup.md#amendment-2--migration-state-handling-2026-11-28) on 2026-11-28. The product, architecture, deployment, and test documents use the confirmed behavior. | Owner / Codex | fixed |
| N-03 | major | [Portability](PRD.md#8-non-functional-requirements) excludes tagged placeholders for the initial release. P1-FS-01 verifies the behavior. A future scope expansion requires evidence and approval. | Owner / Codex | fixed |
| N-04 | major | [ADR-0007 Amendment 4](adr/0007-trash-and-restore.md#amendment-4--final-destructive-boundary) applies the rule to live execution and replay. Verify the platform primitive in P1-WRITE-02 and P1-TRASH-01. | Codex | fixed |
| N-05 | major | [ADR-0002 Amendment 3](adr/0002-filesystem-authority.md#amendment-3--versioned-path-folding) adopts `FOLD_VERSION` in v2. P1-FS-02 verifies exact implementation and reference recovery. | Codex | fixed |
| N-06 | major | [Gate B §7.6](PLAN-PHASE0.md#76-verification-runner-and-optional-ci) chooses the local versioned verification runner. Hosted CI is deferred. Code and results are Gate B work. | Codex | fixed |
| N-07 | major | [Gate B §7.6](PLAN-PHASE0.md#76-verification-runner-and-optional-ci) defines clean source evidence for a Git checkout or manifest-verified export. Use the export path for the current baseline and defer repository initialization. | Codex | fixed |
| N-08 | major | [AGENTS §3](../AGENTS.md#3-deepseek-harness-review-protocol) distinguishes the review set from upload permissions. This section records the manifest pair and diff for the exact reviewed document set. | Codex | fixed |
| N-09 | major | [MySQL §§3–5](LOCAL-MYSQL-SETUP.md#3-create-database-and-user) use the selected loopback port and specify the TCP peer check and `CURRENT_USER()` validation. The eventual application grant is exercised in Gate B. | Codex | fixed |
| N-10 | minor | [Phase 1 slices](PLAN-PHASE1.md#1-delivery-slices) distinguish partial scenarios and include P1-D before the complete release suite. | Codex | fixed |

On 2026-11-28, the owner accepted the historical evidence gap in `FA-B-01` and resolved
`FA-B-02` by approving MySQL 8.4 LTS. The owner signed Gate A for the root-only Git
baseline on 2026-11-28. See the [approval record](../review-evidence/2026-11-28-gate-a/approval.json).

## 6. Out-of-scope confirmations

This remediation is documentation only. No application code, Go module, `package.json`,
migration, database object, Git operation, cloud code, connector or synchronization code was
created or changed.

## 7. v1.0 决策与验收总表

2026-11-28，项目负责人要求按推荐方案定稿。下表汇总本轮收口结果，并列出此前已确认且影响交付的决定。
「已定」表示文档已有约定。测试编号指向待运行用例。`fixed` 表示文档发现已处理，运行结果由对应阶段记录。

| 事项 | 状态 | 首版决定 | 验收与证据 | 依据 |
|---|---|---|---|---|
| 本地部署和工具链 | 已定，Gate B 验证 | Windows 主机运行内嵌 Vue 的单 Go 二进制，应用只监听回环地址。MySQL 8.4 LTS 使用本地 Docker 独立实例和新数据卷。 | Gate B B1–B5，记录镜像标签或摘要、实际 Go / Node / pnpm 版本、连接、迁移和干净构建 | [本地运行 ADR](adr/0010-local-runtime-and-packaging.md) · [部署指南](LOCAL-MYSQL-SETUP.md) |
| 迁移和只读启动 | 已定，Gate B / Phase 1 验证 | 启动无 DDL。干净未迁移或落后提示手动迁移，失败遗留提示诊断及修复或重建，版本超前提示兼容程序。降级保留阅读和已有草稿，暂停写入。 | Gate B 第 10–13 行、`P1-MIG-01`。核对健康原因、写入拒绝和迁移元数据 | [迁移 ADR](adr/0008-migrations-and-degraded-startup.md#amendment-2--migration-state-handling-2026-11-28) · [运行状态](ARCHITECTURE.md#8-runtime-states) |
| Git 范围 | 已定，Phase 1 验证 | 可选、只读，仅允许注册根等于工作树根且仓库目录、公共目录和对象存储均在根内。其他情况返回原因，笔记照常使用。 | `FR-7`、`AC-07`、`P1-GIT-01`。覆盖子目录、外置元数据、Git 缺失、仓库选择及状态不变 | [Git ADR](adr/0006-git-read-only.md#amendment-2--git-workspace-scope) |
| 支持平台和占位文件 | 已定，Windows 11 x64 首版基线已签收 | Windows 11 x64 为首版发布基线，Linux 用于补充工程验证。reparse、离线或需召回的条目保持不可用。Windows 10、macOS、Linux 的正式支持延后。 | `P1-FS-01` 原型覆盖 junction、8.3、离线云占位和 bind mount。Owner 于 2026-12-02 关闭 `P1-RELEASE-01`。 | [PRD 非功能要求](PRD.md#8-non-functional-requirements) · [签收记录](../review-evidence/2026-12-02-p1-release/approval.json) |
| 路径身份和索引重建 | `accepted`，Owner 于 2026-12-02 正式签收 Amendment 4 | `dk.pathkey.v2` 区分卷表与系统表。仅在已确认的本地 NTFS、全目录大小写不敏感、非提权进程打开卷表被拒时使用系统表。不同拼写的同键写入需要 FileID 核对。来源切换触发重建。 | 正式二进制已通过非提权 Windows 和 Docker MySQL 8.4.13 的 AC-01 搜索复验。 | [路径 ADR Amendment 4](adr/0002-filesystem-authority.md#amendment-4--non-elevated-windows-ntfs-confirmation) · [签收记录](../review-evidence/2026-12-02-p1-release/approval.json) |
| AC-07 原生缺失 Git | `accepted-risk`，Owner 于 2026-12-02 正式签收 | 本机已安装受信任 Git 2.54.0.windows.1，且 Windows Sandbox 未启用。保留 Windows 上 Program Files 固定查找策略。 | 正式版记录 `trusted_git_present`。Go HTTP 双路由和 Edge 模拟缺失 Git 界面均通过。 | [最终 release JSON](../review-evidence/2026-12-02-p1-release/release-replay.json) · [签收记录](../review-evidence/2026-12-02-p1-release/approval.json) |
| Step 7B 发布复验 | `approved`，Owner 于 2026-12-02 正式签收并关闭 `P1-RELEASE-01` | 签收 Amendment 4 和 AC-07 `accepted-risk`。本轮接受工作区已安装依赖下的前端类型检查与构建，以及 Go 测试和 vet 实库结果。`pnpm install --frozen-lockfile` 因 store 锁权限被拒未重跑，`go test -race` 因缺少 `gcc` 未重跑。 | Docker MySQL 8.4.13 最终五项复验通过，含恢复后 Escape 焦点回到 Trash。正式二进制 SHA-256 `d401a8cb33a1615e26fc4c6561bfd176213af26f914f738dbb7228fd7835c645`，夹具 SHA-256 `c3cc186407b0d249aac9b10133cb99dd10a232165bb8910339d9d4676184d92c`。 | [最终发布证据](../review-evidence/2026-12-02-p1-release/REPORT.md) · [签收记录](../review-evidence/2026-12-02-p1-release/approval.json) |
| 进程写入排他 | 已定规则，锁原语已实测 | 每个应用数据实例只允许一个写入者。`serve` 与变更型维护命令互斥。Windows 验证 `LockFileEx`，Linux 验证 `flock`。 | `P1-WRITE-01` 原型通过进程争用、异常退出和锁重获。服务与维护命令接入后复验。 | [本地数据 §2](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes) · [原型证据](../review-evidence/2026-11-30-p1a-probes/REPORT.md) |
| 保存、重命名和回收站 | 已定规则，待平台原型 | 最后破坏性操作必须保护当前文件或保留被替换的字节。现场执行与重放使用相同规则。不满足时返回 `E_DURABILITY_UNVERIFIED` 并保留证据。首版保留可恢复回收站条目。 | `P1-WRITE-02`、`P1-INDEX-01`、`P1-TRASH-01`。覆盖外部写入、崩溃、跨卷、恢复冲突 | [回收站 ADR](adr/0007-trash-and-restore.md#amendment-4--final-destructive-boundary) · [本地数据 §2](DESIGN-LOCAL-DATA.md#2-writer-exclusion-and-filesystem-changes) |
| 本地数据与草稿 | 已定，Phase 1 验证 | 私有版本化 JSON 管理工作区、项目、绑定和规则。草稿存路径、基版本及暂存图片，保留到对应版本成功保存或明确丢弃。置换式发布并保留可恢复备份。 | `P1-APP-01`、`P1-MIG-01`。覆盖断电边界、并发旧版本、私有权限、恢复及降级 | [本地数据 §1](DESIGN-LOCAL-DATA.md#1-application-data) |
| Markdown 与图片 | 已定，Phase 1 验证 | 阅读和预览共用渲染器。原 HTML、作者附带的 SVG 和远程图片显示惰性替代。图片首版用静态 PNG、JPEG、WebP，每张最多 10 MiB、每轴最多 4,096 像素。先发布图片，再保存引用它的 Markdown。 | `AC-02`、`P1-RENDER-01`、`P1-EDIT-01`。覆盖限制、跨目录、失败恢复、CSP 和网络请求 | [渲染安全](SECURITY-MODEL.md#local-markdown-rendering) · [保存与附件设计](DESIGN-WORKBENCH.md#3-save-draft-and-conflict-flow) |
| 界面与文档会话 | 已定初始方案，待 UI 验证 | 保留工作台、真实目录树、文章目录、三种预览、原主题与快捷键。以已有 1,200 / 960 / 880 CSS 像素阈值起步，按实测验证可用性。 | `AC-01`–`AC-04`、`P1-EDIT-01`。覆盖焦点、对比度、窗口阈值和状态恢复 | [工作台设计](DESIGN-WORKBENCH.md#1-page-structure-and-entry-points) |
| 项目、规则与导出 | 已定，Phase 1 验证 | 项目 ID 稳定。绑定切换时原子校验快捷入口。绑定目录作为 `AGENTS.md` 建议放置位置，只导出手选范围内相对引用，复制和下载使用同一份 Markdown。 | `AC-05/06`、`P1-PROJECT-01`。覆盖旧版本提交、绑定变化、特殊字符和现有文件保护 | [项目与规则设计](DESIGN-WORKBENCH.md#6-project-and-rule-endpoints) |
| 搜索引擎与性能 | 已定验证顺序，待实测定版 | MySQL InnoDB ngram 加字面匹配为第一实现，保留单字和混合中英文覆盖。覆盖或性能失败时比较派生 token 表。 | `P1-SEARCH-01/02`。四字段、权限、片段和 10,000 篇数据，仍按冷索引小于 60 秒、验收查询小于 300 毫秒验证 | [数据库搜索](DATABASE.md#8-search-design-n3) |
| 索引新鲜度 | 已定，待测试与调参 | 启动扫描，监听作为提示，溢出和遗漏靠重扫收敛。目录离线或扫描不完整时保留上次索引，显示待更新。 | `P1-SEARCH-02`、`P1-INDEX-02`。验证变更收敛、MySQL 恢复并测出扫描周期 | [索引新鲜度](DESIGN-LOCAL-DATA.md#3-index-freshness) |
| 自动验证与审阅 | 已定，分阶段实现 | Gate B 用版本化本地验证器，当前采用带清单的干净导出。Phase 1 补单元、集成、Playwright Chromium 系统测试、故障与回归。托管 CI 和仓库初始化延后。 | Gate B 退出矩阵、`P1-RELEASE-01`。保留原命令、平台、产物和可复验结果 | [Gate B 验证](PLAN-PHASE0.md#76-verification-runner-and-optional-ci) · [Phase 1 验证](PLAN-PHASE1.md#4-automation-and-completion-evidence) |
| 首版延期项 | 延后 | 工作区移除界面、项目删除、手动清空回收站和自动过期、独立标签编辑器、更多语言、安装器和自动更新。基础键盘操作和对比度仍验收。 | 审核首版界面和 PRD 范围 | [PRD 非目标](PRD.md#5-non-goals) |
| 云端与同步 | Phase 2 | 保留本地优先方向。云主机、身份服务、设备连接器、对象存储与同步仍按 Phase 2 单独设计，ADR-0012–0014 维持 Proposed。 | 未来阶段评估与验收 | [阶段范围](PRD.md#6-phases) · [ADR 索引](adr/README.md) |
| 历史审计与签核 | Gate A 与 Gate B 已批准，Phase 0 完成。 | 2026-11-25 原始结案仍不可核验，`FA-B-01` 的证据缺口已由负责人接受。2026-11-28 负责人批准 Git 仅限仓库根的基线并启动 Gate B。 | DSH 只读审阅通过，负责人从干净导出复验后于 2026-11-30 批准 Gate B。Phase 1 排期在原型证据齐备时估算。 | [历史记录](#historical-november-25-evidence) · [Gate B 签核](../review-evidence/2026-11-28-gate-b/approval.json) |
