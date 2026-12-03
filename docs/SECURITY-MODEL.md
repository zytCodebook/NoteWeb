# DevKnowledge — Security Model

| Field | Value |
|---|---|
| Document | Security Model |
| Version | 1.3 (feasibility review) |
| Date | 2026-11-27 |
| Status | Gate A approved on 2026-11-28 |

## Decision status vocabulary

- **Confirmed** — approved (accepted ADR). **Proposed** — awaiting approval.
- **Deferred** — direction accepted, not implemented in this phase.

## 1. Assets

| Asset | Where | Loss impact |
|---|---|---|
| Note content | Local workspace files | Irreplaceable user data |
| Git history | Local repository | Loss of provenance |
| Index | Local MySQL | Rebuildable; no loss |
| Session credential | Cookie / token file | Local API access |
| Device identity | Connector keypair (future) | Remote access to registered workspaces |
| Cloud credentials | Cloud (future) | Tenant-wide access |

## 2. Actors and trust

| Actor | Trust | Capability |
|---|---|---|
| Local OS user | Trusted | Reads files, owns the process |
| Local browser page | Untrusted until Origin/Host validated | May issue requests to loopback |
| Local malware as same user | Out of scope | Equivalent to the user |
| Cloud user | Authenticated, least privilege | Workspace-scoped replica reads; writes only through authorized connector operations; never local paths |
| Connector | Semi-trusted device agent | Operation-scoped actions on registered workspaces |
| Reviewer agents | Restricted | Read-only evidence, approved documents only |

## 3. Trust boundaries

1. Browser → local API (loopback).
2. Local binary → filesystem (`os.Root` root boundary).
3. Local binary → MySQL (local socket/TCP).
4. Local device → cloud (HTTPS, future).
5. Cloud → connector (outbound device channel, future).
6. Repository → reviewer agents (read-only copies, document uploads).

## 4. Local mode controls

**Confirmed** (ADR-0004):

- Bind `127.0.0.1` only; never `0.0.0.0`.
- `Host` allowlist: `127.0.0.1:<port>`, `localhost:<port>`. Reject others with 400.
- `Origin` allowlist for state-changing requests; reject mismatches with 403.
- **Session issuance:** `GET /api/session` validates `Host` always, validates `Origin` when
  present, and treats `Sec-Fetch-Site` as an additional signal (`same-origin` or `none`
  expected). It sets `dk_session` (`HttpOnly`, `SameSite=Strict`, `Path=/`) and a readable
  `dk_csrf` cookie, and returns `{ "csrf": "<value>" }`. The response carries the session
  value solely in the `Set-Cookie` that issues `dk_session`. The value is inaccessible to
  application JavaScript and absent from the built bundle, `localStorage`, and `sessionStorage`.
  The bootstrap authenticates each cookie pair with a server key kept in process memory.
- **CSRF:** state-changing requests **must** carry `Origin`; missing → 403, mismatched → 403.
  They must also send `X-DevKnowledge-CSRF` equal to `dk_csrf` (double-submit); absent or
  mismatched → 403. `Host` validation still applies.
- **Reserved paths:** the static handler resolves `/healthz` and `/api/*` as API routes, and
  returns 404 for any dot-prefixed first segment (`/.git`, `/.env`) and for `..` traversal,
  **before** SPA history fallback. Only `/assets/*` and known files are served.
- The CLI credential-file rule applies if a future CLI client calls the local HTTP API.
  The planned maintenance commands use local configuration directly. Gate B has no CLI HTTP
  token provisioning flow.
- Typed errors; no absolute paths in responses or logs beyond the workspace display name.

**Residual risks, stated explicitly:** loopback HTTP cannot set `Secure`; a local process
running as the same Windows user can call the session bootstrap and API; browser
extensions with host permissions can attempt requests (blocked by Origin/CSRF, not by
identity). The OS user boundary is the real boundary.

### Local Markdown rendering

**Confirmed v1.0 policy.** Preserve the source Markdown. Show inert fallbacks for unsupported
raw HTML, SVG references, and remote images in both reading and preview.

Editor preview submits the buffer to the same loopback server renderer through an
Origin-, session-, and CSRF-protected request. The preview route writes no persistent
state, and its response is marked `no-store`. A staged image URL uses the stage ID and
document binding and is authorized again at the image endpoint.

Reading and editing preview share one renderer. Disable raw HTML, escape text tokens, and
sanitize the rendered DOM using an allowlist of elements and attributes. Validate each URL
before creating a link or image. Internal note links and images resolve through the registered
workspace and local API. External HTTPS/HTTP links require an explicit user action in the
browser. Render external images as placeholders to avoid automatic external requests.
Reject executable URL schemes and inline data URLs supplied by Markdown.

