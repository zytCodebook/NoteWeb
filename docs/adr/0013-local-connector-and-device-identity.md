# ADR-0013: Local Connector and Device Identity

- Status: **Proposed** (not approved; not implemented)
- Date: 2026-11-24
- Decisions: D11-C

## Context

Remote live access requires the cloud to reach content that lives on a user's device. The
naive design — a cloud service with a network path to a local folder — is both a security
disaster and a violation of local-first. A connector can provide access if it is strictly
outbound, device-scoped, and operation-scoped.

## Decision

- A **local connector** runs on the user's device in a later phase. It is not part of
  Phase 0 or the initial v1.0 phase.
- It establishes an **authenticated outbound connection** to the cloud; it opens **no
  inbound listener**.
- It has an **independent device identity** (keypair), registered through a one-time code
  and revocable per device.
- It accesses **only explicitly registered workspaces**, re-validating every path with
  `os.Root` locally.
- It accepts **only authorized workspace-scoped operations** of the form
  `(workspace_id, relative_path, verb, expected_hash)`.
- It **never exposes arbitrary filesystem paths** — not in requests, responses, logs, or
  errors.
- It uses **short-lived access credentials**; revocation takes effect at the next token
  exchange.
- It writes an audit log of operations and denials.

## Consequences

- Cloud users cannot enumerate or read local files by authenticating; a device must be
  online, registered, consented, and authorized.
- The connector becomes the highest-risk component and needs its own threat model and
  review before release.
- Cloud availability is bounded by device reachability; the replica path (ADR-0012) covers
  offline reads.
- Device revocation must be tested end to end.

## Alternatives rejected

- Cloud-side mount of a local share: violates the trust boundary.
- Reverse proxy or port forwarding: exposes a local listener to the network.
- Long-lived device tokens: revocation becomes slow and blast radius large.

## Open questions

- Transport (mTLS vs signed short-lived tokens over TLS).
- Update and rollback mechanism for the connector.
- Device registration UX and recovery after device loss.

## Related

ADR-0004, ADR-0011, ADR-0012, ADR-0014.
