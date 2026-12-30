# AGENTS.md — devproxy

This repository is a small, local development tool. These invariants apply to every
agent working here, in addition to the workspace-level instructions.

## Purpose and scope

- DevProxy is a local reverse proxy, port allocator, and service coordinator for
  multi-project development and AI coding agents.
- Keep it small and inspectable. The open-source goal is a working, honest code sample,
  not a platform, framework, or company.
- Never add a feature merely because it is interesting. Do not expand the scope of a
  bug fix into a refactor.

## The maintainer does not review every line

- The maintainer directs AI agents and may not read the code line by line. A change is
  not finished because an agent wrote it or because another agent approved it.
- Every change must include a reason, a test, and a plain-language account of the
  behavior it changes.
- Leave enough written evidence for the maintainer to explain the change to a stranger.
- Never describe the maintainer as a line-by-line code reviewer, security auditor, or
  formal-verification expert. Describe the actual role: direction, acceptance criteria,
  behavior testing, and verification of what was checked.

## Code and tests

- Follow strict TDD: failing test first, minimal implementation, green suite, then
  refactor. A code change without a test is incomplete.
- Go 1.26, `CGO_ENABLED=0`, standard library only. Add a dependency only if the human
  explicitly approves it and a test proves it is necessary.
- Run `gofmt`; use `go test` and `go vet`. Do not introduce a framework or a new build
  system.
- Tests must be hermetic: use `t.TempDir()` and explicit `HOME`/`XDG_CONFIG_HOME`
  overrides. No network, no real user config, no real home-directory writes, no
  sleep-based synchronization.
- Keep tests deterministic. If a test needs a clock, inject it.
- Do not delete or weaken a test to make a change pass. If a test is wrong, explain why
  and fix the test in a separate step.

## Git and publication

- One short-lived feature branch at a time; never commit directly to `main`.
- Do not merge, delete, rebase, or force-push another person's in-flight branch.
- Commit and push only after the relevant tests and `go vet` pass. Do not merge into
  `main` without the human's explicit approval.
- Never change repository visibility. Never publish a release, tag, deployment, or
  package from this repository without the human's explicit approval.
- Do not send email, contact agencies, or perform outreach from this repository.

## Security and privacy

- Bind to localhost by default. Do not weaken authentication, binding, path checks, or
  proxy-header handling to make a test pass.
- Treat proxied requests, file paths, and repository metadata as untrusted input. No
  shell interpolation of untrusted values.
- Never commit secrets, tokens, private keys, `.env` files, or personal data. Never echo
  a secret into logs or chat.
- Report a security finding plainly. Do not hide it, and do not claim the code is secure
  because tests pass.

## Review by fresh agents

- Fresh agents may be used for read-only review, with distinct scopes: security, Go
  idioms/concurrency, test coverage, and documentation accuracy.
- Each finding needs a file and line, a severity, and a reproduction. No agent consensus
  is proof. A human reviewer is authoritative.
- Accepted findings get a failing test before a fix. Do not let review agents rewrite
  the code during the review pass.

## Documentation

- Every README claim must be reproducible by a command in the repository or removed.
- Keep a status/limits section current. Unknown or unverified behavior stays unknown.
- `docs/OPEN_SOURCE_PROMPT.md` is the bounded open-source sprint prompt.
  `docs/OPEN_SOURCE_STATUS.md` is the human-readable report for that sprint.
- Do not add badges, performance numbers, or “production-ready” language that the
  repository cannot reproduce.
