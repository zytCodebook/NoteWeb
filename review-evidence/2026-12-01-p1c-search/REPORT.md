# P1-C Step 4B search evidence

Windows build 26200 on an Intel Core i7-14650HX with 24 logical processors and 32 GiB
RAM. The run used Node 24.16.0, Go 1.26.6, Edge 158.0.4370.45 and an isolated loopback
MySQL 8.0.42 server with ngram token size 2. The corpus held 10,000 synthetic Chinese
and English notes across 100 folders and occupied 7,009,271 Markdown bytes.

The `p1cverify` test binary uses the application CLI, embedded assets, HTTP routes,
index code and permission checks. It injects the byte-exact profile for explicitly
registered synthetic fixture roots. The unconfirmed workspace follows production
volume verification. The browser used an isolated temporary profile with the
restricted-runner flag and loopback-only name resolution. Normal runs keep Edge's
process sandbox enabled.

## Commands

- `corepack pnpm --dir web run type-check`
- `corepack pnpm --dir web run build`
- `go test -count=1 ./...`
- `go vet ./...`
- `node scripts/verify-p1c-search.mjs benchmark`
- `node scripts/verify-p1c-search.mjs browser`

## Measurements and decision

The cold measurement times one explicit scoped `reindex` from generation zero. The
search measurement times the authenticated HTTP request and JSON response on loopback.
Each query has one warm-up and 21 measured calls while normal background reconciliation
is enabled. The checks also validate the expected matching field, workspace and count.

- After separating search reads from reconciliation, the first complete replay took
  63.263 s to rebuild. Five queries exceeded 300 ms at p95. [Raw results](benchmark-before-directory-walk.json)
- Walking directory modes under held ancestors brought every p95 below 300 ms. The
  filename and single-Han maxima were 321.689 ms and 322.172 ms. Cold build was 67.957 s.
  [Raw results](benchmark-before-batching.json)
- Bounded rebuild batches and the unchanged-reconciliation fast path reduced cold build
  to 28.128 s. Every measured request was below 300 ms. The largest p95 was 264.086 ms
  and the largest maximum was 287.681 ms, both for filename search. [Raw results](benchmark.json)

Keep the existing ngram engine with the literal fallback for this configuration. The
same SQL search engine ran in each iteration. Directory-validation and rebuild changes
closed the measured gaps. A derived token table would add another index to maintain
without a demonstrated benefit on this corpus. MySQL 8.4 numbers remain separate.

## Browser

The browser check covered global and workspace scopes, tags without keywords, four
fields, the single-Han fallback, cursor pagination, stale responses, keyboard focus,
and safe snippet text. The existing clean note reopened with its updated disk source.
The dirty note preserved its unsaved text and reported Conflict. Disconnected and
unconfirmed workspaces remained visible as pending and provided no hits.
[Run result](browser.json)
