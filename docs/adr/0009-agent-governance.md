# ADR-0009: Agent Roles and Review Isolation

- Status: Accepted (amendment 1, 2026-11-25)
- Date: 2026-11-24
- Decisions: D10; refinement R7

## Context

Multiple AI agents participate: one writes code, one reviews locally, one reviews
documents. Without explicit permissions, a reviewer can mutate the thing it reviews, and an
upload can leak private notes. Review value collapses if the reviewer's environment differs
from the artifact under review.

## Decision

- **Codex** is the default implementation writer: application code, tests, migrations, and
  build configuration.
- **DeepSeek Harness** is read-only by default. It may write only after an explicit, scoped
  human authorization recorded before work starts (see Amendment 1). Default-mode
  enforcement: a read-only checkout, or an isolated exported copy with tree hashes recorded
  before and after review.
- **Gemini Desktop** reviews documents only; uploads are allowlisted (see `AGENTS.md` §4),
  listed in a manifest, and authorized per batch by the owner.
- Findings carry severity, location, owner, and state; `blocking` findings require owner
  sign-off before a gate closes.
- No agent approves its own work.

## Consequences

- Review is reproducible: the reviewer sees a fixed artifact and records its hash.
- Secrets and user content are excluded from uploads by an allowlist, not by judgment.
- The owner is the single approval authority.
- A reviewer that cannot enforce read-only must work on a copy, which costs disk and time.

## Alternatives rejected

- One agent writes and approves: no independent check.
- Reviewers with write access: an reviewed artifact can change under review.
- Free-form uploads: inevitable leakage of private notes.

## Related

`AGENTS.md`, `docs/PLAN-PHASE0.md` §2.

## Amendment 1 — 2026-11-25

Approved by the project owner. Records the collaboration policy and a one-time exception.

### Policy

1. One authorized writer at a time.
2. Codex is the default implementation writer.
3. DeepSeek Harness is read-only by default.
4. DeepSeek may write only after explicit human authorization for a scoped task, recorded in
   advance with agent, task, allowed paths, date, and expiry or "one pass".
5. Gemini Desktop remains an independent reviewer and never writes.
6. Git commit and push always require explicit human approval.
7. Authorship is attributed truthfully; an exception is recorded, not reassigned.

### Stage A exception record

| Field | Value |
|---|---|
| Agent | DeepSeek Harness |
| Authorization | Project Owner |
| Date | 2026-11-24 |
| Scope | Stage A documentation baseline — the 24 files existing at audit time (`README.md`, `AGENTS.md`, `docs/**`), plus the authorized `docs/DECISION-LEDGER.md` |
| Nature | One-time authorized documentation-writing exception, closed on completion |
| Second pass | Separately authorized remediation passes on 2026-11-25 (audit fixes; `F-2026-11-25-01` through `F-2026-11-25-09`), documentation only, plus creation of `docs/LOCAL-MYSQL-SETUP.md` |
| Final pass | Separately authorized documentation-only remediation on 2026-11-25 for the Codex review findings C1–C3, M1–M6 and N1–N3, within the same documentation scope (`README.md`, `AGENTS.md`, `docs/**`), one pass, no application code |

The exception does not alter the default policy and is not a precedent for application code.

### Consequences

- The original "only writer" wording is superseded by the policy above; the review-isolation
  requirement remains for default read-only reviews.
- Each authorized write must leave a record in `AGENTS.md` or in this ADR.
- Unauthorized writes are a blocking review finding.

