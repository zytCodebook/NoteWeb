# DevKnowledge — Phase 0 Plan

| Field | Value |
|---|---|
| Document | Phase 0 Implementation Plan |
| Version | 1.8 (migration state verification) |
| Date | 2026-11-28 |
| Status | Gate A approved on 2026-11-28. Gate B approved on 2026-11-30. Phase 0 complete. |

## Decision status vocabulary

- **Confirmed** — approved (accepted ADR). **Proposed** — awaiting approval.
- **Deferred** — direction accepted, not implemented here.

## 0. Phase and gate terminology

| Term | Meaning |
|---|---|
| Phase 0 | This plan: Gate A (documents) and Gate B (engineering bootstrap) |
| Phase 1 / Initial v1.0 | Local workbench: knowledge management, Markdown reading and editing, lightweight project center, and rule export |
| Phase 2 / Future hybrid | Cloud, connector, devices, sync |

The [PRD](PRD.md#7-functional-requirements) defines the v1.0 requirements and
[product acceptance scenarios](PRD.md#91-v10-product-acceptance). The
[workbench design](DESIGN-WORKBENCH.md) and [Phase 1 plan](PLAN-PHASE1.md) cover
product implementation and verification. This plan covers the Phase 0 engineering bootstrap.

## 1. Purpose

Phase 0 produces two things and nothing else: an approved documentation baseline
(**Gate A**) and a verifiable engineering bootstrap (**Gate B**). No product features, no
workspace access, no connector, no cloud deployment, no synchronization.

## 2. Gates

**Gate A must be approved before any Gate B work begins.** Gate B starts only on explicit
owner approval of the Gate A document set.

| Gate | Content | Owner decision |
|---|---|---|
| A — Documentation baseline | PRD, architecture, database, ADRs, security model, AGENTS.md, Phase 0 plan, workspace-access design, decision ledger, MySQL setup, README, `.gitignore` | Approve / request changes |
| B — Engineering bootstrap | Go module, Vue app, MySQL integration, HTTP server, tests, security verification | Approve / request changes |

## 3. Gate A deliverables

| ID | File | Content | Acceptance |
|---|---|---|---|
| A1 | `docs/PRD.md` | Scope, personas, phases, functional and non-functional requirements, v1.0 product acceptance | Every requirement maps to a phase, non-goals are explicit, and acceptance scenarios reference requirement IDs |
| A2 | `docs/ARCHITECTURE.md` | Trust domains, modes, components, dependency rule, flows, failure modes, app data layout | Every confirmed decision traceable; deferred items labelled |
| A3 | `docs/DATABASE.md` | Derived-index invariant, path identity, logical schema, rebuild, journal-derived state | "No fact only in MySQL" stated; no cloud schema designed |
| A4 | `docs/adr/0001…0014` | 11 accepted, 3 proposed | Statuses and counts match §4 |
| A5 | `docs/SECURITY-MODEL.md` | Threats, controls, session flow, residual risks, verification checklist | Each mode has controls and stated residual risk |
| A6 | `AGENTS.md` | Roles, writing authorization, Stage A exception, review protocol | One-writer policy and exception recorded |
| A7 | `docs/DESIGN-WORKSPACE-ACCESS.md` | Registration, root and API-path validation, runtime authorization, test matrix | Implementation explicitly deferred |
| A8 | `docs/DECISION-LEDGER.md` | D1–D13 and S1–S22 mapped to ADRs and status | Every confirmed decision traceable |
| A9 | This plan | Gates, tasks, acceptance, executable verification | Every verification item names a command or test |
| A10 | `README.md`, `.gitignore` | Orientation, doc map, planned commands, toolchain floor | A newcomer can navigate without ADRs |
| A11 | `docs/LOCAL-MYSQL-SETUP.md` | Local MySQL setup for Docker and Windows native | A developer can prepare and verify the documented database version |

### Gate A acceptance criteria

1. All eleven deliverables exist and are mutually consistent.
2. Decision statuses (Confirmed / Proposed / Deferred) appear in every substantive document.
3. ADR status distribution is 11 accepted, 3 proposed — no proposed ADR is described as
   approved, and no accepted ADR is described as proposed.
4. No application code, Go module, `package.json`, migration, or project database table exists.
   Record database evidence using [§11.1](#111-gate-a-database-evidence).
5. No document references a command the CLI does not define.
6. Owner has reviewed and explicitly approved the set.

## 4. ADR status distribution (authoritative)

| Range | Status | Count |
|---|---|---|
| ADR-0001 … ADR-0009 | Accepted | 9 |
| ADR-0010 … ADR-0011 | Accepted (new) | 2 |
| ADR-0012 … ADR-0014 | Proposed | 3 |
| **Total** | | **14** |

The [ADR index](adr/README.md) records the current amendments. ADR-0014 remains **Proposed**.
Its original decision text is superseded by its own scope clarification.

[The v1.0 decision table](DECISION-LEDGER.md#7-v10-决策与验收总表) indexes accepted amendments
and their pending verification. The ADR count remains 11 Accepted and 3 Proposed.

## 5. Toolchain baseline

| Tool | Baseline | Why |
|---|---|---|
| Go | API floor **1.25**, supported toolchain **1.26 or 1.27** as of this review | Keep `go 1.25` as the API compatibility floor. Build and test with a patched supported release. See [Go release policy](https://go.dev/doc/devel/release). |
| Node.js | Supported LTS, reference environment 24 LTS | Record the installed version and validate compatibility with the selected Vite release. See [Node.js release status](https://nodejs.org/en/about/previous-releases). |
| **pnpm** | 9 or newer | Verify with `pnpm --version`. Provision it if missing. |
| MySQL | MySQL 8.4 LTS, [owner-approved](adr/0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28) | Record the exact 8.4 release or image digest for Gate B. The 8.0.46 result documents the earlier Gate A preflight. |

### Package manager (M3)

pnpm is mandatory. The repository commits **`pnpm-lock.yaml`** and no other lockfile.

- `package-lock.json`, `yarn.lock`, `bun.lockb` and `bun.lock` must be absent. A
  verification row checks this.
- `npm ci` is **not** a supported command and no document may use it.
- In B4, choose a pnpm release compatible with the Node/Vite baseline and pin its exact
  version in the frontend `package.json` `packageManager` field. Record the executable or
  Corepack invocation and resolved version in verification. Use `corepack pnpm --version`
  if Corepack is the selected launcher. Install and verify against the recorded version.
- Install: `pnpm install --frozen-lockfile`, which fails if `pnpm-lock.yaml` disagrees with
  `package.json` — the reproducibility guarantee that `npm ci` was being credited with.

## 6. Gate B tasks

The owner approved Gate A and the MySQL 8.4 LTS baseline on 2026-11-28. See [§11](#11-approval-record).
The [feasibility review](DECISION-LEDGER.md#52-feasibility-review-2026-11-27) records the
current decision status and the document findings.

| ID | Task | Acceptance |
|---|---|---|
| B1 | Go module (1.25 API baseline, `go 1.25.11` for dependencies), config loader, logging, `MODE` validation, `os.Root` API assertion | `go build ./...`, `go vet ./...` clean; `MODE=cloud` exits non-zero with "unsupported in this build"; invalid config fails actionably; compile-time assertion references every required `os.Root` method; `go doc os.Root` evidence recorded |
| B2 | Gin server, `GET /healthz`, `GET /api/session`, embedded UI serving, security middleware | Health returns `status: ok`; `MODE=cloud` rejected; Host validated; `Origin` required on state-changing requests (missing or mismatched → 403); session endpoint Origin tests pass (§7 rows 16–19); CSRF double-submit enforced; cookie attributes verified; session value appears only in its issuing `Set-Cookie`; reserved paths return 404 before SPA fallback |
| B3 | GORM connection, first migration for `app_meta`, `migrate` command, degraded startup | The migration tool manages `schema_migrations`. Verify the application account, driver, charset and collation on the recorded MySQL 8.4 LTS instance. Verify the read-only startup and recovery reason from [ADR-0008 Amendment 2](adr/0008-migrations-and-degraded-startup.md#amendment-2--migration-state-handling-2026-11-28) in §7 rows 10–13. Startup applies no DDL. |
| B4 | Vue 3 + TS + Vite + Element Plus scaffold, router, health widget | `pnpm install --frozen-lockfile`, `pnpm run type-check`, `pnpm run build` clean; widget shows live health; dev proxy works |
| B5 | Embedded asset integration | Production binary serves the built SPA from `go:embed` from a directory without `web/dist`. The checks verify status, content type, and asset bytes (§7 row 25 and §7.4) |
| B6 | Automated tests | Unit tests for config, middleware, health, reserved paths, session cookies; DB fixtures in §7.1; hardcoded-secret scan; DB integration tests skip by documented rule (§7.2) |
| B7 | Verification runner and Gate B report | A versioned runner executes the scriptable Gate B checks from a clean source tree on Windows and POSIX. Record the source identity, runtime versions, outputs and signed manual observations for the remaining checks. See §7.6. |

### Session issuance (B2)

`GET /api/session` is the only bootstrap endpoint:

1. Validates `Host` always; validates `Origin` when present; uses `Sec-Fetch-Site`
   (`same-origin` or `none`) as an additional signal; a `cross-site` value is rejected.
2. Issues exactly one `dk_session` in its own `Set-Cookie` (`HttpOnly`, `SameSite=Strict`, `Path=/`).
3. Issues `dk_csrf` (readable by the app) with a random value.
4. Returns `{ "csrf": "<value>" }`.

`Origin` is checked on this GET as well, not only on state-changing requests, because the
endpoint mints a session. Absent `Origin` is permitted for this GET alone (some non-browser
clients omit it), and the session it returns carries no authority beyond the cookie it sets.

State-changing requests **must** carry `Origin` (missing → 403, mismatch → 403) and must
send `X-DevKnowledge-CSRF` matching `dk_csrf` (missing or mismatch → 403). The session
credential is delivered in its issuing `Set-Cookie` and remains inaccessible to application
JavaScript. The CSRF value is distinct from that credential.

## 7. Verification matrix

Every row has an executable method in both shells. "Test" means a Go test in the named
package. Rows marked *(POSIX)* have no PowerShell equivalent because they inspect POSIX
permissions; rows marked *(Windows)* are Windows-only.

### 7.1 Fixtures and execution order (M3)

The fixtures cover an unavailable database, an unmigrated reachable database, and a database
migrated with the Gate B CLI.

| Fixture | Purpose | Execution order |
|---|---|---|
| `F1 db-down` | Database unavailable | Set the DSN override to `127.0.0.1:1` (closed port) in the environment, start the binary. No database or service control needed |
| `F2 schema-unapplied` | Reachable MySQL without migrations returns `schema=pending` | Create empty `dk_verify`. Point the binary at that database and start `devknowledge serve`. Check `status=degraded`, `db=up`, `schema=pending`, and `schema_unapplied` in `reasons[]`. Verify with `SHOW TABLES` that the scratch schema remains empty. Stop the binary and remove the scratch database. |
| `F3 fresh-schema` | Explicit migration and healthy startup | Create empty `dk_verify` and point the CLI at it. Run `devknowledge migrate up` followed by `devknowledge migrate status`. Start `devknowledge serve` with the same database. Check `status=ok`, `db=up`, `schema=current`. Stop the binary and remove the scratch database. |

Ordering rules:

1. Fixtures that need no database run first (`F1`), so a broken MySQL install cannot mask an
   unrelated failure.
2. Database fixtures create a **scratch database** named `dk_verify`; they never touch a
   developer's `devknowledge` database.
3. Each database fixture cleans up in a `finally` block, including on assertion failure.
4. Use the scratch database in the DSN for every CLI step. Clean up only the database created for
   that run.
5. Verify the startup classifier with the `TestSchemaVersion` unit test family. With expected
   version `2`, a clean applied version `1` reports `schema_behind`, a dirty applied version `2`
   reports `schema_dirty`, and a clean applied version `3` reports `schema_ahead`. Each returns
   `schema=pending` and the corresponding startup recovery guidance. These fixtures are
   independent of the number of production migrations.

### 7.2 Database test skip conditions

- Integration tests read `DEVKNOWLEDGE_TEST_MYSQL_DSN`.
- **Unset → `t.Skip("DEVKNOWLEDGE_TEST_MYSQL_DSN not set")`.** Skipping is not failure, and the
  skip is reported in the test output.
- `go test -short ./...` skips every database test, even when the DSN is set.
- A set-but-unreachable DSN is a **failure**, not a skip: the operator asked for the test.
- Unit tests must never require MySQL; a skipped integration suite still leaves `go test ./...`
  green with an explicit skip count.
- CI sets the variable only for the job that provisions MySQL.

### 7.3 Matrix

For a fresh build, run the lockfile, frontend install, type-check and build rows (6–9)
before Go build and any Go tests that embed `web/dist`. Use the frontend package directory
for its pnpm scripts and the repository root for Go commands. Retain the resolved toolchain
versions with the verification output.

| # | Check | POSIX | PowerShell | Expected |
|---|---|---|---|---|
| 1 | Backend builds | `go build ./...` | `go build ./...` | exit 0 |
| 2 | Vet clean | `go vet ./...` | `go vet ./...` | exit 0 |
| 3 | Unit tests | `go test ./...` | `go test ./...` | exit 0, with skip reasons for DB suites |
| 4 | Go floor | `go version` | `go version` | `go1.25` or newer |
| 5 | `os.Root` surface | `go doc os.Root` | `go doc os.Root` | Cross-check the full method list from ADR-0005 Amendment 2 §2 against B1 compile-time assertions. |
| 6 | Lockfile policy | `test -f pnpm-lock.yaml && test ! -e package-lock.json && test ! -e yarn.lock && test ! -e bun.lockb && test ! -e bun.lock` | `(Test-Path pnpm-lock.yaml) -and -not ((Test-Path package-lock.json,yarn.lock,bun.lockb,bun.lock) -contains $true)` | Only the pnpm lockfile is present. |
| 7 | Frontend deps | `pnpm install --frozen-lockfile` | `pnpm install --frozen-lockfile` | exit 0 |
| 8 | Types | `pnpm run type-check` | `pnpm run type-check` | exit 0 |
| 9 | Frontend build | `pnpm run build` | `pnpm run build` | exit 0, `web/dist/index.html` exists |
| 10 | Healthy after explicit migration | F3, using `curl -s http://127.0.0.1:8080/healthz` for its health assertion | F3, using `Invoke-RestMethod http://127.0.0.1:8080/healthz` for its health assertion | `status=ok`, `db=up`, `schema=current` |
| 11 | DB down (health) | `F1` (DSN → `127.0.0.1:1`); `curl -s http://127.0.0.1:8080/healthz` | `$env:DEVKNOWLEDGE_MYSQL_DSN='devknowledge:x@tcp(127.0.0.1:1)/devknowledge'`; `Invoke-RestMethod http://127.0.0.1:8080/healthz` | `status=degraded`, `db=down` |
| 12 | DB down (writes) | `go test ./internal/service -run TestWriteRejectedWhenDBDown` | same | typed `E_DB_UNAVAILABLE`, no filesystem change |
| 13 | Schema pending | F2, using `curl -s http://127.0.0.1:8080/healthz` for its health assertion. Run `go test ./internal/service -run '^TestSchemaVersion'`. | F2, using `Invoke-RestMethod http://127.0.0.1:8080/healthz` for its health assertion. Run `go test ./internal/service -run '^TestSchemaVersion'`. | F2 reports `schema_unapplied` and leaves the schema empty. The classifier reports `schema_behind`, `schema_dirty`, and `schema_ahead` for the §7.1 cases. The guidance suggests `migrate up` only for a clean unapplied or older schema. |
| 14 | Cloud mode rejected | `MODE=cloud ./devknowledge serve` | `$env:MODE='cloud'; .\devknowledge.exe serve` | non-zero exit, "unsupported in this build" |
| 15 | Host validation | `go test ./internal/httpapi -run TestHostValidation` | same | foreign Host → 400 |
| 16 | Session: Origin foreign | `go test ./internal/httpapi -run TestSessionOriginForeign` | same | `Origin: https://evil.example` → 403, no `Set-Cookie` |
| 17 | Session: Origin match | `go test ./internal/httpapi -run TestSessionOriginMatch` | same | `Origin` = allowlisted → 200, both cookies set |
| 18 | Session: Origin absent | `go test ./internal/httpapi -run TestSessionOriginAbsent` | same | 200, cookies set, body `{"csrf":…}` only |
| 19 | Session: `Sec-Fetch-Site: cross-site` | `go test ./internal/httpapi -run TestSessionSecFetchSite` | same | 403 |
| 20 | State-change Origin | `go test ./internal/httpapi -run 'TestOriginValidation\|TestOriginMissing'` | `go test ./internal/httpapi -run "TestOriginValidation\|TestOriginMissing"` | foreign → 403; missing → 403 |
| 21 | CSRF required | `go test ./internal/httpapi -run TestCSRFRequired` | same | missing/mismatched header → 403 |
| 22 | Cookie attributes | `go test ./internal/httpapi -run TestSessionCookieAttributes` | same | `dk_session`: `HttpOnly`, `SameSite=Strict`, `Path=/`; `dk_csrf`: not `HttpOnly`; neither `Secure` on loopback HTTP |
| 23 | Session value non-disclosure | `go test ./internal/httpapi -run TestSessionValueNotDisclosed` | same | Session value appears only in its issuing `Set-Cookie`. The body contains only a distinct `csrf` value. The built SPA has no `dk_session` reference. See §7.5. |
| 24 | Reserved paths | `go test ./internal/httpapi -run TestReservedPaths` | same | `/.git/config`, `/.env`, `/api/unknown` → 404, never `index.html` |
| 25 | Embedded assets | `go test ./internal/httpapi -run TestEmbeddedAssets` | same | see §7.4 |
| 26 | Hardcoded secrets | `go test ./internal/httpapi -run TestBundleCredentialScan` | same | no key/token/password literal in source or `web/dist` |
| 27 | Git read-only | `go test ./internal/gitx -run TestStatusDoesNotWriteIndex` (POSIX) | same test (Windows) | `.git/index`, config, refs byte-identical; no lock files; staging unchanged |
| 28 | Trash durability | `go test -tags durability ./internal/trash -run TestPublicationNeverLosesSource` | same | fault injected at every step of ADR-0007 §3; source or a valid entry always survives |
| 29 | Journal idempotency | `go test ./internal/journal -run TestApplyOnce` | same | replaying a committed `operation_id` changes no row and no file |
| 30 | Path identity | `go test ./internal/pathkey -run TestProfileFolding` | same | `win-ci` folds case and not normalization; `posix-cs` folds nothing; 8.3 alias rejected |
| 31 | Logs without absolute paths | Inspect success logs from row 10 and failure logs from rows 11 and 13 | same | No drive letter or absolute path. Cover failed configuration or path access in the applicable unit tests. |

No test endpoint is added to the production router; middleware tests are package-level
`httptest` handlers.

### 7.4 Embedded asset verification (row 25)

HTTP 200 from `/` proves nothing: history fallback satisfies any path. The test asserts
content:

1. Build the binary; copy it to an empty temporary directory with **no** `web/dist`.
2. Start it; request `/`.
3. Parse the returned HTML: it must contain `<div id="app">` and at least one
   `/assets/<name>-<hash>.js` reference.
4. Request each referenced asset: expect 200, a JavaScript or CSS content type, a non-empty
   body, and a body that differs from the `index.html` body (that is what proves fallback did
   not answer).
5. Assert the asset bytes equal the corresponding file under the build output, so the embedded
   copy is the artifact that was built — not a stale embed.
6. Request `/assets/does-not-exist.js`: expect 404, not `index.html`.
7. Request `/healthz`: expect JSON, proving API routes win over fallback.

### 7.5 Session non-disclosure verification (row 23)

1. Obtain a successful `GET /api/session` response. Parse the cookies and require exactly
   one nonempty `dk_session`. Use the value only for in-memory assertions.
2. Check each `Set-Cookie` line separately. The single line issuing `dk_session` carries the
   session value. Check that the other cookie lines and all other response headers omit that value.
3. Decode the body as a JSON object with exactly the `csrf` key and require a CSRF value distinct
   from the session. Check the raw body for absence of the session value.
4. Scan the built SPA assets for references to `dk_session`. Row 22 verifies `HttpOnly`,
   `SameSite=Strict`, and `Path=/`. These are the Gate B checks for the server response and
   bundle. The product security rule also keeps the session value out of `localStorage` and
   `sessionStorage`.

### 7.6 Verification runner and optional CI

Run the [versioned verification runner](../scripts/verify-gate-b.mjs) with
`node scripts/verify-gate-b.mjs` from the repository. It prints a JSON report. Use the pinned
`corepack pnpm` invocation for the frontend rows. Supply the verification DSN privately. The
run is incomplete if the live database fixture was skipped. Return failure
if any automated check fails. Use isolated runtime state and a disposable MySQL fixture for
database checks, and record the exact commands and results. The owner supplies the manual
observations and approves evidence from a clean run. Use a fresh Git checkout if available.
Otherwise use a clean export of the reviewed source tree with a manifest and no prior build
products. Record the checkout identity or export hash in either case.

For initial delivery, run the checks locally. Hosted CI is deferred. A later adoption can invoke
the same runner after an explicit hosting and repository access decision.
Browser E2E, race coverage on supported environments, dependency audits, load and deterministic
fault injection are tracked with the [Phase 1 evidence](PLAN-PHASE1.md#4-automation-and-completion-evidence).
Gate B exit criteria are rows 1–26 and 31. Section 8 assigns rows 27–30 to Phase 1.

## 8. Out of scope for Phase 0

Product features start in Phase 1. These include workspace registration and access,
Markdown reading and editing, drafts and local conflict handling, the indexer, search, Git
inspection, trash, the Project Center, and rule export. The connector, devices, cloud
deployment, and synchronization belong to the future hybrid phase. See the
[PRD phase and version boundaries](PRD.md#5-non-goals).

Note that rows 27–30 verify *design invariants* that Gate B code does not yet implement; they
are listed so the acceptance harness exists before Phase 1 begins, and they are **not** Gate B
exit criteria. Gate B exit criteria are rows 1–26 and 31.

Save-time index failure and rebuilding the existing index from Markdown are Phase 1 cases.
See the [Phase 1 verification candidates](DESIGN-WORKBENCH.md#phase-1-verification-candidates).

## 9. Risks

| Risk | Impact | Mitigation |
|---|---|---|
| Gate A becomes a rubber stamp | Architecture errors propagate into code | Explicit acceptance criteria and owner review |
| MySQL varies by machine | Flaky bootstrap | Pin the owner-approved version, verify the selected TCP grant, and use a scratch database per fixture |
| Security middleware added late | Retrofit cost | Middleware is B2, before any feature |
| Gate B scope creep | Phase 0 never closes | §8 is the review checklist |
| Windows path semantics discovered late | Rework in Phase 1 | Test matrix written before implementation |
| Go floor drifts back to 1.24 | `Root.Rename` missing at build time | `go 1.25` in `go.mod`, row 5 asserts the surface |
| pnpm bypassed with npm | Non-reproducible installs, two lockfiles | Row 6 fails on any other lockfile |

## 10. Definition of Done (Phase 0)

1. Gate A approved; all eleven deliverables consistent.
2. Gate B checks pass from a clean source tree on Windows and POSIX, as defined in §7.6.
3. Docs reflect the built reality, or deviations are recorded as ADR amendments.
4. No out-of-scope code exists.
5. Owner signs off; no Git commit or push without explicit approval.

## 11. Approval record

| Gate | Approver | Date | Result |
|---|---|---|---|
| A (initial) | project owner | 2026-11-24 | audit requested |
| A (remediation) | project owner | 2026-11-28 | [Approved](../review-evidence/2026-11-28-gate-a/approval.json) with Git limited to eligible worktree roots |
| B | project owner | 2026-11-30 | [Approved](../review-evidence/2026-11-28-gate-b/approval.json) after DSH read-only review and [owner verification](../review-evidence/2026-11-28-gate-b/owner-replay-20261130-174707.json) |

The 2026-11-27 read-only review and the resulting document changes are recorded in the
[decision ledger](DECISION-LEDGER.md#51-gate-a-follow-up-review-2026-11-27).
The [feasibility follow-up](DECISION-LEDGER.md#52-feasibility-review-2026-11-27) records the
v1.0 scope decisions separately from the verified database evidence below.

The [Gate A approval record](../review-evidence/2026-11-28-gate-a/approval.json) identifies the
[approved 30-file manifest](../review-evidence/2026-11-28-gate-a/candidate.json) and preserves the
owner's approval text. The manifest covers the root-only Git baseline in
[ADR-0006 Amendment 2](adr/0006-git-read-only.md#amendment-2--git-workspace-scope). The
[reviewed originals](../review-evidence/2026-11-28-gate-a/reviewed-documents.zip) preserve the
pre-signature bytes of the documents whose approval status was updated.

### 11.1 Gate A database evidence

Before signing Gate A, the owner reviews the recorded read-only metadata check on the existing
local preflight instance. The check requires an account with visibility into the project schemas.
Include any configured custom project database name in the filters. Gate B provisions and verifies
the approved MySQL 8.4 LTS instance separately.

```sql
SELECT SCHEMA_NAME FROM information_schema.SCHEMATA
 WHERE SCHEMA_NAME IN ('devknowledge', 'dk_verify');

SELECT TABLE_SCHEMA, TABLE_NAME FROM information_schema.TABLES
 WHERE TABLE_SCHEMA IN ('devknowledge', 'dk_verify');
```

For condition 4, the second query returns zero rows. The first query records which schemas
exist. Record the date, reviewer, schema names checked, and result or row count. Record the
check as **Unverified** if the intended instance is unavailable or schema visibility cannot
be established. Keep credentials and connection strings out of the record.

| Date | Evidence | Result |
|---|---|---|
| 2026-11-27 | Repository inventory and read-only document review | Repository files verified. MySQL table metadata was pending at the time of that review. |
| 2026-11-27 | Codex ran both read-only metadata queries as the socket-authenticated administrator of the [selected Docker instance](LOCAL-MYSQL-SETUP.md#local-noteweb-container), MySQL 8.0.46 at `127.0.0.1:3307`. | `devknowledge` and `dk_verify` were both absent. The table query returned **0 rows**, and the table count remained **0** after a container restart. Database evidence **Verified**. |
| 2026-11-28 | Codex checked availability of the same Docker preflight instance during the final document review. | Docker Desktop's Linux engine was unavailable. A fresh database check is **Unverified**. The verified 2026-11-27 result remains the recorded Gate A preflight. |
