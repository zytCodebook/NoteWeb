# DevKnowledge — Product Requirements (Phase 0 baseline)

| Field | Value |
|---|---|
| Document | PRD |
| Version | 1.4 (v1.0 scope and acceptance decisions) |
| Date | 2026-11-28 |
| Status | Gate A approved on 2026-11-28 |
| Product decisions | [Product and UI decision tracker](PRODUCT-DISCOVERY-TRACKER.md#最终产品与-ui-方案) |

## Decision status vocabulary

- **Confirmed** — recorded as confirmed in the product decision tracker for product behavior, or in an accepted ADR for architecture decisions.
- **Proposed** — recommendation awaiting approval.
- **Deferred** — accepted as direction, explicitly not built in the current phase.

Gate A approval covers the documentation baseline as a whole. See the [Phase 0 plan](PLAN-PHASE0.md#2-gates).

## 1. Problem

Technical users keep Markdown notes in folders they already trust (a Git repository, an
Obsidian vault, a plain directory). Existing tools either take ownership of the files
(proprietary databases, sync services) or offer no index, no search, and no visible
history. The result is lock-in anxiety, duplicated note stores, and no way to query a
decade of notes without uploading them somewhere.

Individual developers also keep project requirements, architecture, tasks, tests, and AI
coding rules in Markdown. Finding those files across projects and assembling the relevant
rules and references for an Agent adds manual work before each coding session.

## 2. Product statement

DevKnowledge is a local-first workbench for personal technical knowledge and AI coding
project documents. Notes and project documents remain ordinary Markdown files. A local
index makes them searchable, and Git provides read-only history. Users organize projects,
review their rules and document references, and export an `AGENTS.md` for the tool they use.

## 3. Users

| Persona | Context | Needs |
|---|---|---|
| Primary: technical note-taker | Windows desktop, a folder of Markdown files, Git installed | Fast search, safe edits, visible history, no lock-in |
| Primary: individual developer | One or more local projects with Markdown documentation and AI coding rules | Resume recent work, find project documents, and share selected rules and references with an Agent |
| Future: small team member | Cloud deployment (Phase 2) | Shared read access, reviewed changes, explicit consent |

## 4. Goals

1. Notes are plain Markdown files in user-registered folders.
2. The application never silently modifies content outside an approved operation.
3. The index is derived and disposable: deleting MySQL loses no user data.
4. The application starts and serves readable notes when MySQL is unavailable.
5. Users can inspect Git history with read-only Git operations.
6. A future cloud mode can be added without rewriting the local core.
7. Users can resume a document, browse a real file tree, and read and edit knowledge and project documents through a shared Markdown experience.
8. Users can organize project documents, export global and project rules with selected references, and record execution evidence in existing project documents.

## 5. Non-goals

**Phase 0:** no application features, no workspace access implementation, no connector, no
synchronization, no cloud deployment.

**Initial v1.0:** no real-time collaboration, no mobile client, no plugin system, no
WYSIWYG editor, no automatic Git commits, no remote Git operations, no multi-user auth.

**Explicitly deferred to the future hybrid phase:** cloud runtime, local connector, device
registration, remote live access, cloud replicas, synchronization, and cloud sync conflict
resolution. Local external-edit conflict handling is in v1.0 (FR-27).

**v1.1:** Add backlinks and two-way browsing. A collapsible section beside the document
lists incoming references and opens their source notes. Rule conflict checking and task-specific
context bundles are priorities for evaluation.

**v1.2 and later:** Evaluate knowledge graphs, enhanced search, templates, math rendering,
more Agent adapters, task boards, test execution records, progress statistics, in-app snapshots,
and multi-project note associations.

**Further v1.0 exclusions:** merged workspace trees, general file attachments, cross-workspace
note links, automatic link updates on move, automatic merge of external edits, automation that
executes Agent tasks or imports results, and task-specific exports with document bodies.
Defer workspace removal UI, project deletion, manual trash purge, a dedicated tag editor,
expanded localization, and installer or automatic update work. Continue editing tags in
Markdown front matter. Keep basic keyboard navigation and theme contrast in v1.0.

## 6. Phases

| Phase | Scope | Exit criteria |
|---|---|---|
| Phase 0 | Documentation baseline (Gate A), engineering bootstrap (Gate B) | Gate A approved; Gate B build/test/security checks pass |
| Phase 1 / Initial v1.0 | Local workbench: knowledge management, Markdown reading and editing, lightweight project center, and rule export | Local acceptance passes from a clean source tree, including §9.1 |
| Phase 2 / Future hybrid | Cloud deployment, connector, devices, remote access, replicas, sync | Separate approval, separate plan |

"Initial v1.0" and "Phase 1" are the same phase; "future hybrid" and "Phase 2" are the same
phase.

## 7. Functional requirements

Status: **C** confirmed, **D** deferred. FR-1–FR-15 are the original requirements.

### Local core and future hybrid

| ID | Requirement | Phase | Status |
|---|---|---|---|
| FR-1 | Register a local workspace by explicit user action; canonical path, volume identity, stable workspace ID, access mode and explicit capabilities | v1.0 | C |
| FR-2 | Reject overlapping or nested workspace roots | v1.0 | C |
| FR-3 | List, read, create, rename, and delete Markdown notes inside a registered root | v1.0 | C |
| FR-4 | Confine workspace file operations to authorized `os.Root` access. Reject escapes with typed errors. Apply the separate local repository boundary in FR-7 to Git inspection. | v1.0 | C |
| FR-5 | Metadata for index rebuild lives in front matter or filesystem configuration | v1.0 | C |
| FR-6 | Full-text and tag search served from the derived index | v1.0 | C |
| FR-7 | Offer optional read-only Git status and history when the registered root is the worktree root and its Git metadata and objects are verified within it. Show a reason when Git is unavailable and keep normal note workflows available. | v1.0 | C |
| FR-8 | Delete moves notes to an app-owned trash with restore | v1.0 | C |
| FR-9 | Keep local browsing and reading available in read-only mode when MySQL is unavailable or its schema is unapplied, older, dirty, or newer than supported | v1.0 | C |
| FR-10 | Apply schema changes through explicit migration. Startup reports the cause and recovery action without applying DDL or forcing a migration version. | v1.0 | C |
| FR-11 | Endure a crash mid-save without losing the user's file content | v1.0 | C |
| FR-12 | Cloud replica read access when the local device is offline | hybrid | D |
| FR-13 | Remote live editing through an authorized connector | hybrid | D |
| FR-14 | Per-workspace opt-in synchronization with conflict detection and **no silent overwrite** | hybrid | D |
| FR-15 | Register a workspace as read-only; listing, indexing, search and read remain available; create/edit/rename/delete rejected | v1.0 | C |

FR-6 confirms the requirement to serve search from the derived index. The first validation
uses MySQL ngram with literal fallback. Release engine selection follows the existing coverage
and benchmark criteria. See the [database design](DATABASE.md#8-search-design-n3).

A note's durable identity is its canonical path bytes within a workspace. Reindexing may
reassign internal database IDs (ADR-0002 Amendment 2 and [database design](DATABASE.md#3-note-identity-c1)).

### Workbench, navigation, and knowledge organization

| ID | v1.0 requirement | Status |
|---|---|---|
| FR-16 | Open the Workbench on startup. Provide Workbench, Personal Knowledge, Project Center, and Settings navigation. The Workbench offers global search, new note, and new project actions. On first use, guide the user to open an existing Markdown folder or create their first note. | C |
| FR-17 | List recently opened notes and project documents in time order with their workspace or project. Continue Last Work opens the last document in one action and restores its reading position. | C |
| FR-18 | Register multiple existing Markdown folders in place. Show one active workspace's real directory tree at a time. Returning to a workspace in the same session restores its tabs and editing state. | C |
| FR-19 | In reading mode, place the directory tree on the left, title and Markdown body in the center, and a heading-derived outline on the right. The outline jumps to headings, highlights the current section as the document scrolls, and hides when no heading is available. Each sidebar can be collapsed independently. | C |
| FR-20 | Create blank notes. Support multiple flat tags per note and filter across folders while preserving each note's original path. | C |

### Markdown editing, saving, and search

| ID | v1.0 requirement | Status |
|---|---|---|
| FR-21 | Enter edit mode in Markdown source. On first opening preview, show it in place of the right outline. Also offer full-page preview with a one-action return to source, and side-by-side source and preview in the main area. If side-by-side no longer fits, switch to full-page preview and restore the selected layout when space returns. Closing preview restores the previous outline state. Layout changes preserve edits. | C |
| FR-22 | Open multiple documents in tabs in the same workspace. Switching tabs preserves the reading position, cursor, and unsaved content of each document. | C |
| FR-23 | Accept supported raster image attachments by drag and drop, paste, or file selection. Store images in the note directory's `assets/` subdirectory and insert a relative Markdown image reference at the cursor. Preserve staged images with recoverable drafts. | C |
| FR-24 | Share a renderer between reading and preview. Highlight recognized code languages, show other code as plain text, and offer one-action code copying. Render Mermaid flowcharts and sequence diagrams with an escaped-source fallback. Display math as source. Preserve authored raw HTML and SVG references in Markdown and show inert fallbacks for them and remote images. | C |
| FR-25 | Write the Markdown file when the user selects Save or presses `Ctrl+S`. Show unsaved, saving, saved, save failed, and conflict states. Preserve edits on failure and support retry. Update the base revision after a successful save and follow the journal and recovery protocol in FR-11. | C |
| FR-26 | Automatically store drafts in private application data when writes are available. Recover persisted drafts after unexpected exit. Keep drafts until their saved version is acknowledged or the user discards them. Unsaved tabs offer Save and Close, Discard Changes, and Cancel. When degraded, retain already persisted drafts and explain that new edits cannot be persisted. | C |
| FR-27 | Watch for external file changes and check the file hash against the editing base before save. On conflict, pause the write and offer to compare the disk version and draft, save the draft as a copy, or discard the draft and reload the file. The user chooses the outcome. | C |
| FR-28 | Search filenames, titles, tags, and Markdown bodies by keyword, including project documents, ADRs, and Markdown code blocks. Support a workspace scope selector and tag filters. Default to all readable workspaces from the Workbench and to the current workspace from a document. Display the result title, workspace or project, relative path, and a highlighted match snippet. Apply the workspace's read permissions. | C |
| FR-29 | Resolve relative Markdown links to notes in the same workspace from the source document's directory. Reading and preview handle links the same way and show a message if the target is missing. | C |
| FR-30 | Prioritize Windows desktop browsers. Provide Light, Dark, and System themes, defaulting to System. Use solid surfaces for the reading pane, code blocks, and file tree, with limited translucency on search, toolbars, and light overlays. Keep text readable in both themes. As width shrinks, collapse the outline first and then the tree. Each can be opened temporarily from the toolbar. Provide `Ctrl+K` for search, `Ctrl+S` for save, and `Esc` to close the current overlay, with clickable equivalents. | C |

### Project center and AI coding rules

| ID | v1.0 requirement | Status |
|---|---|---|
| FR-31 | List, create, and open projects independently of workspace binding. Each project has a name, description, and current phase that the user can edit in project settings. | C |
| FR-32 | Let project settings bind or change one registered workspace per project. The project document scope is that workspace's root or a selected subdirectory and inherits its access permissions. Project documents use the shared Markdown reader and editor. | C |
| FR-33 | Provide project overview shortcuts for README, PRD, architecture, ADRs, and `AGENTS.md`. Provide entry points for roadmaps, development tasks, and tests maintained as Markdown documents. | C |
| FR-34 | Manage global rules in Settings and project rules in the Project Center. Projects inherit global rules and can add rules of their own. Group previewed rules by level, show their sources, and reflect changes to global rules in each project's preview. Users review conflicts and edit the corresponding rule sources. | C |
| FR-35 | Preview one `AGENTS.md` per project with sections for global rules, project rules, and manually selected references from the project's document scope. References contain titles and paths relative to the suggested placement shown in the preview. A project without a workspace can still export its rules. The user can copy the preview as Markdown or download it. Export leaves any existing `AGENTS.md` intact so the user can merge it manually. | C |
| FR-36 | Users hand the exported Markdown to their chosen Agent and record execution evidence in existing project task, test, or acceptance documents. Evidence may record the task, Agent, date, verification result, and evidence reference. External sharing follows the applicable project authorization. | C |

## 8. Non-functional requirements

| Area | Requirement |
|---|---|
| Security | Loopback bind, Host/Origin validation, HttpOnly session cookie, CSRF header, `os.Root` containment |
| Privacy | No telemetry or application-initiated network egress in v1.0. Export produces a local file or clipboard text for the user to share. |
| Performance | 10,000 notes: cold index under 60 s; search under 300 ms on a mid-range laptop |
| Reliability | Crash during save never truncates a note; journal replay is idempotent |
| Portability | Windows 11 desktop is the initial support target, subject to release verification. Use Linux for additional engineering checks. Defer Windows 10, macOS, and Linux product support claims. Skip or report tagged reparse points and cloud placeholders as unavailable. |
| Operability | One binary and one startup configuration with a MySQL DSN. Keep the workspace registry and other private application state in application data. Report actionable startup errors. |
| Maintainability | Module boundaries enforced by import direction; no cyclic packages |

## 9. Success metrics (v1.0)

1. A clean source tree builds, type-checks, and serves health in under 15 minutes of setup.
2. Deleting and recreating the database restores search after `reindex` with no manual fixes.
3. With MySQL stopped, or with an unapplied, older, dirty, or newer schema, existing notes
   remain readable and browsable and note writes are rejected. For a clean unapplied or older
   schema, guide the operator to explicit migration. For a dirty schema, guide diagnosis and
   forward repair or index rebuild. For a newer schema, guide the operator to a compatible
   binary. Verify these cases in the [Phase 1 plan](PLAN-PHASE1.md#2-test-specification) under
   `P1-MIG-01` and `P1-RELEASE-01`.
4. Zero path-escape findings in the documented test matrix.
5. Viewing Git status or history leaves workspace files and Git metadata unchanged.

### 9.1 v1.0 product acceptance

| ID | Scenario and observable result | Requirements |
|---|---|---|
| AC-01 | Open the Workbench and follow first-use guidance. Register two existing folders, one read-only. Open a note in the read-only workspace and verify that creating or editing a note is blocked. Switch workspaces and return to the previous tabs, cursor, and unsaved content. Search by keyword and tag, verify the default scope from the Workbench and from a document, and distinguish same-named results by their workspace or project and relative path. | FR-1, FR-3, FR-6, FR-15, FR-16, FR-18, FR-20, FR-22, FR-28 |
| AC-02 | Create a blank note, add tags, and paste an image. Verify that the image is in `assets/` beside the note and the inserted reference is relative. Compare the rendered note and preview, including a highlighted code block and a Mermaid diagram. Verify that an invalid diagram shows its source and leaves the rest readable. Follow a same-workspace note link, an outline link, and a missing link. Verify the active outline section while scrolling. | FR-3, FR-5, FR-19, FR-20, FR-23, FR-24, FR-29 |
| AC-03 | Enter source edit mode and try all three preview layouts. Shrink and widen the window, verifying the sidebar collapse order and restoration of the selected side-by-side preview. Close preview and verify the prior outline state and intact edits. In Light and Dark themes, reopen both sidebars, check text readability, and open and dismiss search through the keyboard and clickable controls. | FR-19, FR-21, FR-22, FR-30 |
| AC-04 | Save using `Ctrl+S` and verify the file and save state. With unsaved edits, verify the three close actions and recover a draft after an unexpected exit. Modify the file externally while a draft exists and verify that save is paused. Compare both versions, then exercise saving a copy and discarding and reloading in separate runs. Verify that a failed save retains edits for retry. | FR-11, FR-25, FR-26, FR-27, FR-30 |
| AC-05 | Reopen the last document from the Workbench and verify its reading position and the recent list's workspace or project labels. Create a project, edit its information, and bind it to a subdirectory in a registered workspace. From the project overview, open task and test documents, verify that document selection stays inside the scope, and verify that read-only access follows the workspace. | FR-15, FR-17, FR-31, FR-32, FR-33 |
| AC-06 | Change a global rule and verify the update in a project's preview. Add a project rule and select references. Verify source grouping, suggested placement, and resolvable relative paths. Copy and download the preview, verify the same Markdown content, and verify that an existing project `AGENTS.md` remains intact. Export rules from an unbound project and record execution evidence in a project Markdown document. | FR-34, FR-35, FR-36 |
| AC-07 | Rename a note, move it to the trash, restore it, and compare its restored content. Verify Git status and history from an eligible repository root and compare workspace files and repository metadata before and after. In separate runs, register only a subdirectory or simulate missing Git. Verify that the Git view explains why it is unavailable and that normal browsing, editing, search, and saving still work. | FR-3, FR-7, FR-8 |

The [Phase 0 verification matrix](PLAN-PHASE0.md#7-verification-matrix) and
[workspace acceptance matrix](DESIGN-WORKSPACE-ACCESS.md#5-test-matrix-phase-1-acceptance)
provide baseline checks for workspace overlap and containment, database degradation,
explicit migrations, and crash recovery (FR-2, FR-4, FR-9, FR-10, FR-11).

## 10. Open questions

The [decision table](DECISION-LEDGER.md#7-v10-决策与验收总表) records the v1.0 scope decisions,
their evidence requirements, and Phase 2 deferrals. The [workbench design](DESIGN-WORKBENCH.md)
defines the page flows and API baseline. The [Phase 1 plan](PLAN-PHASE1.md) specifies verification
for layout and accessibility, persistence, filesystem behavior, search and rendering. Freeze the
search engine and claim platform support only after the applicable checks pass. Cloud provider,
identity, tenancy, database, connector and sync choices remain Phase 2 work.
