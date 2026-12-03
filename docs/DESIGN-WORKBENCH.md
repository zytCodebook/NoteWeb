# DevKnowledge — v1.0 Workbench and Local API Design

| Field | Value |
|---|---|
| Version | 0.4 |
| Date | 2026-11-28 |
| Status | Confirmed v1.0 design baseline. UI and API behavior require Phase 1 verification. |
| Implementation phase | Phase 1 / initial v1.0 |
| Sources | [PRD requirements](PRD.md#7-functional-requirements), [product decisions](PRODUCT-DISCOVERY-TRACKER.md#最终产品与-ui-方案), [system architecture](ARCHITECTURE.md#v10-product-responsibilities) |

The PRD and accepted ADRs supply the requirements and constraints. The page routes,
component state, breakpoints, API names, and wire shapes below define the initial implementation baseline.
The [Phase 0 plan](PLAN-PHASE0.md#8-out-of-scope-for-phase-0) defines the engineering bootstrap.

## 1. Page structure and entry points

| Page and route | Main content and interaction | Empty or unavailable state | PRD |
|---|---|---|---|
| Workbench `/` | On startup show Continue Last Work, recent documents newest first, global search, New Note, and New Project. Each recent item shows its workspace or project. | First use offers workspace registration or New Note. New Note asks for a writable workspace or leads to registration. A missing recent document shows its unavailable state and gives a route back to its workspace. | FR-16, FR-17 |
| Personal Knowledge `/knowledge` and `/knowledge/:workspaceId` | List registered workspaces, mark read-only access, activate one workspace, and open its real file tree and shared document view. Workspace actions open read-only Git status and history or trash with restore confirmation. | No workspaces offers registration. An empty folder permits note creation when writable. A missing or replaced root shows its registration status without discarding session state. | FR-1–FR-4, FR-7–FR-8, FR-15, FR-18–FR-20 |
| Project Center `/projects` and `/projects/:projectId` | List and create projects. Overview shows name, description, and phase, document shortcuts, and entries for roadmap, tasks, and tests. Open documents through the shared view. | An unbound project can edit its project information and rules. Document actions explain how to bind a workspace. Unconfigured shortcuts can be set to an existing document in scope. | FR-31–FR-33, FR-36 |
| Project settings `/projects/:projectId/settings` | Edit metadata, select a registered workspace, select its root or a subdirectory, and preview which shortcuts a binding change affects. | A missing binding or unavailable directory preserves project metadata and offers rebinding. | FR-31–FR-33 |
| Project rules `/projects/:projectId/rules` | Show global rules with their source, edit project rules, select document references, and preview, copy, or download `AGENTS.md`. | An unbound project can preview and export its rules. Document selection becomes available after a valid binding. | FR-34–FR-36 |
| Settings `/settings` | Manage global rules and select Light, Dark, or System appearance. | With zero global rules, project rules remain usable and the editor offers a way to add a global rule. | FR-30, FR-34 |

An open document has a workspace and may have a project context. Selecting a search result
activates its workspace before opening the document. Project context controls navigation,
shortcuts, and reference selection. The shared document view uses the same reader and editor
for knowledge notes and project documents. A relative note link to the same workspace outside
the current project's document scope opens in Personal Knowledge after normal access checks.
Add or edit flat tags in the document's Markdown front matter and save through the ordinary
editor. The indexed tag filter preserves each result's original directory path.

When startup is read-only because of the database or its migration state, keep browsing and
reading available and show the reason and recovery guidance from the
[runtime state table](ARCHITECTURE.md#8-runtime-states) (FR-9 and FR-10).

### Reading and editing layout

| State | Left | Main | Right |
|---|---|---|---|
| Reading | Workspace tree | Title and rendered Markdown | Heading outline with jump and scroll tracking, omitted when there are no navigable headings |
| Editing, preview closed | Workspace tree | Markdown source | Outline in its prior visibility state, when available |
| Editing, right preview | Workspace tree | Markdown source | Rendered preview in the outline's place |
| Editing, full preview | Workspace tree when space allows | Rendered preview and Return to Source action | Hidden until the preview closes or layout changes |
| Editing, side by side | Workspace tree when space allows | Markdown source and rendered preview | Hidden until the preview closes or layout changes |

Enter editing in source mode (FR-21). The first preview opens on the right when it fits. A full
preview can return to the source pane in one action. Keep the user's selected layout separate
from the effective layout imposed by width. Closing preview restores the previous outline
preference. Reflow keeps the tab, cursor, editor buffer, and scroll state.

Starting widths for Windows desktop verification use CSS pixels. Below 1,200, collapse the
outline first. Below 960, collapse the tree as well. Each sidebar opens temporarily from the
toolbar. Use full preview if the selected split layout has less than 880 pixels of usable
editor width, or if the right preview would leave the source unreadable. Restore the chosen
layout as soon as it fits. Validate the right-preview minimum, all breakpoints, and
text contrast in Light and Dark themes. Use solid surfaces for document, code, and tree content.

Step 3B retains document tabs for the current browser session when navigating between
workspaces. It measures usable width in the editor content. The browser-local appearance
preference stores the choice of Light, Dark, or System. Step 4B connects Find Note to the
derived index. It defaults to all workspaces from Workbench and the active workspace from
the reader. Filter labels come from `/api/tags`. The panel discards obsolete responses,
renders snippet segments as text, and follows the cursor to load another page. Opening a
result selects its workspace and document. An existing clean tab reloads the disk version.
An unsaved buffer retains its base and enters conflict when that version changes on disk.

`Ctrl+K` opens search in the current context, `Ctrl+S` saves the active editable document, and
`Esc` closes the topmost overlay. Each action also has a clickable control. When an overlay
closes, return focus to its opener when that control is still present.

Reading and preview share the Markdown renderer. Code highlighting falls back to plain text
for an unmarked or unknown language and copying returns the source code. A failed Mermaid
flowchart or sequence diagram shows its source and an inline message. Math is shown as source
text. Resolve link and image references relative to the opened document (FR-23, FR-29) before requesting the
resolved workspace-relative target. A missing target has an inline message. The server applies
the [workspace path checks](DESIGN-WORKSPACE-ACCESS.md#3-api-path-validation-relative-input-every-request)
to that target. Rendering uses the [local rendering policy](SECURITY-MODEL.md#local-markdown-rendering)
and local resources. External links require an explicit user action.

## 2. Workspace and document session

Use `(workspaceId, pathKey)` for canonical document identity when the path-key gate is satisfied.
Display the resolved `relativePath` and use it in API requests. When `pathKey` is unavailable, use
`(workspaceId, relativePath)` with the enumerated spelling for the reader tab. Healthy P1-A
instances also save exact-name recent locations in private `reading.json`. Reopening revalidates
the recorded workspace and file identity. The saved heading and offset restore the reading
position, and a document scroll offset is available if the heading disappears. Persistent
operations that require a canonical key wait until it can be verified. Project context and index row IDs are independent of
document identity. [Workspace read and path-key rules](DESIGN-WORKSPACE-ACCESS.md#31-directory-tree-and-markdown-reads)

| State | Owner | Restore behavior |
|---|---|---|
| Active workspace and navigation context | Browser | Activation changes the visible tree. Inactive workspace tabs kept in the session are available when the user switches back. A new startup shows the Workbench. |
| Open tab, local cursor, source text, scroll and preview state | Browser tab session | Tab and workspace switches restore the in-session state. Layout changes keep the edit buffer. |
| Recent documents, last successfully opened document, and reading anchors | Local application state | Restore across application restarts. Save opening order only after a successful document open. Position updates leave the recent order alone. Use heading anchor with scroll offset fallback. |
| Autosaved draft and base revision | Application data directory | On reopening a document after interruption, offer its persisted draft. If the base revision differs from disk or the original disappeared, preserve the draft and enter conflict handling. |
| Saved Markdown and attached images | Authorized workspace | Read them from the workspace. An index rebuild does not change document identity. |

If a search or navigation request returns after its view has changed, discard that UI response.
An in-flight save belongs to its document and still updates that document's session result.
Key an opened document by its server identity before creating a second tab for a spelling
variant. If an external rename or removal breaks the key, preserve the original draft under
the recorded identity and offer comparison when possible, copy, or explicit discard.

For in-app rename, resolve any dirty buffer, persisted draft, or staged
image first through Save, Discard Changes, or Cancel. The server rechecks draft state and the
expected revision under writer exclusion. A failed save or rename preserves the current
reference and draft. After a successful rename the browser rekeys open tabs and recent
positions from the returned canonical identity. Reconcile saved relative assets before a
cross-directory rename. External rename retains the draft under its original key and offers
an explicit copy flow. Verify this behavior in P1-EDIT-01.

## 3. Save, draft, and conflict flow

`revision` is an opaque API value backed by a hash of the saved bytes. `expectedRevision`
comes from the last successful open or save. A file watcher can trigger a refresh or notify
an editor, and the save path compares the base with the actual file. A conflict response keeps
the original and the draft. Saving a copy requires an explicitly chosen unused destination
and normal write authorization. Reload and discard requires confirmation.

| Event | Behavior and next state |
|---|---|
| User edits a document | Mark it Unsaved and schedule an app-data draft write. Each draft write carries the document base and expected draft version. Draft acknowledgements apply only to the submitted version. |
| User saves | Send a snapshot of the buffer and its `expectedRevision`. Enter Saving. Serialize this client's saves by document. Keep any edits that arrive while the request is outstanding in the buffer. |
| Canonical write succeeds | Return the saved revision and indexing state. Mark the submitted snapshot Saved. If the editor advanced while saving, rebase its newer draft to the new revision and keep it Unsaved. Use version-conditional draft cleanup for the persisted snapshot that was saved. |
| Canonical write succeeds and index update fails | Show Saved with indexing pending. The journal retains the work for replay. The UI offers a refresh of index status without repeating the file write. |
| Revision mismatch or original disappeared | Enter Conflict. Preserve local edits. Offer to compare with the current file if present, save a copy, or discard and reload. If the file disappeared, discard returns to the tree after confirmation. |
| Other failure before a confirmed write | Show Save Failed and keep the buffer and known draft. A retry compares the latest disk state. If a response is lost, re-read and compare with the submitted snapshot before deciding whether another file write is needed. |
| User closes a dirty tab | Offer Save and Close, Discard Changes, or Cancel. Close after a successful save of the current buffer or after explicit discard and draft cleanup. Retain the tab if save fails, conflict persists, or more edits arrived. |
| Workspace permission or database health changes | Update available actions while keeping current edits. Respect any typed rejection from the server. Drafts already persisted remain recoverable. |

```mermaid
sequenceDiagram
    participant Editor
    participant API
    participant Service
    participant Journal
    participant Filesystem
    participant Index
    Editor->>API: Save buffer and expected revision
    API->>Service: Authorized workspace request
    Service->>Service: Check current revision and capability
    alt Base matches and write is allowed
        Service->>Journal: Record intent and persist recovery bytes
        Service->>Filesystem: Apply canonical save
        Service->>Journal: Record that the file is saved
        Service->>Index: Apply index change
        Index-->>Service: Current or pending reindex
        Service-->>API: Saved revision and index state
        API-->>Editor: Saved revision and index state
    else Base changed
        Service-->>API: Conflict with current revision if present
        API-->>Editor: Preserve edits and show conflict
    else Write is denied
        Service-->>API: Typed workspace or runtime error
        API-->>Editor: Preserve edits and show the reason
    end
```

The service follows the [existing save and journal flow](ARCHITECTURE.md#save-a-note).
It coordinates app writes for the same identity and checks the expected revision at the
write boundary. The platform behavior between the final check and replacement under concurrent
external writes still needs verification. Client drafts and journal spill solve different
problems. Drafts recover ongoing editor work. Spill provides recovery for a specific canonical
operation after the user invoked Save.

Step 3A accepts `draftVersion` on a canonical save to retire that exact autosave snapshot.
Draft reads include the current version after discard. Save as Copy reads the supplied draft
version and preserves the source draft. The backend uses `stagedImages` for stage IDs. A
stage response carries `stageId` and its proposed `relativePath`. Project-scoped editor
requests check the binding and inherit the workspace's access mode. A request outside
the current project binding returns `E_PROJECT_SCOPE`.

For pasted, selected, or dropped images, the editor stages the image in application
data and inserts the pending relative reference at the cursor. Preview can show the staged
image. The save must publish the image to the document's `assets/` directory before making
the Markdown reference authoritative. Failed saves retain staged data for retry. A persisted
draft retains its staged image references across a restart, with access rechecked when it is
reopened. Accept static PNG, JPEG, and WebP, up to 10 MiB of encoded image data and 4,096 pixels
on each axis. Check submitted type and decoded dimensions before staging. Read and preview use
the same verified media types and bounds. Give the asset a server-generated unique filename with
a matching extension. Publish without overwriting an existing asset and reuse a verified
publication on journal retry. A failed Markdown save leaves the draft and file recovery evidence.
Keep published assets available and clean eligible staging only under the local data policy.

Save as Copy uses the target's `assets/` directory for staged images and keeps the source
untouched. Before a cross-directory rename or copy, verify that already-published relative image
references still resolve safely and identify the same images from the target directory. If they
do not, stop with an explanation and retain the source and draft. Keep other Markdown links as
authored. Verify normal save, copy, collisions, interrupted publish, and image limits in P1-EDIT-01.

## 4. Local API conventions

- Use the existing same-origin, loopback HTTP server. Apply the documented session, Host,
  Origin, and CSRF rules in the [security model](SECURITY-MODEL.md#4-local-mode-controls).
  These endpoints are for Phase 1. `/healthz` and `/api/session` stay in the existing
  [bootstrap contract](PLAN-PHASE0.md#6-gate-b-tasks).
- Only registration takes an explicit absolute folder input. For reads and writes use a
  workspace ID and a validated slash-separated relative path. For an optional root directory
  omit its path, or send `null` in a JSON directory field. The service resolves that value to
  the registered root. Responses and errors carry safe context such as workspace ID and
  relative path as allowed by the workspace access model.
- `DocumentRef` carries `workspaceId`, the enumerated `relativePath`, and the server's `pathKey`.
  A read may return `pathKey: null` when canonical identity is unavailable. A `Document` also
  carries `markdown`, `revision`, and current capabilities. A `Project` carries `projectId`,
  `name`, `description`, `phase`, and a nullable binding of `workspaceId` and `directory`.
  The server applies current policy on every operation. Project-scoped requests revalidate the
  active binding and scope before accessing the resource.
- Failures use `error.code` and a safe `error.message`, with optional typed context. The
  [existing workspace error taxonomy](DESIGN-WORKSPACE-ACCESS.md#4-error-taxonomy) keeps its
  status codes. Use `E_REVISION_CONFLICT` (409) with the observed revision if
  present, and `E_DRAFT_VERSION_CONFLICT` (409) for concurrent draft edits. Database-down
  write rejection uses `E_DB_UNAVAILABLE` (503).
- Draft requests validate the recorded workspace-relative path and scope independently of
  whether the Markdown file still exists. Each draft lookup returns the current draft version,
  including when the draft is absent. Saving or discarding a version advances the version so
  a stale autosave cannot recreate a discarded draft. Active drafts are retained until a
  successful save or explicit discard under the [local data policy](DESIGN-LOCAL-DATA.md#1-application-data).

## 5. Workbench, document, and search endpoints

Each table row specifies a request and its successful result. `{w}` denotes the workspace ID.

| Method and route | Request | Successful result | PRD |
|---|---|---|---|
| `GET /api/workspaces` | Current session | Registry summaries with labels, availability, and access mode | FR-15, FR-18 |
| `POST /api/workspaces` | User-selected `rootPath`, `accessMode`, optional `displayName` | Registered workspace summary | FR-1–FR-2, FR-15, FR-18 |
| `PATCH /api/workspaces/{w}` | User-selected display name or access change for the existing root | Updated registration and validated capability summary. Later requests recheck the new permissions. | FR-1, FR-15, FR-18 |
| `GET /api/workspaces/{w}/tree` | Optional `directory`, optional `projectId` | One level of permitted directory entries with names, paths, and kinds | FR-3–FR-4, FR-18, FR-32 |
| `GET /api/workspaces/{w}/document` | `relativePath`, optional `projectId` | `Document` and whether an app-data draft is available | FR-3, FR-19, FR-22, FR-26, FR-32 |
| `POST /api/workspaces/{w}/preview` | `relativePath` and current Markdown buffer. Local session and CSRF required. | Safe rendered HTML. Available during database degradation. | FR-19, FR-22, FR-24 |
| `POST /api/workspaces/{w}/document` | Unused `relativePath`, optional `projectId`, and either blank creation or copy from a `sourceRelativePath` and `draftVersion` in the workspace | Created `Document` and index state | FR-3, FR-20, FR-27, FR-32 |
| `PUT /api/workspaces/{w}/document` | `relativePath`, optional `projectId`, `markdown`, `expectedRevision`, optional staged image references | Saved revision and `indexState` of `current` or `pending_reindex` | FR-3, FR-11, FR-23, FR-25, FR-27 |
| `POST /api/workspaces/{w}/document/rename` | `relativePath`, `newRelativePath`, `expectedRevision`, optional `projectId` | Updated `DocumentRef`, revision and index state | FR-3, FR-11, FR-32 |
| `DELETE /api/workspaces/{w}/document` | Query `relativePath`, `expectedRevision`, optional `projectId` | Trash entry ID and index state | FR-3, FR-8, FR-32 |
| `GET /api/workspaces/{w}/draft` | `relativePath`, optional `projectId` | Current draft version and either draft source with base revision and staged-image references or an absent draft | FR-26–FR-27 |
| `PUT /api/workspaces/{w}/draft` | `relativePath`, optional `projectId`, source, base revision, staged-image references, and expected draft version | Persisted draft version, without changing the Markdown revision | FR-26–FR-27 |
| `DELETE /api/workspaces/{w}/draft` | Query `relativePath`, optional `projectId`, and expected draft version | Acknowledgement of discard for that version | FR-26–FR-27 |
| `POST /api/workspaces/{w}/staged-images` | `multipart/form-data` image, `relativePath` of the intended document, optional `projectId` | Stage ID and proposed relative Markdown reference | FR-23 |
| `GET /api/workspaces/{w}/image` | `notePath`, `relativePath` resolved from the document image, optional `projectId` | Validated local image bytes in the authorized document context | FR-23–FR-24, FR-32 |
| `GET /api/workspaces/{w}/staged-images/{stageId}` | `notePath`, optional `projectId` | Staged preview image for that authorized document or recovered draft | FR-23–FR-24 |
| `GET /api/workspaces/{w}/trash` | Optional pagination | App-owned trash entry summaries | FR-8 |
| `POST /api/workspaces/{w}/trash/{entryId}/restore` | Entry ID after user confirmation, with an empty request body | Restored `DocumentRef` and index state | FR-8, FR-15 |
| `GET /api/workspaces/{w}/git/status` and `GET /api/workspaces/{w}/git/log` | Registered workspace and optional bounded history pagination | `available` and typed `reason` when unavailable. On success, `scope=workspace_root` and verified status paths or fixed repository history fields. | FR-7, ADR-0006 Amendment 2 |

Step 6A returns trash summaries from private application data. Restore refuses an
occupied path with `409 E_RESTORE_CONFLICT`, including `currentHash` and `trashHash`
for an occupied regular file. Successful note mutations may report `pending_reindex`
while the filesystem result is already present and its journal is retained.
Git history uses bounded `offset` and `limit` query parameters and returns
`nextOffset` where another page is available. The UI can use Git's typed reasons to
explain unavailable workspace roots, external metadata, linked worktrees, external
objects, a missing executable, and timeouts.

Step 6B keeps the document open while resolving local edits for Rename. The tab
keeps its session state under the new path, and the server rekeys the exact-file
recent reading record. The workspace Trash panel confirms restore separately
and shows both conflict hashes. A verified restore with pending projection is
shown as restored while its recovery data is retained. Git and Trash share the
workbench modal keyboard and focus behavior.
| `GET /api/recents` | Current session | Last opened document and recent documents in time order with reading anchors | FR-17 |
| `POST /api/recents/opened` | `DocumentRef` and optional `projectId` after successful open | Recorded recent entry, with server ordering | FR-17 |
| `PUT /api/recents/position` | `DocumentRef`, optional `projectId`, and reading anchor | Updated reading position with unchanged recent ordering | FR-17 |
| `GET /api/tags` | Search scope and optional workspace ID | Tag values to populate the filter in readable workspaces | FR-6, FR-20, FR-28 |
| `GET /api/search` | Keyword and optional repeated tags, explicit `scope` (`all` or `workspace`), `workspaceId` for workspace scope, optional active `projectId` and cursor | Results with `DocumentRef`, title, workspace label or project context, plain-text snippet segments with match flags, workspace freshness, and next cursor | FR-6, FR-20, FR-28 |

P1-A serves registration, workspace summaries, directory entries and Markdown documents from
`/knowledge`. Document reads include server-rendered `html` with escaped authored HTML,
verified local raster images, and inert remote image and authored SVG fallbacks. The browser
renders Mermaid flowcharts and sequence diagrams under the local rendering policy. The response
carries `pathKey: null` on exact reads. The editor uses `draftAvailable` to offer draft
recovery. Workbench recents use exact references and show the last valid project context
or the workspace label.

Search starts in `all` scope from Workbench and `workspace` scope from an open document.
The default in a bound project overview is its workspace. Settings and unbound
project views default to `all`. Submit a query when the user provides a keyword or chooses
a tag. The server filters by workspace access before returning results. The UI renders
snippet segments as text and applies its own highlights. When several project scopes include
a hit, use the workspace label unless the active project is a valid,
selected context for that result. The release engine and performance evidence are described in the
[database design](DATABASE.md#8-search-design-n3).

When degraded, the UI follows the [runtime capability rules](ARCHITECTURE.md#8-runtime-states).
Keep file-based reading available and explain why any search or write action is unavailable.
App-data and workspace writes are suspended in degraded startup states. Keep existing drafts
readable, preserve open edit buffers, and show that new edits cannot be persisted. Apply the
[same policy](DESIGN-LOCAL-DATA.md#1-application-data) to staged images and metadata mutations.

## 6. Project and rule endpoints

| Method and route | Request | Successful result | PRD |
|---|---|---|---|
| `GET /api/projects` and `GET /api/projects/{projectId}` | Current session or project ID | Project summaries or project details with binding and document shortcuts | FR-31–FR-33 |
| `POST /api/projects` and `PATCH /api/projects/{projectId}` | Name, description, and phase to create or update | Stored project metadata | FR-31 |
| `PUT /api/projects/{projectId}/binding` | Registered `workspaceId` and relative `directory` or `null` for its root | Current binding and per-shortcut validity | FR-32–FR-33 |
| `PUT /api/projects/{projectId}/shortcuts` | Shortcut keys mapped to explicitly selected in-scope paths | Validated current shortcuts for the overview | FR-33, FR-36 |
| `GET /api/rules/global` and `GET /api/projects/{projectId}/rules` | Global or project scope | Rule source Markdown and revision. Project response includes inherited global rules for display | FR-34 |
| `PUT /api/rules/global` and `PUT /api/projects/{projectId}/rules` | Markdown for the selected rule scope and its expected revision | Updated rules and revision | FR-34 |
| `POST /api/projects/{projectId}/rules/preview` | Manually selected document paths relative to the bound workspace | Source-grouped `markdown`, suggested placement where bound, and referenced documents with source titles and relative paths | FR-34–FR-35 |

Project IDs are stable across metadata and binding changes. Validate an expected record revision
for catalog edits. On mismatch, return `409 E_PROJECT_REVISION_CONFLICT`, keep the stored
record, and let the user reload before resubmitting. Each rule source has its own revision.
Project document and search requests use the registered workspace, the exact directory path,
and the saved directory identity. If the directory is replaced, explicitly rebind it before
using its scoped documents. A read-only workspace still supports local project organization,
rule previews and exports. Its source documents inherit the workspace's read-only policy.
When a binding changes, atomically update bindings and affected shortcut validity. Show invalid
shortcuts for reselection and clear the active export reference selection. An already
open document keeps its edit state. Apply normal workspace checks when it is revisited from
Personal Knowledge. Rule previews refresh after global or project edits. Suggested placement
is at the bound project directory, with references relative to that base. The unbound preview
contains global and project rules. Escape reference titles as Markdown link text and encode
destination components as relative link targets with `/` separators. Include manually selected
in-scope references only. Copy and Download consume the same displayed Markdown
bytes. The export uses CRLF on Windows to match the local clipboard and LF on POSIX.
Existing project documents remain intact. Execution evidence uses the same Markdown
editing flow for task, test, or acceptance documents.

## 7. Product acceptance mapping

| PRD acceptance | Review this design against |
|---|---|
| AC-01 | Workspace activation, read-only behavior, preserved tabs, and default search scope |
| AC-02 | Blank note creation, tags, image staging and saved relative references, shared rendering, outline and note links |
| AC-03 | Preview layout, width fallback, theme and keyboard behavior |
| AC-04 | Save state, document close, draft recovery, conflict and copy branches |
| AC-05 | Recent document and reading position, project binding and scoped shortcuts |
| AC-06 | Rule inheritance, scoped references, byte-identical copy and download, and preservation of existing `AGENTS.md` |
| AC-07 | Rename, trash, restore and read-only Git endpoints |

## 8. Verification before release

| Area | Evidence required |
|---|---|
| Windows UX | Verify workspace registration UX, width thresholds, contrast, anchor restoration, and keyboard focus in P1-EDIT-01. |
| Document write and recovery | Verify draft publication, final replacement under external writers, file metadata, permissions, and degraded behavior in P1-WRITE-02, P1-APP-01 and P1-MIG-01. |
| Attachments | Verify formats and bounds, safe names, staging, publish order, interrupted save, and copy in P1-EDIT-01 and P1-RENDER-01. |
| Projects and rules | Verify version conflicts, binding changes, references, escaping and export bytes in P1-PROJECT-01. |
| Search | Run P1-SEARCH-01/02 before freezing the release engine. |
| Test specification | Follow the [Phase 1 plan](PLAN-PHASE1.md#2-test-specification) for unit, integration, system, automation, and regression evidence. |

### Phase 1 verification candidates

The [Phase 1 plan](PLAN-PHASE1.md#2-test-specification) specifies `P1-INDEX-01` for failure
after the canonical save and `P1-INDEX-02` for a disposable index rebuild. The Gate B DB-down
test covers startup degradation and rejection before a file write.
