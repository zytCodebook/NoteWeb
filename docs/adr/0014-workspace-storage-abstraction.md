# ADR-0014: Workspace Storage Abstraction

- Status: **Proposed** (not approved; not implemented). The Decision text below is
  **superseded for scope** by the Scope clarification of 2026-11-25 — see the notice there.
- Date: 2026-11-24
- Decisions: proposed by the implementer, not previously approved

## Context

Local mode reads files through `os.Root`. Cloud mode must never do that, and remote access
must go through a connector. Without a single port, storage concerns will leak into the
service layer and the cloud build will slowly gain filesystem access. Without restraint, an
over-general abstraction will be built before there is a second implementation.

## Decision

> **SUPERSEDED WORDING — retained for history, not in force.** The paragraph and interface below
> propose defining and implementing `WorkspaceStorage` *at the initial v1.0 phase*. That scope is
> withdrawn: v1.0 does not define, implement or use this port. The 2026-11-25 **Scope
> clarification** at the end of this record is the operative text. This ADR remains `Proposed`;
> neither the decision below nor the clarification approves it.

Define one narrow port, documented now and implemented at the initial v1.0 phase:

```
WorkspaceStorage
  Stat(wsID, rel)                     (Entry, error)
  List(wsID, rel)                     ([]Entry, error)
  Read(wsID, rel)                     ([]byte, Entry, error)
  Write(wsID, rel, data, expectHash)  (Entry, error)
  Rename(wsID, from, to)              error
  Delete(wsID, rel)                   error
```

Rules:

1. Every call takes a workspace ID and a workspace-relative path. **Absolute paths never
   cross the port.**
2. `Write` carries the expected content hash for optimistic concurrency.
3. Adapters: `LocalFS` (v1.0), `ConnectorProxy` and `CloudReplica` (future).
4. Each build may construct only its own adapters: the local binary constructs `LocalFS`;
   the cloud binary must not compile or construct `LocalFS`.
5. Mode mismatch fails closed at startup.
6. No speculative methods; the interface grows only with a second real implementation.

## Consequences

- The service layer is mode-agnostic and testable with a fake adapter.
- The cloud build has no filesystem code path by construction, which is auditable by
  inspection and by build tags.
- The interface is deliberately small; a richer abstraction (search, versions, sync state)
  is out of scope.

## Alternatives rejected

- No abstraction; direct `os.Root` calls in handlers: guarantees a cloud rewrite.
- A large storage framework with sync semantics: premature and constraining.
- Interface-first with many methods: speculative generality.

## Open questions

- Whether the port belongs in `internal/service` or a dedicated `internal/storage` package.
- Whether `List` needs pagination for very large workspaces.
- How errors map across local and remote adapters.

## Related

ADR-0002, ADR-0011, ADR-0013; `docs/ARCHITECTURE.md` §5.

## Scope clarification — 2026-11-25

Status remains **Proposed**. This ADR is a direction, not an approved v1.0 design.

- The initial v1.0 implementation does **not** define or use `WorkspaceStorage`.
- v1.0 responsibilities are split as: `service` (business orchestration), `journal` Manager
  (operation lifecycle and recovery), `fsroot` (safe local filesystem I/O), `indexstore`
  (MySQL index).
- Journal orchestration stays in the journal Manager and the service; it is never moved into
  a filesystem adapter.
- A storage port may be revisited when a second adapter (connector or cloud replica) is
  actually built. Until then, `WorkspaceStorage` must not be described as approved or
  implemented.

### Wording disposition (N1)

Every clause of the original Decision is accounted for, so no reader has to guess which text is
in force. Status stays **Proposed** throughout; nothing here approves the port.

| Original clause | Disposition |
|---|---|
| Opening: "implemented at the initial v1.0 phase" | **Superseded.** v1.0 does not implement it |
| The `WorkspaceStorage` interface block (`Stat`, `List`, `Read`, `Write`, `Rename`, `Delete`) | **Superseded as a v1.0 deliverable.** Retained only as an illustration of the future direction |
| Rule 1: workspace ID plus relative path; absolute paths never cross the port | **Retained as direction.** The same rule is enforced today by `fsroot`, ADR-0005 Amendment 2 §3–§4, and `docs/DESIGN-WORKSPACE-ACCESS.md` §3.1 |
| Rule 2: `Write` carries an expected hash | **Retained as direction.** Optimistic concurrency is still intended |
| Rule 3: adapters `LocalFS`, `ConnectorProxy`, `CloudReplica` | **Retained as direction; none exists** |
| Rule 4: each build constructs only its own adapters | **Retained as direction.** It constrains ADR-0011 |
| Rule 5: mode mismatch fails closed at startup | **In force, independently of this ADR** (ADR-0004, ADR-0010) |
| Rule 6: no speculative methods | **Retained as direction** |
| Consequences: service layer testable with a fake adapter | **Withdrawn as a v1.0 claim**; a fake adapter is not part of v1.0 |
| Consequences: cloud build has no filesystem code path by construction | **Retained as a target property**, achieved by build separation rather than by this port |
| Open questions (package location, pagination, error mapping) | **Deferred** with the port |

Reading rule for reviewers: the interface block is history, the four v1.0 responsibility
bullets above are current, and `docs/ARCHITECTURE.md` §5 is the normative statement that
`WorkspaceStorage` is not a v1.0 abstraction.
