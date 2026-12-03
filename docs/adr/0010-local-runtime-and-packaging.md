# ADR-0010: Local Runtime and Packaging

- Status: Accepted (amendment 1, 2026-11-28)
- Date: 2026-11-24
- Decisions: D11-A

## Context

The local product must be trivial to run on a developer's Windows machine and must not
depend on Node, nginx, or a separate file service. The user's notes live on the same
machine, and the backend must read them directly.

## Decision

- A **single Go binary** (`devknowledge`) is the local runtime.
- The built Vue SPA is embedded with `go:embed`; no runtime dependency on `web/dist`.
- **MySQL 8.4 LTS** is an external local prerequisite per
  [ADR-0001 Amendment 2](0001-stack-baseline.md#amendment-2--mysql-84-lts-baseline-2026-11-28).
  Use a local Docker database as the initial verification and deployment route. A compatible
  native installation is an alternative for local development. The application stays a host binary.
- The HTTP server binds **`127.0.0.1`** only.
- The backend **directly accesses explicitly registered local workspaces** through
  `os.Root`; there is **no independent file service** and no daemon-to-daemon protocol.
- Development runs the Vite dev server and the Go binary separately, with a proxy.

## Consequences

- Shipping is one file plus a MySQL instance; upgrades replace the binary.
- A frontend change requires a rebuild and a new binary.
- The OS user's filesystem permissions apply; no service account.
- Windows 11 desktop is the initial release target, subject to verification.

## Alternatives rejected

- Two processes (backend + static server): CORS, two things to start, no benefit locally.
- Container-first local runtime: heavy for a single-user desktop tool.
- Embedding SQLite: contradicts the confirmed MySQL decision.

## Related

ADR-0001, ADR-0004, ADR-0011.

## Amendment 1 — Local state and release baseline

**Accepted on 2026-11-28.** Store the workspace registry, project bindings and rules in a
private versioned JSON catalog. Store drafts under application data with their original paths,
base revisions, versions and staged-image references. Use one writer per application-data
instance. Mutating maintenance requires exclusive ownership. Preserve read-only access and
existing drafts during database degradation. Verify storage, permissions and cross-process
locking using the [local data design](../DESIGN-LOCAL-DATA.md).

Use repeatable local verification with Windows 11 as the release target. Use Linux checks as
additional engineering evidence. Hosted CI, installers, automatic updates and broader platform
claims are deferred. Record runtime results in the [Phase 1 plan](../PLAN-PHASE1.md).
