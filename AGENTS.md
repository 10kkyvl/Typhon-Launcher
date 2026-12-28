# Typhon Launcher — shared agent instructions

Go / Wails v3 desktop launcher with a Svelte 5 / Vite / TypeScript frontend. Windows is the primary
target; native macOS runs games through CrossOver; the `devmock` build tag replaces platform subsystems
for development. `main.go` constructs the services and wires their callbacks; the UI talks to Go through
generated bindings and Wails events. Dependency versions: `go.mod`, `frontend/package.json`.

## Start here, including in Codex

Read [CLAUDE.md](CLAUDE.md) for the hard rules and skill index, then
[dispatch.md](.claude/rules/dispatch.md) for the roles needed by the task. Open the matching
`.claude/skills/<name>/SKILL.md` and the relevant [Go](.claude/rules/go-internal.md) or
[frontend](.claude/rules/frontend.md) rules. These files are shared. Codex reads them explicitly.
Claude's model names, hook configuration and tool names apply only to Claude Code.

Use the available agents for independent items in parallel. Give each its scope and matching
`.claude/agents/typhon-<role>.md`, including its write limits. Keep shared files, integration,
live checks and the final verdict with the lead. When a role is unavailable, perform its checks
directly and identify any missing independent review.

## Working agreement

- Follow the user's current task. Speak Russian to the user. Write GitHub text in English.
  UI strings go through ru/en/pt-BR/es/de i18n. Report unrelated findings separately without fixing them.
- Check the branch and `git status` before editing. Preserve unrelated and uncommitted work. Local
  edits, commit, push, release are distinct actions; use only the authorization given for the task.
- Get explicit approval for dependencies, new packages, features and screens. Follow nearby
  conventions. No unrelated refactors or placeholder code.
- Comments are few and earn their place: one explains an intent, trade-off or invariant the code
  cannot show. Do not comment every function, block or test, restate the code, narrate steps, or
  leave change notes ("added", "fixed", "now") in the code; that history belongs in the commit message.
- A file or function split is a separate, behaviour-free commit made before the change that needs it,
  never folded into a fix or feature commit.
- Product bugs are not fixed as part of changing agent instructions. User release data and the dev
  environment stay separate during diagnosis.

## Find the relevant context

[docs/INDEX.md](docs/INDEX.md) maps task classes to documents. Read the relevant flow, invariant and
owning code/tests, not the whole knowledge base. The documents describe a dated snapshot; verify
claims against current code.

- Behaviour across services: [FLOWS](docs/FLOWS.md), then [CODEMAP](docs/CODEMAP.md);
  callbacks/events: [ARCHITECTURE](docs/ARCHITECTURE.md).
- State, filesystem, cancellation, identity or concurrency: the relevant entries in
  [INVARIANTS](docs/INVARIANTS.md) (I-1…I-17 and the list of recurring agent mistakes).
- Test selection: [TEST_MAP](docs/TEST_MAP.md). Logs, state locations, commands: [DEBUGGING](docs/DEBUGGING.md).
- Refactor queue: `docs/REFACTOR_ROADMAP.md` (local working file, ignored by git; ask the user when it is missing).
- Where present, also consult `../AGENTS.md`, `../.agents/CODEX.md` and the matching workspace
  skill in `../.agents/skills/`. The repository contains the launcher workflow for standalone checkouts.

## Guardrails

- Persist state through `storage.WriteAtomic`/`Save`. Distinguish missing state from unreadable or
  corrupt state; check both the load and the later save path. A failed persist must not leave a
  memory-only mutation (I-1–I-3; documented exceptions require reading the owner).
- Before touching a destructive operation, identify ownership, the real payload layout, the journal and
  the startup recovery. Verify copied content by hash before deleting its source; an error-path
  rollback alone does not cover a killed process (I-4, I-5, I-10).
- Installed release provenance is `SourceID + DistributionID`; legacy migration needs the exact saved
  release identity. A similar title, repacker or version is not the same distribution (I-8).
- Keep check-and-act under one lock; do expensive work outside it. Track goroutines, cancellation and
  shutdown ownership. Game processes outlive the launcher; installer directories stay if the process
  tree is not confirmed stopped (I-6, I-11–I-13).
- Preserve error causes and carry user-facing codes, model fields and events through
  Go → bindings → TS store → UI. Validate external paths and network input at the trust boundary (I-7, I-15).
- Cross-service coupling goes through callbacks wired in `main.go`, not imports (ARCHITECTURE §2):
  do not add a `download` → `install` import and do not widen the existing `download` → `library` edge
  beyond `playthrottle.go`. `devmock` must not compile for Windows or with `production` (I-16).

## Verification

- Before **every push**, compare the entire outgoing range against the relevant instructions, skills,
  roles and `docs/`. Correct stale guidance in its owning file in a separate `docs:` commit. Leave
  accurate files alone. Follow the [pre-push checklist](.claude/skills/typhon-verifying/SKILL.md#before-push)
  on the final revision, including for documentation-only pushes.
- For behaviour changes, show the failing regression test without the change and the passing run
  with it. Cover the failure path and affected component boundary. No tests for prose, pure moves
  or trivial reversible edits.
- UI behaviour is checked as the user journey in the running app when feasible: status, modal, loading,
  error, retry. Browser mocks and green unit tests do not prove Wails integration. State unavailable
  checks explicitly.
- Tests use temporary state and stubbed runtime hooks; native macOS tests otherwise create real
  CrossOver bottles. `devmock` alone does not isolate files or backend traffic (see DEBUGGING). Windows
  cross-builds prove compilation only; set `GOARCH=amd64` when checking the shipped Windows binary from
  Apple Silicon. Run `go generate ./internal/installguard/asset` after changing the embedded helper sources.
- Before reporting completion, compare the result with every requested requirement, inspect the final
  diff, and check the full affected user scenario scaled to the task. Separate established cause,
  assumption and unverified behaviour. Do not use real user data as fixtures.

## Commits

Commit locally after each completed and verified logical part; one commit = one coherent feature, fix or
stage, with its tests and product docs. Split accumulated changes by meaning, by hunks if needed, keeping
intermediate states working. Commit messages follow `CONTRIBUTING.md`: English, `type: subject` or
`type(scope): subject` (types in use: feat, fix, perf, refactor, test, docs, chore, ci, build, legal,
release), lower case, imperative, no trailing period, body wrapped at 72 columns explaining why; sign off
with `git commit -s`. Start each task on a separate branch from the latest `dev`. After review
and verification, merge the task branch into `dev` when authorized. Reserve `main` for stable
releases. Push, merge, tags, releases and rewriting published history each
need authorization in the current task.

Instructions and the knowledge base (`CLAUDE.md`, `AGENTS.md`, `.claude/`, `docs/`) are tracked and change in their
own `docs:` commits, never folded into a product commit. `docs/REFACTOR_ROADMAP.md` and hand-off
notes stay local (ignored); the workspace `.agents/` lives outside this repository.
