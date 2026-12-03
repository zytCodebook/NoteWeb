# Step 7A — Docker MySQL 8.4.13 re-verification

**Status: all six host-side replays completed on 2026-12-02.** The initial
restricted session could not access either Docker Desktop engine pipe. The
Owner reran the matrix in a Docker-enabled Windows session after the fixture's
`MYSQL_ROOT_HOST` was aligned with its TCP readiness address, `127.0.0.1`.
The six archived replay files are byte-identical copies of the host outputs.
[Initial Docker browser attempts](attempts.json) · [Initial Docker Go preflight](go.json)

## Environment and fingerprints

- All six reports agree on Docker MySQL **8.4.13**, `ngram_token_size=2`,
  `utf8mb4` and `utf8mb4_0900_ai_ci`. Local image ID
  `sha256:8c233bad33d520a7aae1c1e619c3a9775f4a1ba2d463d692fada04ec7f40be00`.
- Windows x64 build 26200, Intel Core i7-14650HX, 24 logical CPUs, 32 GiB RAM,
  Go 1.26.6, Node 24.16.0, Edge 158.0.4370.45 and Git for Windows
  2.54.0.windows.1. The host release, project and release-fixture reports
  record `restrictedRunner: false`.
- Production binary SHA-256
  `29baf01724c78f46f6a738a9d1c51f35ab3cc4d9beb88c6c27aaeeeb243d87ca`
  agrees across the editor and release runs. The release binary reports
  `devel` and schema version 4.
- Test fixture binary SHA-256
  `65066dbe13a70755fa20425b850652f23cb5c279b05926817ad78602e41ead88`
  agrees across benchmark, project and release-fixture runs.

## Host replay results

| Run | Observed result | Evidence |
|---|---|---|
| Go | `go test -count=1 ./...` passed in 36.149 s, with seven packages reporting `ok`. `go vet ./...` passed in 1.363 s. | [Go](go-replay.json) |
| Editor | AC-02 through AC-04 passed. A real Docker disconnect preserved the editing buffer and read access to the tree and document. Creating a note returned `503 E_DB_UNAVAILABLE`. | [Editor](editor-replay.json) |
| Benchmark | Indexed 10,000 notes in 43,531 ms. All 147 timed searches were under 300 ms. | [Benchmark](benchmark-replay.json) |
| Production release | AC-01 first-use registration, read-only guards, session retention and search scope controls passed. Keyword and tag hits remain blocked by `path_key_fold_unconfirmed`. Core AC-05, AC-06, AC-07 and P1-PROJECT-01 passed. The snapshot of 39 Git fixture files was unchanged. The missing-Git UI used a simulated response, and the native branch remains open with `trusted_git_present`. | [Release](release-replay.json) |
| Project | AC-05, AC-06 and P1-PROJECT-01 passed, including read-only inheritance, identical export bytes and preservation of existing AGENTS.md. | [Project](project-replay.json) |
| Release fixture | AC-01 keyword search, tag-only search, workspace scope and same-name differentiation passed with synthetic profiles. Core AC-05, AC-06, AC-07 and P1-PROJECT-01 passed. The report's only remaining block is native missing Git. | [Release fixture](release-fixture-replay.json) |

The preceding Windows run passed `corepack pnpm --dir web run type-check`,
`corepack pnpm --dir web run build` and
`go build -trimpath -o .devknowledge/p1-release/devknowledge.exe ./cmd/devknowledge`.
The default local MySQL 8.0.42 regressions remain available as separate evidence.
[Local editor](local-editor.json) · [Local release](local-release.json)

## 10,000-note performance

The corpus held 10,000 notes across 100 directories, totaling 7,009,271 bytes.
The cold index took **43,531 ms** against a 60,000 ms limit. The benchmark
used a test-only byte-exact profile on generated NTFS roots with the regular
index, storage and HTTP handlers. Each query had 21 timed samples.

| Query | Median (ms) | p95 (ms) | Max (ms) |
|---|---:|---:|---:|
| Filename | 120.781 | 141.755 | 172.399 |
| Title | 115.450 | 131.481 | 138.751 |
| Tag | 113.062 | 125.268 | 138.162 |
| Body ngram | 118.130 | 140.715 | 144.177 |
| Single Han character | 112.098 | 165.338 | 201.570 |
| Keyword with tag filters | 86.070 | 123.896 | 125.505 |
| Tag-only | 50.713 | 97.954 | 102.023 |

## Remaining Owner decisions and evidence

- **AC-01** requires production search on Windows with non-elevated NTFS
  `$UpCase` confirmation. The synthetic profile exercised search behavior.
- **AC-07** requires a replay on a host where the production executable
  reports native Git absence. The replay covered the simulated UI reason
  and real Git status and history where Git was installed.
- The frozen dependency install (`pnpm install --frozen-lockfile`) and
  `go test -race` were not rerun for this replay. The earlier pnpm attempt
  hit the store lock permission boundary, and the race attempt lacked a C
  compiler.

## Replay commands

Use an accessible Docker Desktop engine, the local `mysql:8.4` image and a
fresh report directory. The fixture checks the server version, publishes a
dynamic loopback port and uses ephemeral credentials.

```powershell
$env:P1_MYSQL_MODE = 'docker'
$env:P1_RELEASE_BINARY = Join-Path $PWD '.devknowledge/p1-release/devknowledge.exe'
$reports = Join-Path $PWD '.devknowledge/mysql84-replay'
New-Item -ItemType Directory -Path $reports | Out-Null
node scripts/verify-p1-mysql84.mjs (Join-Path $reports 'go.json')
if ($LASTEXITCODE -ne 0) { throw 'Go replay failed' }
$env:P1_RELEASE_EDITOR_REPORT = Join-Path $reports 'editor.json'
node scripts/verify-p1b-editor.mjs
if ($LASTEXITCODE -ne 0) { throw 'Editor replay failed' }
foreach ($mode in @('benchmark', 'release', 'project', 'release-fixture')) {
  node scripts/verify-p1c-search.mjs $mode (Join-Path $reports "$mode.json")
  if ($LASTEXITCODE -ne 0) { throw "Verification mode failed: $mode" }
}
```

[Previous release report](../2026-12-01-p1-release/REPORT.md)
