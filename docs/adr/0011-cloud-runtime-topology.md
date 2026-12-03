# ADR-0011: Cloud Runtime Topology

- Status: Accepted (target architecture; not implemented)
- Date: 2026-11-24
- Decisions: D11-B

## Context

A cloud deployment is planned for the future hybrid phase. Decisions made now must not
force a specific vendor, and must not create a path by which the cloud reaches a user's
local disk.

## Decision

- The Go backend can be deployed on a cloud server.
- **Docker Compose is the recommended initial mechanism**, not an immutable decision; a
  later orchestrator may replace it.
- **HTTPS is mandatory**; TLS terminates at a reverse proxy or managed edge.
- Cloud MySQL and cloud workspace storage are separate from local infrastructure.
- **The cloud service must never assume direct access to local computer files.** Local
  content is reachable only through an authorized connector (ADR-0013 `Proposed`).
- Cloud content is a derived replica; the local device remains authoritative (ADR-0002).
- Bind the cloud process to the container network, never to a public interface directly.

## Explicitly unresolved

Not frozen here; to be decided in the future cloud implementation phase:

- Cloud provider and region strategy.
- Identity provider and session mechanism.
- Multi-tenant model (single-tenant per deployment vs shared tenancy).
- Cloud database vendor or managed service.
- Object storage choice for replicas.

## Consequences

- Cloud work cannot begin before a separate approved plan.
- The local and cloud binaries share `internal/service` but not storage adapters.
- Replica data is disposable; rebuilding from the local device is the recovery path.
- Any cloud feature that makes the replica authoritative requires a new ADR.

## Alternatives rejected

- Committing to one provider now: premature and unnecessary.
- Cloud backend reading a mounted local share: violates the trust boundary and local-first.
- Kubernetes from day one: operational overhead with no current requirement.

## Related

ADR-0002, ADR-0004, ADR-0012, ADR-0013, ADR-0014.
