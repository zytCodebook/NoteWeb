# ADR-0006: Git Integration Is Read-Only

- Status: Accepted (amendments 1–2, 2026-11-28)
- Date: 2026-11-24
- Decisions: D7; scope decision S19

## Context

Notes live in a Git repository the user already manages. The application could offer
convenience commits, but committing on the user's behalf conflicts with their own history,
hooks, signing, and branch strategy. An app that stages files can destroy uncommitted work.

## Decision

- The application may run `git status --porcelain=v2` and `git log` in a registered root.
- It must never run `init`, `add`, `commit`, `checkout`, `restore`, `reset`, `clean`,
  `push`, `pull`, or `fetch` in the initial v1.0 phase.
- It never modifies `.git/`, never stages files, and never writes `.gitignore` without
  explicit user action.
- Remote transports are out of scope; a future Git-based sync transport is a separate
  decision (ADR-0012 `Proposed`).

## Consequences

- History is displayed but not authored by the app.
- The user keeps full control of commits and remotes.
- Sync, if adopted, must build on Git without the app silently rewriting history.
- Repository-mutating features require a new ADR and explicit consent.

## Alternatives rejected

- Auto-commit on save: pollutes history, fights user commits, needs identity and signing
  decisions.
- Silent staging: risks the user's uncommitted work.
- Full Git client: unbounded scope and risk for Phase 0/v1.0.

## Related

ADR-0012; `docs/ARCHITECTURE.md` §4.

## Amendment 1 — 2026-11-25

Approved by the project owner. Makes the read-only guarantee mechanical: a read-only operation
must not even refresh Git's optional index state (review finding M6).

### The problem

`git status` is not side-effect free by default. Unless told otherwise it may refresh cached
stat information and the untracked cache by **rewriting `.git/index`**, and it may start the
`core.fsmonitor` hook. That is a write to the user's repository performed by a feature the
product describes as read-only, and it changes `.git/index` mtime and bytes.

### The supported commands

Global options are placed before the subcommand. `-C` selects the repository root from the
registry; the application passes the registration's absolute root there and never a
client-supplied path.

**Status**

```
git -C <workspace-root> --no-optional-locks \
    -c core.fsmonitor=false -c core.quotepath=false \
    status --porcelain=v2 --branch --untracked-files=normal
```

**Log**

```
git -C <workspace-root> --no-optional-locks \
    -c core.fsmonitor=false -c core.quotepath=false \
    --no-pager \
    log --no-color --date=iso-strict --format=<fixed-format> --max-count=<n>
```

**Environment, set on the child process only** (never on the parent, never globally):

| Variable | Value | Purpose |
|---|---|---|
| `GIT_OPTIONAL_LOCKS` | `0` | Belt-and-braces for `--no-optional-locks`: forbids the optional index refresh even if the flag is dropped |
| `GIT_TERMINAL_PROMPT` | `0` | No credential prompt can block or inherit a terminal |
| `GIT_PAGER` | `cat` | No pager process |
| `GIT_ASKPASS`, `SSH_ASKPASS` | unset | No credential helper is consulted for a local read |

`GIT_OPTIONAL_LOCKS` is deliberately redundant with `--no-optional-locks`: if one is lost in a
refactor, the other still holds.

`--no-optional-locks` has existed since Git 2.15 and both spellings are available on Windows and
POSIX. `core.fsmonitor=false` disables the hook that would otherwise run during status.

### Platform invocation

**POSIX**

```sh
GIT_OPTIONAL_LOCKS=0 GIT_TERMINAL_PROMPT=0 GIT_PAGER=cat \
  git -C "$ROOT" --no-optional-locks -c core.fsmonitor=false \
      status --porcelain=v2 --branch
```

**Windows PowerShell**

```powershell
$env:GIT_OPTIONAL_LOCKS='0'; $env:GIT_TERMINAL_PROMPT='0'; $env:GIT_PAGER='cat'
git -C $Root --no-optional-locks -c core.fsmonitor=false status --porcelain=v2 --branch
```

The application does not run a shell. It spawns `git` with an explicit argument vector and an
explicit environment, so quoting and profile differences cannot change the command.

## Amendment 2 — Git workspace scope

**Accepted on 2026-11-28 under the owner's instruction to adopt the recommended scope.**

Git is optional for the workbench. Require a supported Git release with at least the 2.15
flags above. When Git is missing, the repository layout is unsupported, or the command fails,
show the Git view as unavailable with a typed reason. Browsing, editing, search, and saving
continue according to their existing workspace and database rules.

Enable status and history when the registered root is the worktree root and the Git directory,
common directory, and object stores can be verified within it. Use a contained preflight to
reject subdirectories and unresolved or external repository layouts before running status or log.
Do not enable Git for those layouts in v1.0. Return verified workspace-relative paths and fixed
commit metadata fields (ID, subject, author, timestamp) as repository history. Diff bodies and
whole-repository statistics are out of scope. The Git boundary applies to both endpoints.

The pathspec limits results. Git resolves repository metadata and objects on its own, and an
external Git process does file I/O under the local OS account. A linked worktree or a repository
using an alternate object store can reference storage outside the worktree even when its root
is registered. Root checks and output filtering alone provide no process-level filesystem
isolation. See [Git repository layout](https://git-scm.com/docs/gitrepository-layout) and
[Go's Root methods](https://pkg.go.dev/os#Root).

Use a trusted absolute Git executable, a neutral working directory, an explicit argument vector,
and a clean child environment. Exclude repository and configuration overrides from the inherited
environment. Disable optional writes, helper execution, network access, and the interactive pager.
Use a five-second initial command timeout and at most 100 history entries per response. Bound
output size, parse path records with NUL framing, and reject output whose scope cannot
be verified. Keep Git available for status on an unborn branch, with empty history. Keep Git's
ownership checks in force. Confirm behavior and unchanged repository bytes in
[P1-GIT-01](../PLAN-PHASE1.md#2-test-specification).

### What remains forbidden

Unchanged from the decision above: `init`, `add`, `commit`, `checkout`, `restore`, `reset`,
`clean`, `stash`, `push`, `pull`, `fetch`, `gc`, `prune`, `config --set`, `update-index`,
`update-ref`, and any command that writes `.git/`, the worktree, or the index. `git log` and
`git status` are the entire surface.

### Verification that nothing changed

Recorded as a Phase 1 check ([Phase 0 matrix, row 27](../PLAN-PHASE0.md#73-matrix)):

1. Snapshot before the call: SHA-256, size and mtime of `.git/index`; SHA-256 of
   `.git/config`, `.git/HEAD`, and `.git/refs/**`.
2. Run the status and log commands above against a repository with **unstaged** modifications,
   staged changes and untracked files.
3. Assert after the call:
   - `.git/index` SHA-256, size and mtime are **identical**;
   - `.git/config`, `.git/HEAD` and every ref file are identical;
   - no `.git/index.lock`, `.git/HEAD.lock` or `.git/refs/**/*.lock` exists;
   - `git diff --cached --name-status` and `git diff --name-status` produce identical output
     before and after, so staging state is unchanged;
   - `git status --porcelain` output is identical, so no path changed classification.
4. Assert the same with a workspace on a read-only filesystem: the commands succeed, proving no
   write is attempted.

Success is byte-identical state, not the absence of an error message.

### Consequences

- The "never writes to Git" promise is now testable, including the index-refresh path that
  previously violated it silently.
- Status may report slightly staler stat data, because the index refresh is suppressed. This is
  cosmetic: content status is computed from the worktree, not from cached stat data.
- A repository with a broken `fsmonitor` hook no longer affects the application at all.

### Related review findings

M6.
