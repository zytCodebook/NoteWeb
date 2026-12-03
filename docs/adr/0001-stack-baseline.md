# ADR-0001: Stack Baseline and Repository Layout

- Status: Accepted (amendment 2, 2026-11-28)
- Date: 2026-11-24
- Decisions: stack decisions from the approved brief; scope decisions S17, S21

## Context

The project needs one backend, one frontend, one database, and a content store the user can
own. The audience is technical and values boring, inspectable technology. The local runtime
must ship as a single artifact, and a future cloud mode must be addable without a rewrite.

## Decision

- Backend: **Go** with **Gin**.
- Persistence: **GORM** over **MySQL 8.4 LTS**, used only for a derived index. See
  [Amendment 2](#amendment-2--mysql-84-lts-baseline-2026-11-28) for the database version decision.
- Frontend: **Vue 3 + TypeScript + Vite + Element Plus**.
- Content: **Markdown files on disk**, history in **Git**.
- Shape: **modular monolith**, one deployable binary, no microservices and no separate file
  service.

Repository layout (confirmed here, created in Gate B):

```
cmd/devknowledge/     entrypoint
internal/config/      configuration and mode validation
internal/httpapi/     Gin routes and middleware
internal/service/     use cases
internal/indexstore/  GORM queries
internal/journal/     durable intent log
internal/fsroot/      os.Root containment (v1.0)
internal/gitx/        read-only Git
internal/frontmatter/ YAML front matter
web/                  Vue application
migrations/           versioned SQL
docs/                 this documentation set
```

Dependency direction is one-way: `httpapi → service → store/fs/journal`; `fsroot` is the
only package that opens workspace paths; `service` never imports Gin.

## Consequences

- One binary is the deployment unit locally; the SPA is embedded at build time.
- GORM is used for queries but not for schema management (ADR-0008).
- A future cloud binary reuses `internal/service` behind different adapters.
- No framework churn: the stack is deliberately conservative.

## Alternatives rejected

- Node/TypeScript backend: weaker single-binary story, extra runtime dependency.
- SQLite as primary store: conflicts with the confirmed MySQL decision.
- React or Svelte frontend: no benefit worth deviating from the approved stack.
- Microservices: unjustified operational cost for a single-user local tool.

## Related

ADR-0002, ADR-0008, ADR-0010.

## Amendment 1 — 2026-11-25

Approved by the project owner. Adds one package to the layout and fixes the frontend package
manager (review finding M3 and the identity work in C1).

### Layout

`internal/pathkey/` is added between `internal/frontmatter/` and `web/`:

```
internal/pathkey/     canonical path identity: profiles, PATH_KEY_BYTES, path_key_hash
```

Rationale: identity must have exactly one implementation. `indexstore`, `fsroot`, `journal`
recovery and collision checks all need the same bytes; duplicating the function guarantees
drift. `pathkey` is pure — no I/O, no policy, no dependencies on other internal packages.

### Package manager

- **pnpm** is the frontend package manager; **`pnpm-lock.yaml`** is the only committed lockfile.
- `npm`, `npm ci`, `yarn` and `bun` are not supported for this repository; a foreign lockfile is
  a review finding.
- pnpm is provisioned with Corepack, so no global install is required.

### Toolchain floor

The minimum Go version is **1.25**, not 1.24 (ADR-0005 Amendment 2 §2). `go.mod` declares it.

### Consequences

- The dependency-direction rule in this ADR gains `pathkey` as a leaf: nothing in `pathkey`
  imports `service`, `httpapi`, `indexstore` or `fsroot`.
- A second lockfile cannot appear without a deliberate decision.
- Both changes are additive; no stack choice is revisited.

### Proposed database version review — 2026-11-27

**Historical proposal. Resolved by Amendment 2 on 2026-11-28.** Oracle lists MySQL 8.0.46 as the end of the 8.0
series in April 2026. Its Technology Lifetime Support table lists the 8.4 Extended Support
end as April 2032. The review proposed MySQL 8.4 LTS for Gate B and v1.0, with driver,
migration, charset, collation, degraded startup, and search verification on disposable data.

The existing Docker 8.0.46 result records the state of that instance during Gate A preflight.
The review considered selecting a supported baseline or recording a time-bounded 8.0 exception
with an exit condition.

Sources are the [MySQL 8.0 release notes](https://dev.mysql.com/doc/relnotes/mysql/8.0/en/)
and [Oracle Lifetime Support policy](https://www.oracle.com/assets/lsp-tech-chart-069290.pdf).

## Amendment 2 — MySQL 8.4 LTS baseline (2026-11-28)

**Accepted by the project owner on 2026-11-28.** MySQL 8.4 LTS is the supported
database release line for Gate B and initial v1.0. This amendment resolves the preceding
proposal. Choose and record an exact 8.4 release or image digest when provisioning Gate B.

Use an independent instance and a fresh data volume for 8.4. The existing 8.0.46
instance provides historical Gate A preflight evidence. Gate B verifies the driver,
explicit migrations, charset and collation, and degraded startup against 8.4.
Phase 1 verifies the search workload and performance targets.