Run Mermaid in strict mode with a reviewed SVG allowlist. Disable interactive diagram links
and HTML labels. On failure show escaped source and a message. Accept bounded raster images
through the attachment path and reject authored SVG files. Serve
verified image types with `X-Content-Type-Options: nosniff`. Use a CSP with self-hosted
scripts, styles, images and API connections, `object-src 'none'`, `base-uri 'none'`, and
`frame-ancestors 'none'`. Verify the actual Vite production output and Mermaid assets against
that policy. Apply the image limits in the [workbench design](DESIGN-WORKBENCH.md#3-save-draft-and-conflict-flow). Return
typed client errors and keep raw paths, Markdown and parser errors out of logs.

The [Phase 1 test specification](PLAN-PHASE1.md#2-test-specification) covers DOM behavior,
automatic requests, attachments, and fallbacks. Validate the renderer and actual asset bundle
against the browser fixtures before enabling the feature.

## 5. Filesystem containment

**Git inspection:** Only a verified registered worktree root with in-root Git metadata and
object stores is eligible. `os.Root` covers the application's content operations. The Git
process uses the separate gate, executable and environment controls, bounded runtime, and
output validation in [ADR-0006 Amendment 2](adr/0006-git-read-only.md#amendment-2--git-workspace-scope).

**Confirmed** (ADR-0005), implementation deferred to v1.0:

- **Lexical validation first.** Reject absolute paths, drive letters, UNC paths, `\\?\` and
  `\\.\` device prefixes, alternate data streams, reserved device names (`CON`, `NUL`,
  `COM1`…), trailing dots or spaces, empty segments, `.`/`..`, control characters, and
  over-long segments — **before** any Win32 path-resolution call.
- **Relative paths only.** Validated paths are joined inside `os.Root`; absolute results from
  `GetFullPathNameW` are never passed to `os.Root`.
- **Containment by resolution, not prefixes.** `os.Root` resolves components openat-style; a
  symlink or junction that escapes the root fails. String-prefix comparison is never the
  containment check.
- **8.3 is not a validation step.** `GetLongPathNameW` is used only for display or for
  existing paths, never for a target that may not exist.
- **Resolution and reparse points.** `os.Root` resolves components openat-style. A reparse
  point is refused with `E_PATH_OUTSIDE_ROOT` for an absolute symbolic link, an escaping
  target or a target the application cannot verify. A junction or relative link with a
  separately verified in-root target is refused with `E_PATH_REPARSE`.
  `os.Root` documentation states its methods do not prohibit traversal of
  filesystem boundaries or bind mounts, so containment is not delegated to `os.Root` alone.
- **8.3 aliases are not identity.** A path that only the OS can resolve through an 8.3 alias is
  rejected (`E_PATH_SHORTNAME`) rather than indexed twice. `GetLongPathNameW` is used only for
  display, and only for existing paths.
- **Two containment domains.** The workspace root and the application-data root are separate
  `os.Root` handles. A relative path from one is never passed to the other; the single
  cross-root move (trash publication and restore) derives both endpoints from `Root.Name()` plus
  validated segments and re-resolves them. String-prefix containment is forbidden.
- **Registration identity.** Overlap and replacement checks compare volume serial and file
  ID, not path strings.
- **Runtime authorization for mutations.** Every mutation re-checks the workspace's current
  capabilities and is refused with `E_WORKSPACE_READ_ONLY` on a read-only workspace; the OS
  permission is a second, independent authority (`E_OS_ACCESS_DENIED`, never retried around).
  Indexing and reading never require write authorization.
- **TOCTOU.** Validation happens before open; the open through the root is authoritative.
- Detailed matrix in [DESIGN-WORKSPACE-ACCESS.md](DESIGN-WORKSPACE-ACCESS.md).

## 6. Cloud mode controls (target, not implemented)

- HTTPS mandatory; HSTS at the edge; no plaintext listener.
- Cloud user authentication; server-side sessions or short-lived tokens with rotation.
- Workspace-level RBAC; every query filtered by authorized workspace IDs.
- Rate limiting per user and per endpoint; request size limits.
- Audit log for authentication, authorization changes, and write operations.
- Secrets from environment/secret manager; never in images or repositories.
- Cloud backend has no network path to local files and no local FS adapter compiled in.

## 7. Connector controls (deferred)

- Device keypair generated locally; registration via one-time code; revocable per device.
- Outbound TLS only; no inbound listener.
- Short-lived, operation-scoped tokens: `(workspace_id, relative path, verb)`.
- Local re-validation through `os.Root` on every operation.
- No arbitrary path strings accepted; no directory listing outside registered roots.
- Full audit log; revocation takes effect on the next token exchange.
- Cloud login alone grants nothing on the device; per-workspace consent is required.
- A connector operation is a **canonical write** executed on the device after local
  `os.Root` validation. A cloud replica edit is a **pending change**, never a canonical
  write (ADR-0012).

## 8. Reviewer and upload policy

**Confirmed** (ADR-0009, Amendment 1). This section is a summary; **[AGENTS.md](../AGENTS.md)
§4 is normative** if the two ever disagree.

Writing authorization:

- **One authorized writer at a time.**
- **Codex is the default implementation writer** for application code, tests, migrations and
  build configuration.
- **DeepSeek Harness is read-only by default.** It may write documentation only after an
  explicit, scoped, pre-recorded human authorization naming the agent, task, allowed paths and
  date/expiry. When read-only cannot be enforced, an isolated exported copy is mandatory and
  tree hashes are recorded before and after review.
- **Gemini Desktop is an independent reviewer and never writes** to the repository.
- Commit and push always require explicit owner approval, for every agent.

Upload allowlist (exactly the AGENTS.md §4 list):

| May be uploaded | Never uploaded |
|---|---|
| `README.md`, `AGENTS.md`, `.gitignore` | User Markdown notes |
| `docs/PRD.md`, `docs/ARCHITECTURE.md`, `docs/DATABASE.md` | Workspace contents, journal, trash state |
| `docs/SECURITY-MODEL.md`, `docs/PLAN-PHASE0.md` | `.env`, tokens, secrets, private keys |
| `docs/DESIGN-WORKSPACE-ACCESS.md`, `docs/DECISION-LEDGER.md` | Database dumps |
| `docs/adr/*.md` | Logs containing absolute paths; screenshots of personal folders |

- Each upload batch is listed in a manifest and authorized by the project owner, per batch.
- The owner reviews the full Gate A set locally. The MySQL setup guide and supporting discovery,
  workbench, local-data, and Phase 1 documents stay in local review. Gemini's optional review
  covers the allowlisted subset in that batch.
- Findings carry severity, owner, and resolution state; `blocking` findings need owner sign-off.
- The application data directory, journal, quarantine records and trash are never uploaded and
  never included in a review copy.

## 9. Threat summary

| Threat | Mode | Control | Residual |
|---|---|---|---|
| Drive-by request to localhost | Local | Host/Origin/CSRF | Browser extensions |
| DNS rebinding | Local | Host allowlist | None known |
| Symlink/junction escape | Local | `os.Root` + file-ID checks + reparse rejection | Kernel bugs |
| One file, two identities (8.3 alias, junction) | Local | Alias and reparse rejection; enumeration-based names | Third-party tools writing aliases |
| Mutation on a read-only workspace | Local | Capability check at operation time + OS permission | Misconfigured ACLs on a read-write registration |
| Malicious Markdown | Local | Shared renderer, URL allowlist, resource policy and CSP in §4 | User-opened external links and renderer implementation defects |
| Credential theft by JS | Local | HttpOnly cookie, no token in JS | XSS in the app itself |
| Tenant crossing | Cloud | RBAC + query filtering + tests | Implementation bugs |
| Connector abuse | Connector | Scoped tokens, consent, revocation, audit | Compromised device |
| Document upload leakage | Governance | Manifest, allowlist, owner approval | Human error |

## 10. Verification checklist (Gate B)

Each item maps to an executable row in [PLAN-PHASE0.md](PLAN-PHASE0.md) §7. The row number is
part of the contract; a check without a row is not verified.

| Check | Test / method | PLAN row |
|---|---|---|
| Foreign `Host` → 400 | `TestHostValidation` | 15 |
| `GET /api/session` with a foreign `Origin` → 403, no cookies | `TestSessionOriginForeign` | 16 |
| `GET /api/session` with an allowlisted `Origin` → 200 and both cookies | `TestSessionOriginMatch` | 17 |
| `GET /api/session` with no `Origin` → 200, body is `{"csrf":…}` only | `TestSessionOriginAbsent` | 18 |
| `Sec-Fetch-Site: cross-site` → 403 | `TestSessionSecFetchSite` | 19 |
| Foreign `Origin` on a state-changing request → 403 | `TestOriginValidation` | 20 |
| Missing `Origin` on a state-changing request → 403 | `TestOriginMissing` | 20 |
| Missing or mismatched CSRF header → 403 | `TestCSRFRequired` | 21 |
| `dk_session` is `HttpOnly`, `SameSite=Strict`, `Path=/`; `dk_csrf` is readable; neither is `Secure` on loopback HTTP | `TestSessionCookieAttributes` | 22 |
| The response carries the session value only in the issuing `Set-Cookie`. The body carries only a distinct `csrf` value. The built SPA has no `dk_session` reference. | `TestSessionValueNotDisclosed` (PLAN §7.5) | 23 |
| Reserved paths (`/.git/config`, `.env`, `/api/unknown`) → 404 before fallback | `TestReservedPaths` | 24 |
| The embedded SPA is real content, not a 200 from fallback: assets resolve, bytes match the build, unknown asset → 404 | `TestEmbeddedAssets` | 25 |
| No hardcoded secrets in the built bundle or source | `TestBundleCredentialScan` | 26 |
| Git status/log leave `.git/index`, config, refs and staging byte-identical | `TestStatusDoesNotWriteIndex` | 27 |
| `MODE=cloud` fails closed with "unsupported in this build" | startup test | 14 |
| Capability revocation mid-operation → `E_WORKSPACE_READ_ONLY`, no mutation | `TestReadOnlyRevocation` | — Phase 1 |
| Logs contain no absolute workspace paths | review of the run log | 31 |

Checks owned by later phases, listed here so the harness exists first: trash durability (row 28),
journal idempotency (row 29), path identity folding (row 30). They are not Gate B exit
criteria.
