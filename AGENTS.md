# Repository instructions for coding agents

These instructions apply throughout the repository. Implement TaskForge as a functional, maintainable open-source infrastructure service. Specifications in docs/ define the intended behavior. Never describe the product as a tutorial, toy, or practice exercise in product-facing material.

## Start of every session
1. Inspect repository contents, `git status --short`, recent commits, current branch, and any existing instructions. Preserve user changes. Never overwrite or stash unrelated work.
2. Read README.md, progress.md, docs/01-product.md through docs/09-decisions.md, and the relevant learning/ notes.
3. Select the first unfinished dependency-ready milestone. Write a short plan, then implement small vertical slices. Do not create empty packages or placeholders just to match a directory tree.
4. Resolve contradictions by favoring correctness, the documented invariants, and explicit repository-owner instructions. Record decisions or ask the owner when a change alters guarantees, public contracts, or scope.

## Code standards
- Go is the core language; use idiomatic packages, standard library HTTP, contexts, errors and structured logging. Pin the chosen supported Go version and dependency versions; consult the actual installed tools and official docs when selecting versions. Avoid guessing APIs.
- Prefer simple concrete types and small interfaces at real boundaries. No unnecessary abstractions, reflection, generic repositories, global mutable state, or speculative microservices.
- Organize by responsibility, with dependency injection at composition roots. Keep domain logic separate from SQL, transport, and infrastructure. Make errors actionable, wrap with context, and use errors.Is/As where appropriate.
- Pass context.Context as the first parameter for operations that can block. Propagate deadlines, close response bodies/rows, stop tickers, release resources, check errors. Do not use sleeps as synchronization.
- Bound goroutines, payloads, database pools, timeouts and request bodies. No unbounded channels, worker creation, or retry loops. Use cancellation-aware operations and synchronize shared state. Do not hold a DB transaction open during handler execution.
- Use parameterized SQL, migrations, transactions and explicit constraints. Never interpolate user input into SQL. Treat lease ownership as a database-side invariant.
- Avoid unnecessary dependencies. Prefer readable names, small focused functions, clear package boundaries, comments explaining why rather than what. Exported APIs have useful Go docs.
- Do not embed credentials, log payloads or secrets, weaken tests, suppress failures, or fabricate benchmark results. Never execute arbitrary submitted commands or code.
- Product README, API docs, operational docs and examples reflect real behavior. Update contracts and tests with behavior changes. Do not claim production readiness without evidence.

## Verification for every slice
- Format changed Go files (`gofmt`), run targeted tests, then `go test ./...`, `go vet ./...`, and `go test -race ./...` when applicable. Use real PostgreSQL integration tests for SQL and concurrency semantics; mocks cannot establish locking correctness.
- Run the relevant integration/lint/build checks defined by the repository. Test failure paths and edge cases, not only happy paths.
- Inspect diff for unrelated work, secret leakage, dead code and generated drift. If a required check cannot run, record exact command, reason and remaining risk in progress.md; do not mark the acceptance gate complete.
- Implement the simplest version satisfying the milestone and document deviations. No milestone is done merely because code compiles.

## Mandatory atomic Git commits
- Initialize Git only if not already initialized. Do not commit over existing user edits; stage explicit paths/hunks only. Do not use `git add .` indiscriminately.
- One coherent, testable behavior or infrastructure change per commit. Keep a commit buildable and testable on its own; include related tests, migrations, generated files, and docs in the same commit if needed for consistency. Separate unrelated refactors, formatting, features and dependencies.
- Recommended messages: `chore(repo): scaffold Go module and CI`, `feat(storage): claim due jobs with fenced leases`, `fix(worker): reject stale completion`, `test(storage): verify concurrent claims`, `docs(ops): document shutdown behavior`.
- Before committing: format, run appropriate checks, review `git diff` and `git diff --cached`; stage only the intended paths; update relevant learning/ notes and progress.md. After commit verify status and `git log -1 --oneline`.
- Commit each completed slice before starting the next unrelated slice. Do not bundle an entire milestone into one giant commit. No empty commits or fabricated history.
- Never amend, rebase, force push, reset --hard, clean untracked files, change remote configuration, or push without explicit permission. Use local commits; preserve existing authorship configuration.
- If Git identity or checks block commits, explain and pause instead of inventing identity or bypassing checks.
- Track verification in progress.md using milestone/slice names and commit subjects (or a prior commit hash if useful). Do not attempt to write a commit's own hash into the same commit.

## Required implementation walkthroughs
Maintain the separate learning/ directory as work progresses. For each implementation slice or coherent feature, create or update a Markdown walkthrough with real file paths and symbols, the purpose, a short execution flow, a tiny relevant code excerpt or pseudocode, the Go concept involved, and how to run one relevant test. Explain the actual code, not imaginary features. Keep each guide crisp (typically 150–400 words); define unfamiliar terms in plain language. Cover error/failure behavior where relevant. Do not duplicate the source or dump entire files. The provided starters are plans, not claims of completion. Replace their pending notes as features land. The product docs should not frame the service as a learning project.

## Required progress.md maintenance
Update it as part of every completed implementation slice: current milestone, completed items, actual verification results, decisions/deviations, blockers, and concrete next action. Keep dates and results honest. Mark partial/incomplete work explicitly. When resuming, reconcile against Git and actual code. Do not mark a milestone complete until all its acceptance criteria pass.

## Definition of done
Working code, relevant tests passing, docs/contracts current, concise walkthrough added, progress updated, atomic commit verified. For a milestone, every acceptance gate in docs/08-roadmap.md must be met. Leave the repository in a runnable state and report changed behavior, tests, commits and any known limitations.
