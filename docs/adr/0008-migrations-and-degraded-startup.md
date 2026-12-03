# ADR-0008: Explicit Migrations and Degraded Startup

- Status: Accepted (amendment 2, 2026-11-28)
- Date: 2026-11-24
- Decisions: D9; refinement R6; scope decision S20

## Context

Automatic schema changes at startup are convenient in development and dangerous in
operation: a binary upgrade can alter a schema with no review, no rollback, and no record.
At the same time, a database outage must not prevent users from reading their notes, which
live on disk.

## Decision

- Migrations are versioned SQL applied by **`golang-migrate`**, embedded via `iofs`.
- `devknowledge migrate up` applies DDL. `devknowledge migrate status` reads migration state.
  Startup never runs migrations.
- At startup the binary compares the applied version with its expected version:
  - clean version match → `READY`;
  - database unreachable → `DEGRADED_DB_DOWN` (read-only from files);
  - database reachable but schema unapplied, behind, dirty, or ahead →
    `DEGRADED_SCHEMA_PENDING` (read-only, with recovery guidance from Amendment 2);
  - invalid configuration → `FATAL_CONFIG`, non-zero exit.
- `AutoMigrate` is forbidden outside tests.
- Migrations must be reversible or explicitly documented as irreversible with a manual
  rollback.

## Consequences

- A DB outage degrades search and writes but preserves reading — the local-first promise.
- Upgrades require an explicit operator step; packaging must document it.
- Schema drift between environments is visible through `migrate status`.
- Phase 0 proves the pipeline with only `schema_migrations` and `app_meta`.

## Alternatives rejected

- Startup `AutoMigrate`: uncontrolled DDL, no down migrations, silent drift.
- Refuse to start without a database: contradicts ADR-0002 and D2.
- Migration sidecar container: unnecessary for a local single binary.

## Related

ADR-0002, ADR-0003; `docs/DATABASE.md` §9.

## Amendment 1 — 2026-11-25

Approved by the project owner. Removes a command that was referenced but never specified
(review finding M3).

### The problem

`docs/PLAN-PHASE0.md` used `devknowledge migrate down 1` in its schema-pending verification,
and `docs/DATABASE.md` listed `migrate up|down|status` as the applied surface. No CLI
specification defines `down`. A verification step that depends on an unspecified command cannot
be run, and a documented command that does not exist is a trap for the implementer.

### Decision

- **Supported surface:** `devknowledge migrate up` and `devknowledge migrate status`. Nothing
  else. `down` is **not** part of the CLI, and no document, test or acceptance criterion may
  invoke it. The verification matrix produces the schema-pending state with a fixture.
  See [PLAN §7.1](../PLAN-PHASE0.md#71-fixtures-and-execution-order-m3) and row 13.
- **`.down.sql` files may still be authored.** `golang-migrate` is the documented *manual*
  rollback tool: an operator who needs a rollback runs it deliberately and records the step.
  The application never executes a down migration.
- **Forward-fix is the default recovery.** A faulty migration is corrected by a new migration,
  not by an application-driven rollback.
- Each migration file header documents its rollback procedure, or states that no safe
  down-migration exists and that recovery is `reindex` from canonical Markdown.
- If `down` is ever wanted as a product command, it must be added to the CLI specification and
  this ADR amended first.

### Consequences

- The CLI surface and the documentation agree, and every verification row is executable.
- Rollback remains possible, but is an operator action with a record, not a hidden code path.
- The schema-pending state is still verifiable, using a version fixture rather than a rollback.

### Related review findings

M3.

## Amendment 2 — Migration state handling (2026-11-28)

**Accepted by the project owner on 2026-11-28.** Preserve `schema=current` or
`schema=pending` in health. A reachable database in any of the following states starts in
read-only mode with `status=degraded`, `db=up`, and `schema=pending`.

| Migration state | Health reason | Recovery guidance |
|---|---|---|
| Clean and unapplied | `schema_unapplied` | Apply migrations explicitly with `devknowledge migrate up`. |
| Clean and older than expected | `schema_behind` | Apply migrations explicitly with `devknowledge migrate up`. |
| Recorded migration failure (dirty) | `schema_dirty` | Inspect the failed migration and choose an operator-led forward fix or rebuild of the derived index. |
| Clean and newer than supported | `schema_ahead` | Use a binary compatible with the applied version. |

Startup reports the state and performs no DDL or migration version changes.
`devknowledge migrate status` provides read-only inspection. A clean matching migration
version satisfies the schema version check.

The [database design](../DATABASE.md#9-migrations-m3),
[Gate B matrix](../PLAN-PHASE0.md#7-verification-matrix), and
[Phase 1 tests](../PLAN-PHASE1.md#2-test-specification) define the recovery constraints and
required runtime evidence.
