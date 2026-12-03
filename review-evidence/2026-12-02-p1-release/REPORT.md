# Step 7B — Final Windows release evidence

**All five host replays completed on 2026-12-02.** The final embedded
production executable passed AC-01 search on non-elevated Windows against
Docker MySQL 8.4.13. The earlier Restore/Escape timeout cleared after the
`WorkspacePanel.vue` fix. The Owner formally approved and closed
`P1-RELEASE-01` on 2026-12-02 (Asia/Shanghai) with “正式签收”, completing
Phase 1 initial release acceptance. [Owner approval](approval.json)

## Environment and fingerprints

- MySQL 8.4.13 in Docker, `ngram_token_size=2`, `utf8mb4` and
  `utf8mb4_0900_ai_ci` across all five reports. Image ID
  `sha256:8c233bad33d520a7aae1c1e619c3a9775f4a1ba2d463d692fada04ec7f40be00`.
- Windows x64 build 26200, Go 1.26.6, Node 24.16.0, Edge 158.0.4370.45 and
  Git for Windows 2.54.0.windows.1. The release and project reports record
  `restrictedRunner: false`. The benchmark reports an Intel Core i7-14650HX,
  24 logical CPUs and 32 GiB of RAM.
- Production executable SHA-256
  `d401a8cb33a1615e26fc4c6561bfd176213af26f914f738dbb7228fd7835c645`.
  The editor and release reports agree. The release reports schema version 4
  and version `devel`.
- Test fixture SHA-256
  `c3cc186407b0d249aac9b10133cb99dd10a232165bb8910339d9d4676184d92c`.
  The project and benchmark reports agree.

## Host replay results

| Run | Observed result | Raw output |
|---|---|---|
| Go | `go test -count=1 ./...` passed in 52,297 ms with seven packages reporting `ok`. `go vet ./...` passed in 3,701 ms. | [Go](go-replay.json) |
| Editor | The production executable passed AC-02 through AC-04. A real Docker disconnect preserved tree and document reads and the editing buffer. Creating a note returned `503 E_DB_UNAVAILABLE`. | [Editor](editor-replay.json) |
| Release | AC-01 passed keyword and tag-only search, workspace scope and same-name result disambiguation. Core AC-05 through AC-07 and P1-PROJECT-01 passed. The snapshot of 39 Git fixture files was unchanged. The replay recorded `AC-07 trusted_git_present`, which the Owner accepted as a release risk. | [Release](release-replay.json) |
| Project | AC-05, AC-06 and P1-PROJECT-01 passed with the fixture executable. | [Project](project-replay.json) |
| Benchmark | Cold index took 28,594 ms for 10,000 notes. All 147 timed queries were below 300 ms. | [Benchmark](benchmark-replay.json) |

After restore succeeds, `WorkspacePanel.vue` releases the write lock and
emits `restored` before awaiting the Trash list refresh. The release runner
verifies the restored bytes and then awaits `closeTo('Trash')`. The host
confirmed that Escape returned focus to the Trash trigger. This step is part
of the AC-07 flow and has no separate field in the release JSON.
[Restore and Escape assertion](../../scripts/p1e-release-smoke.mjs#L232-L236)

## 10,000-note benchmark

The 10,000 notes span 100 directories and total 7,009,271 bytes. Cold indexing
took **28,594 ms** against a 60,000 ms target. The runner used its test-only
byte-exact profile on generated NTFS roots, exercising the regular index,
storage and HTTP handlers. Each query had 21 timed samples.

| Query | Median (ms) | p95 (ms) | Max (ms) |
|---|---:|---:|---:|
| Filename | 131.003 | 181.083 | 196.113 |
| Title | 126.527 | 181.578 | 184.146 |
| Tag | 124.166 | 135.429 | 178.599 |
| Body ngram | 117.778 | 172.239 | 181.310 |
| Single Han character | 125.317 | 173.632 | 179.712 |
| Keyword with tag filters | 95.385 | 158.173 | 171.334 |
| Tag-only | 54.153 | 85.069 | 112.021 |

## Owner sign-off

- The Owner accepted ADR-0002 Amendment 4. The non-elevated Windows NTFS
  policy retains FileID verification and collision rejection.
- The Owner signed off AC-07 `trusted_git_present` as `accepted-risk`.
  The host had trusted Git 2.54.0.windows.1 installed and Windows Sandbox
  disabled. Both Go HTTP routes and the Edge simulated missing-Git UI
  check passed.
- The Owner accepted Windows 11 x64 as the initial release baseline.
  `pnpm install --frozen-lockfile` was not rerun after the local store lock
  denied access. The frontend type check and build used the workspace-installed
  dependencies. `go test -race` was not rerun because the host lacked `gcc`.
  The regular Go test suite and vet passed against Docker MySQL 8.4.13.

The five JSON files are byte-for-byte copies of the original host reports.
[Owner approval](approval.json) ·
[Phase 1 closeout](../../docs/PLAN-PHASE1.md#43-step-7b-windows-release-closeout) ·
[Owner decision ledger](../../docs/DECISION-LEDGER.md#7-v10-决策与验收总表)
