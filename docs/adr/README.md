# Architecture Decision Records

One decision per record. Status is one of `Accepted`, `Proposed`, `Superseded`, `Rejected`.

| ADR | Title | Status |
|---|---|---|
| [0001](0001-stack-baseline.md) | Stack baseline and repository layout | Accepted (amendments 1–2) |
| [0002](0002-filesystem-authority.md) | Filesystem is the source of truth | Accepted (amendments 1–3) |
| [0003](0003-reconciliation-journal.md) | Durable reconciliation journal | Accepted (amendments 1–3) |
| [0004](0004-security-architecture.md) | Security architecture: local, cloud, connector | Accepted (amendment 1) |
| [0005](0005-workspace-registration-and-containment.md) | Workspace registration and containment | Accepted (amendments 1–2) |
| [0006](0006-git-read-only.md) | Git integration is read-only | Accepted (amendments 1–2) |
| [0007](0007-trash-and-restore.md) | Filesystem-backed trash | Accepted (amendments 1–4) |
| [0008](0008-migrations-and-degraded-startup.md) | Explicit migrations and degraded startup | Accepted (amendments 1–2) |
| [0009](0009-agent-governance.md) | Agent roles and review isolation | Accepted (amendment 1) |
| [0010](0010-local-runtime-and-packaging.md) | Local runtime: single binary, embedded UI | Accepted (amendment 1) |
| [0011](0011-cloud-runtime-topology.md) | Cloud runtime topology | Accepted (target, not implemented) |
| [0012](0012-cloud-sync-and-conflict-resolution.md) | Cloud sync and conflict resolution | Proposed |
| [0013](0013-local-connector-and-device-identity.md) | Local connector and device identity | Proposed |
| [0014](0014-workspace-storage-abstraction.md) | Workspace storage abstraction | Proposed — **status unchanged**; original Decision text is marked superseded for scope by its own 2026-11-25 clarification |

**Totals:** 11 accepted (0001–0011), 3 proposed (0012–0014), 14 total. No ADR changed status in
the 2026-11-25 remediation; amendments are appended and historical text is preserved.

An amendment never changes an ADR's status by itself. A record moves between `Accepted` and
`Proposed` only by an owner decision recorded here.

### v1.0 addenda on accepted records

See the [resolution table](../DECISION-LEDGER.md#7-v10-决策与验收总表) for accepted amendments and
their verification tasks.

## Template

```
# ADR-NNNN: Title

- Status: Proposed | Accepted | Superseded by ADR-XXXX | Rejected
- Date: YYYY-MM-DD
- Decisions: D-numbers from the decision ledger

## Context
## Decision
## Consequences
## Alternatives rejected
## Related
```
