# ADR-0012: Cloud Sync and Conflict Resolution

- Status: **Proposed** (not approved; not implemented)
- Date: 2026-11-24
- Decisions: D12, D13

## Context

A cloud replica allows reading notes when the local device is offline. That creates a second
copy of mutable content and an obvious failure mode: two writers, no transaction, and a
temptation to resolve conflicts by overwriting. Silent last-writer-wins would destroy user
work — the exact failure this project exists to avoid.

## Decision

### Authority

1. **Local Markdown remains canonical.**
2. **A cloud replica is derived.** It is regenerated from local content when in doubt.
3. **Remote live editing through an authorized connector may modify local canonical files.**
   In that path the write happens on the device, through `os.Root`, and is journaled like a
   local edit.
4. **When the local device is offline, cloud replicas may be read.**

### Offline edits

5. An edit made against a replica while the device is offline is stored as a **pending
   change**, never promoted to canonical content.
6. Pending changes carry: workspace ID, note ID, base revision, base content hash, new
   content hash, author, timestamp, and device.
7. A pending change is only applied to the local file when the device reconnects and
   reconciliation succeeds.

### Reconciliation

8. On reconnect, each pending change is compared against the local base:
   - base hash equals current local hash → apply, producing a new local revision;
   - local hash differs → **conflict**.
9. **Conflicts preserve both versions.** The local file is never overwritten. The incoming
   version is written as a conflict sibling (for example
   `note (conflict device-<id> 2026-11-24).md`) and a conflict record is created.
10. Conflict resolution is **explicit**: the user chooses keep-local, keep-incoming, or
    merge. No automatic merge, no last-writer-wins, no silent overwrite.
11. Deletions propagate only as explicit tombstones with a recorded base hash; a delete that
    races an edit is a conflict, not a deletion.

### Enablement and transport

12. Synchronization is **opt-in per workspace**, disabled by default, with recorded consent.
13. Only explicitly selected workspaces are replicated; never the whole disk, never
    automatic discovery.
14. **Git Remote is the preferred candidate transport for cross-device version
    synchronization**, subject to a separate ADR. This ADR does not select a transport.

## Consequences

- Conflict UX is required before sync can ship; without it, sync must not be enabled.
- Replica storage holds revisions and pending changes; it is disposable.
- Sync throughput and offline duration are bounded by manifest size; acceptable for
  Markdown.
- Every sync operation is auditable (who, which device, which base hash).

## Alternatives rejected

- Last-writer-wins: silent data loss.
- Automatic three-way merge: unsafe without user confirmation for prose.
- Cloud as source of truth: contradicts ADR-0002.
- Continuous whole-workspace upload: privacy risk and bandwidth waste.

## Open questions

- Conflict file naming and UI presentation.
- Whether Git Remote merges on a per-device branch or a shared branch.
- Replica revision retention and garbage collection.

## Related

ADR-0002, ADR-0011, ADR-0013, ADR-0014; `docs/PRD.md` FR-12…FR-14.
