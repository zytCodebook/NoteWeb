# ADR-0004: Security Architecture — Local, Cloud, and Connector

- Status: Accepted (amendment 1, 2026-11-28)
- Date: 2026-11-24
- Decisions: D4 (A+)

## Context

Three runtimes will exist: a loopback-only local binary, a public cloud backend, and a
local connector that bridges them. A single "add a token" design would be wrong for all
three. The local API is reachable by any local process and by any page the browser loads,
so authentication alone is insufficient; the cloud must never treat a logged-in user as
authorization to touch a device's files.

## Decision

### Local mode

- Bind `127.0.0.1` only.
- `Host` allowlist (`127.0.0.1:<port>`, `localhost:<port>`); reject with 400.
- `Origin` allowlist for state-changing requests; reject with 403.
- Session cookie: `HttpOnly`, `SameSite=Strict`, `Path=/`. Credentials are never exposed to
  frontend JavaScript, never in `localStorage`, never in the bundle.
- CSRF: state-changing requests additionally require a custom header.
- If a future CLI calls the local HTTP API, its credential file uses restrictive permissions
  and stays outside static serving. Gate B maintenance commands read local config directly.

### Cloud mode

- HTTPS mandatory; HSTS at the edge; no plaintext listener.
- User authentication with server-side sessions or short-lived rotated tokens.
- Workspace-level RBAC; every query filtered by authorized workspace IDs.
- Per-user and per-endpoint rate limiting; request size limits.
- Audit log for authentication, authorization changes, and writes.
- Secrets from environment or a secret manager.

### Connector

- Independent device identity (keypair), registered with a one-time code.
- Authenticated **outbound** connection only; no inbound listener.
- Short-lived, operation-scoped credentials: `(workspace_id, relative_path, verb)`.
- Per-workspace consent before any remote access or sync.
- Device authorization is revocable; revocation applies at the next token exchange.

## Consequences

- Two auth stacks share middleware interfaces but not code paths; the mode selects one.
- A cloud login grants nothing on a device without an authorized connector.
- Residual local risk is documented and accepted: same-OS-user processes can reach the API;
  loopback HTTP cannot set `Secure`; browser extensions may attempt requests and are blocked
  by Origin/CSRF, not identity.
- Any future feature that widens these boundaries requires a new ADR.

## Alternatives rejected

- LAN binding: contradicts local-first, exposes the service to the network.
- No auth on loopback: any local process or drive-by page could mutate files.
- Cloud-issued tokens accepted by the connector without device binding: a stolen user
  session would become remote file access.

## Related

ADR-0005, ADR-0011, ADR-0013, ADR-0014; `docs/SECURITY-MODEL.md`.

## Amendment 1 — Local rendering boundary

**Accepted on 2026-11-28.** Use one renderer for reading and preview and preserve original
Markdown. Show inert fallbacks for raw HTML, authored SVG references, and remote images.
Local images require authorized resolution and verified raster types and limits. Allow strict
Mermaid flowcharts and sequence diagrams under an SVG allowlist and CSP. Require user action
for external HTTP or HTTPS navigation. Verify production assets, fallbacks and network behavior
in P1-RENDER-01. See the [security model](../SECURITY-MODEL.md#local-markdown-rendering).
