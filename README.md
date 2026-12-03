# DevKnowledge

A local-first workbench for personal Markdown knowledge and AI coding projects. Notes and
project documents stay in ordinary files on disk. The app reads Git history and uses MySQL
as a rebuildable search index.

**Status: Phase 0 and Phase 1 complete.** The project owner approved Gate A on 2026-11-28 and Gate B on
2026-11-30. The bootstrap implements the local server, embedded UI, and migration CLI.
Phase 1 has a working workspace reader and a Step 3B multi-tab editor with draft recovery,
safe previews, and canonical saves on supported local NTFS workspaces. Step 4A adds the
derived search API, workspace reconciliation, and an explicit index rebuild command.
Step 4B connects Workbench search, workspace scope, tag filters, and freshness notices.
Step 5 adds the Project Center, scoped shortcuts, and preview, copy, and download for composed
`AGENTS.md` rules.
Step 6 adds note rename, workspace Trash and Restore, and read-only Git in the Workbench.
Step 7B verified production search on non-elevated Windows with Docker MySQL 8.4.13.
The Owner formally signed off and closed `P1-RELEASE-01` on 2026-12-02 (Asia/Shanghai),
accepting Windows 11 x64 as the initial release baseline.
[Phase 1 Owner approval](review-evidence/2026-12-02-p1-release/approval.json) ·
[Final release evidence](review-evidence/2026-12-02-p1-release/REPORT.md) ·
[Phase 1 closeout](docs/PLAN-PHASE1.md#43-step-7b-windows-release-closeout)

## Initial v1.0 scope

- **Knowledge management:** Register existing Markdown folders, browse real directory trees,
  organize notes with tags, and search across readable workspaces.
- **Reading and editing:** Resume recent documents, edit Markdown in tabs with on-demand
  preview, attach images, recover drafts, and review external-edit conflicts before saving.
  Restore deleted notes from the trash. Optional read-only Git status and history are available
  for registered worktree roots with verified in-root Git metadata and objects. A registered
  subdirectory reports Git unavailable and retains normal note workflows.
- **Project Center:** Organize project documents and open them through the shared Markdown
  reader and editor. A project can link to an existing workspace and its document scope.
- **AI coding rules:** Preview global and project rules with selected document references,
  then copy or download an `AGENTS.md` for the user's chosen Agent.

See the [PRD](docs/PRD.md#7-functional-requirements) for numbered requirements and
[product acceptance scenarios](docs/PRD.md#91-v10-product-acceptance).

## Principles

- **Files are the truth.** Note content and all metadata needed to rebuild the index live
  in Markdown files (front matter) or filesystem configuration. Deleting MySQL loses
  nothing that cannot be regenerated.
- **Local-first.** The desktop experience works from a single Go binary and a local MySQL
  instance. No account, no network dependency for reading and writing notes.
- **Small, explicit boundaries.** Modular monolith, one backend, one frontend, one
  database. No microservices, no separate file service.
- **Boring security.** Loopback binding, Host/Origin validation, `os.Root` containment,
  and a filesystem boundary that is written down before it is coded.

## Documentation map

| Document | Purpose |
|---|---|
| [docs/PRODUCT-DISCOVERY-TRACKER.md](docs/PRODUCT-DISCOVERY-TRACKER.md) | Confirmed product and UI decisions and their version boundaries |
| [docs/PRD.md](docs/PRD.md) | Formal product scope, numbered requirements, and acceptance scenarios |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | System layers, component responsibilities, data flow, and open detailed design |
| [docs/DESIGN-WORKBENCH.md](docs/DESIGN-WORKBENCH.md) | v1.0 page flows, document session states, and local API contracts |
| [docs/DESIGN-LOCAL-DATA.md](docs/DESIGN-LOCAL-DATA.md) | Local state, writer exclusion, and external indexing behavior |
| [docs/DATABASE.md](docs/DATABASE.md) | Derived-index schema and rebuild invariant |
| [docs/SECURITY-MODEL.md](docs/SECURITY-MODEL.md) | Threats and controls for local, cloud, connector |
| [docs/DESIGN-WORKSPACE-ACCESS.md](docs/DESIGN-WORKSPACE-ACCESS.md) | Registration, read-only path resolution and path-key gates |
| [docs/PLAN-PHASE0.md](docs/PLAN-PHASE0.md) | Gate A and Gate B tasks and acceptance criteria |
| [docs/PLAN-PHASE1.md](docs/PLAN-PHASE1.md) | v1.0 delivery slices, test cases, and risk validation |
| [v1.0 decision and verification table](docs/DECISION-LEDGER.md#7-v10-决策与验收总表) | Confirmed decisions, pending evidence, and deferred scope |
| [docs/DECISION-LEDGER.md](docs/DECISION-LEDGER.md) | D1–D13 and S1–S22 mapped to ADRs and status |
| [docs/LOCAL-MYSQL-SETUP.md](docs/LOCAL-MYSQL-SETUP.md) | Approved-version MySQL provisioning and local verification |
| [docs/adr/](docs/adr/README.md) | Architecture decision records |
| [AGENTS.md](AGENTS.md) | Agent roles, permissions, review and upload rules |

## Decision status vocabulary

- **Confirmed** — recorded in the product decision tracker for product behavior or in an
  accepted ADR for an architecture decision.
- **Proposed** — a recommendation awaiting approval.
- **Deferred** — accepted as direction, explicitly not implemented in the current phase.

Gate approval is recorded in the [Phase 0 plan](docs/PLAN-PHASE0.md#11-approval-record).

## Planned stack

| Layer | Choice | Status |
|---|---|---|
| Backend | Go + Gin | Confirmed |
| Persistence | GORM + MySQL 8.4 LTS (derived index only) | Confirmed in [ADR-0001 Amendment 2](docs/adr/0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28) |
| Frontend | Vue 3 + TypeScript + Vite + Element Plus | Confirmed |
| Content | Markdown on disk, Git for history | Confirmed |
| Local packaging | Single binary, embedded frontend (`go:embed`) | Confirmed |
| Cloud runtime | Go on a cloud host, Docker Compose recommended | Confirmed as target, not implemented |
| Local connector | Deferred to the future hybrid phase | Deferred |

## Commands

| Command | Available from |
|---|---|
| `devknowledge serve` | Gate B (engineering bootstrap) |
| `devknowledge migrate up` / `migrate status` | Gate B (apply migrations explicitly or inspect migration state) |
| `devknowledge reindex [--workspace <id>]` | Rebuild the derived index from registered Markdown workspaces |
| `devknowledge version` | Phase 1 / initial v1.0 |

```text
devknowledge serve           # start the local API and embedded UI on 127.0.0.1
devknowledge migrate up      # apply versioned migrations explicitly
devknowledge migrate status  # show the applied and expected schema version
devknowledge reindex         # rebuild the MySQL index from Markdown (v1.0)
devknowledge version         # print version and schema status (v1.0)
```

Startup performs no schema changes. For unapplied, older, dirty, or newer schemas, see the
[local recovery guidance](docs/LOCAL-MYSQL-SETUP.md#8-troubleshooting).

## Prerequisites

- **Go 1.25** is the `os.Root` API compatibility floor (ADR-0005 Amendment 2 §2).
  The module declares Go 1.25.11 for its dependencies. Use a supported patched Go toolchain.
- Use a supported **Node.js LTS** for frontend builds. Node 24 LTS is the reference build
  environment. The frontend pins **pnpm 12.23.0**, invoked as `corepack pnpm`.
- `pnpm-lock.yaml` is the only committed lockfile; `npm install`/`npm ci` and `yarn` are not
  supported
- Use MySQL 8.4 LTS. See the [local MySQL setup guide](docs/LOCAL-MYSQL-SETUP.md).
- Use a maintained Git release for optional Phase 1 history and status. Git 2.15 is the
  read-only flag compatibility floor (ADR-0006).

Build the frontend first. Install with the frozen pnpm lockfile, type-check, and run the
frontend build from its package directory. Verify `web/dist/index.html`, then run `go build ./...`
from the repository root so `go:embed` sees the generated assets. Build the entrypoint with
`go build -o devknowledge.exe ./cmd/devknowledge` on Windows (`devknowledge` on POSIX). See the
[Gate B command matrix](docs/PLAN-PHASE0.md#73-matrix) for the full verification sequence.

Use `node scripts/verify-gate-b.mjs` to run checks from a clean source export. Set
`DEVKNOWLEDGE_TEST_MYSQL_DSN` privately for the disposable `dk_verify` database checks.
Run `devknowledge serve` for the local health page. Set `DEVKNOWLEDGE_CONFIG` to a private TOML
file path or use `DEVKNOWLEDGE_MYSQL_DSN` for the database override. With MySQL unavailable,
the server starts in degraded mode and reports the reason at `/healthz`.

The embedded UI links to **工作区** at `/knowledge`. With MySQL connected and explicitly
migrated, register an absolute path to an existing Markdown folder. The app stores the registry
locally and continues to browse and read it when MySQL is unavailable. `DEVKNOWLEDGE_APP_DATA`
can select an absolute, private application-data directory for an isolated instance. Use the same
directory for that instance's `serve` and `migrate up`, and stop `serve` before migrating.
[Application data design](docs/DESIGN-LOCAL-DATA.md#1-application-data)

Use **继续上次阅读** on the Workbench to return to the last document and reading position.
The local reading record uses verified file identity and exact names. During a MySQL outage,
the Workbench can reopen saved positions and the service pauses updates.

## Development phases

| Phase | Content | State |
|---|---|---|
| Phase 0 | Documentation baseline, then engineering bootstrap | Complete |
| Phase 1 / Initial v1.0 | Local workbench: knowledge management, Markdown reading and editing, lightweight project center, and rule export | `P1-RELEASE-01` approved on 2026-12-02. [Owner approval](review-evidence/2026-12-02-p1-release/approval.json) |
| Phase 2 / Future hybrid | Cloud deployment, connector, device registration, sync | Not started |

## Contributing and governance

See [AGENTS.md](AGENTS.md). In short: Codex implements, DeepSeek Harness reviews locally
in read-only mode, Gemini Desktop reviews approved documents only, and the project owner
approves uploads and signs off.
