# P1-RELEASE-01 Windows release evidence

Run date 2026-12-01. The release gate remains open. The production executable
reported `path_key_fold_unconfirmed` for both NTFS workspaces, so the formal
keyword and tag acceptance of AC-01 could not complete. The installed Git
profile exercised real status, history and subdirectory rejection. The
missing-Git case used a simulated API response in Edge and an isolated Go
fixture for the backend reason.

## Build and environment

- Windows x64 build 26200, Go 1.26.6, Node 24.16.0, pnpm 12.23.0, Edge
  158.0.4370.45 and Git for Windows 2.54.0.windows.1.
- Each browser run used a fresh data directory, isolated MySQL 8.0.42
  with ngram token size 2, disposable Markdown files, and a temporary Edge
  profile. The restricted runner used loopback-only name resolution and
  launched its isolated Edge instance with the browser sandbox disabled.
- Production embedded `devknowledge.exe` reports schema version 4.
  SHA-256 `29baf01724c78f46f6a738a9d1c51f35ab3cc4d9beb88c6c27aaeeeb243d87ca`.
- `corepack pnpm --dir web run type-check`, `corepack pnpm --dir web run build`,
  `go build -trimpath -o .devknowledge/p1-release/devknowledge.exe ./cmd/devknowledge`,
  `go test -count=1 ./...` and `go vet ./...` passed.
  Vite rebuilt the output from workspace-installed dependencies and emitted
  a bundle-size warning. The separate frozen install attempt was denied access
  to pnpm's user-profile store lock.
- The Go race build was unavailable. The default runner had CGO disabled.
  With `CGO_ENABLED=1`, the build reported that `gcc` was missing.
  No new dependency advisory scan was recorded in this run.

## Acceptance results

| ID | Production executable and Edge evidence |
|---|---|
| AC-01 | Partial. First-use registration, the read-only workspace, tab/caret/buffer retention, and search scope controls passed. The production service excluded both unconfirmed volumes. The tagged run passed keyword and tag-only matches, workspace/project scope, and same-name hit disambiguation using synthetic profiles. |
| AC-02 | Pass. Blank note, tags and pasted image, relative asset publication, rendered source and preview, valid and invalid Mermaid, local and missing links, and outline behavior were exercised across the editor checks. |
| AC-03 | Pass. Preview layouts, width and sidebar fallbacks, restored layout, Light/Dark, and keyboard/click search and focus were exercised. |
| AC-04 | Pass. Ctrl+S, tab close choices, restart draft recovery, external revision conflict, compare, Save as Copy, discard and reload, and retaining a newer edit during save were exercised. |
| AC-05 | Pass. Project metadata and binding, task/test shortcuts, scoped tree, recent label and reading position, and workspace read-only inheritance were verified. |
| AC-06 | Pass. Project evidence save, inherited and project rules, escaped references, and unbound export were verified. Preview, clipboard and download had identical bytes, and the existing AGENTS.md stayed intact. |
| AC-07 | Core flow passed. Rename required resolving edits and rekeyed the tab and recents. Trash refused an occupied restore and displayed both hashes, then restored exact bytes after confirmation. Git status and two history pages preserved the hashes and mtimes of 39 fixture files, including index, config, HEAD and refs. A registered child showed the real subdirectory reason. The missing-Git UI reason was simulated; the installed executable's native missing-Git branch remains unexercised. |
| Degraded database | Pass. After stopping the isolated MySQL instance, the tree and document stayed readable, editing buffers remained in the browser, rename and delete controls were disabled, and creation returned `503 E_DB_UNAVAILABLE`. |

[Production project and file/Git run](release.json) · [Production editor and outage run](editor.json) · [Tagged search supplement](synthetic-profile.json)

## Reproduction

Run the build commands above first. Set `P1_RELEASE_BINARY` to that executable
and use a new path for each report. The runner starts and stops its own database
and app processes. Set `P1B_MYSQL_BIN` or `P1B_EDGE` if the tools are installed
outside the defaults.

```powershell
$env:P1_RELEASE_BINARY = Join-Path $PWD '.devknowledge/p1-release/devknowledge.exe'
node scripts/verify-p1c-search.mjs release review-evidence/production-replay.json
$env:P1_RELEASE_EDITOR_REPORT = 'review-evidence/editor-replay.json'
node scripts/verify-p1b-editor.mjs
node scripts/verify-p1c-search.mjs release-fixture review-evidence/fixture-replay.json
```

`release-fixture` builds a tagged executable for explicitly designated synthetic
workspace roots. The production executable contains the ordinary volume probe.

The 2026-12-02 Step 7A run reproduced the production binary fingerprint. Docker
engine access was denied before container creation, leaving MySQL 8.4.13
verification pending. [Step 7A evidence](../2026-12-02-p1-mysql84/REPORT.md)
