# Open-source readiness sprint — devproxy

You are working in the `devproxy` repository. The maintainer, Liam, directs AI agents
and may not review every line of code. The goal is a small, honest, reproducible,
testable release candidate that a stranger can run and a developer can review — not a
bigger product.

**Do not make the repository public. Do not publish a release. Do not change repository
visibility. Do not merge to `main`. Stop for human review.**

## Before editing

1. Read this repo's `AGENTS.md` and the workspace-level `AGENTS.md`.
2. Inspect `git status`, `git branch -vv`, and the current branch. There may be an
   unmerged feature branch in this repository. Do not silently merge, delete, rebase,
   or rewrite it. If the sprint is being run on a branch containing unrelated work, ask
   the human whether this sprint should include that work or start from a clean base.
3. Establish a baseline:

   ```bash
   tmp=$(mktemp -d)
   HOME="$tmp" XDG_CONFIG_HOME="$tmp/.config" CGO_ENABLED=0 go test ./...
   rm -rf "$tmp"
   ```

   Record the result. If the sandbox blocks writes to the real `~/.config`, that is an
   environment limitation, not a code failure; tests must not depend on the real home
   directory.

## Hard constraints

- No new features. No broad refactors. No framework migration. No new dependencies
  unless a concrete test requires one and the human approves.
- Go 1.23, `CGO_ENABLED=0`, standard library, `gofmt`.
- Strict TDD: write a failing test before a code change; make the smallest fix; run the
  relevant tests and the full suite. Refactor only after green.
- Tests must be hermetic: use `t.TempDir()` and environment overrides for
  `HOME`/`XDG_CONFIG_HOME`; no network; no writes to the real user's config, cache, or
  home directory; no sleeps as synchronization.
- Do not change repository visibility, publish releases, deploy, or send email.
- Do not touch other repositories, global config, or user data. Do not force-push,
  delete branches, or rewrite shared history.
- If you cannot verify a change, say so. Do not convert an unverified claim into a
  README statement.
- Keep the diff small. This is a trustworthy sample, not a redesign.

## Work items

### 1. Repository identity and install path

The Go module is currently `devproxy`, while the README points at
`github.com/liamg/devproxy`. Make the module path, imports, install command, README
links, and release workflow agree with the actual repository
(`github.com/LiamDGray/devproxy`) or another path the human approves.

Verify from a clean checkout:

- `go build ./...`
- `go install` instructions in the README are consistent with the module path
- no remaining references to `github.com/liamg/devproxy` or other stale repository URLs

### 2. Test isolation and baseline

- Remove dependence on the real `HOME` and `XDG_CONFIG_HOME` in tests.
- Add or update tests for log/config path handling so a user can run the suite without
  writing to their real home directory.
- Run and record:

  ```bash
  CGO_ENABLED=0 go test ./...
  go vet ./...
  ```

- Run `staticcheck` or `govulncheck` only if already installed. Do not install tools
  into the repository. Record any tool that could not be run.

### 3. CI and release readiness

- Ensure CI runs the tests and `go vet` on Linux.
- Verify builds for Linux, macOS, and Windows with `CGO_ENABLED=0`. Keep the existing
  release workflow; fix only what is broken or misleading.
- Check the release workflow for wrong repository/module paths. Do not create a tag,
  release, or publish anything.

### 4. Read-only security and quality review

Use 3–5 independent fresh agents in **read-only** mode, with distinct scopes:

1. Go idioms, concurrency, error handling, and resource cleanup.
2. Security: localhost binding, proxy headers, path handling, file permissions, and
   request parsing.
3. Test gaps, flaky tests, and environment assumptions.
4. README claims versus actual code and behavior.

Ask each agent for file-and-line findings, severity, and a reproduction. Do not let
agents edit during the review pass. Do not treat agent consensus as proof. Triage every
finding as accepted, rejected, or deferred, with a reason.

For every accepted bug, write a failing test first, then fix it with the smallest
change. Do not allow an agent to rewrite unrelated code. If a human code review is
available, use it: one human reviewer is worth more than many agents. Record what could
not be verified.

### 5. Documentation and honest status

- Make the README match reality. Every command or claim must be reproducible by the
  reader. Delete claims that cannot be backed by a command or test.
- Add a short **Status and limits** section: what is tested, what is not, known
  constraints, and whether the tool is intended for local development only.
- Add `docs/OPEN_SOURCE_STATUS.md` containing:

  - what the tool does;
  - exactly what was tested and the commands used;
  - what changed in this sprint;
  - what a human reviewer should check first;
  - what remains unverified;
  - an honest statement of AI-agent involvement: the maintainer directed the build and
    verified behavior; agents implemented; he did not write or review every line.

- Do not claim “production-grade,” “high-assurance,” “security-audited,” “formal
  verification,” or similar unless a human or independent audit supports it.

### 6. Final report to the human

Print and commit a short summary:

- branch and commits;
- commands run and their results;
- unresolved risks and deferred findings;
- the files a human should review first;
- explicit confirmation that the repository remains private and nothing was published.

Stop there. Do not open-source it. The human decides.

## Acceptance criteria

- `CGO_ENABLED=0 go test ./...` passes with a clean temporary `HOME` and
  `XDG_CONFIG_HOME`.
- `go vet ./...` passes.
- `go build ./...` succeeds and the README install instructions match the module path.
- Tests do not write to the real user home, config, or cache.
- No new features, no new dependencies, and no broad refactors.
- README claims are reproducible; `docs/OPEN_SOURCE_STATUS.md` exists and is honest.
- The repository remains private and no release or tag was published.
- The final report names unresolved risks and what a human must review.

## If blocked

Stop and write down the exact blocker, the command, the error, and the smallest next
step. Do not bypass a denied sandbox or missing credential by weakening a test or
skipping verification. Do not open source anything without the human's approval.
