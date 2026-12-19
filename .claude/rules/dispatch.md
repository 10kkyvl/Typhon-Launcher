# Who does what: dispatch matrix

The orchestrator applies this table without asking the user. "Alone" means the orchestrator does the
work itself. Agents are listed in `CLAUDE.md`; their briefs follow `typhon-planning`.

| Situation | Who | Why |
|---|---|---|
| Edit under about five tool calls, prose, config, a one-line fix with an obvious test | alone | a brief costs more than the work |
| Any task that needs reading more than three files before the first decision | `typhon-scout` first | Sonnet reads, Opus decides |
| Behavioural fix or feature in one package group | scout → brief → `typhon-test-author` → `typhon-implementer` (worktree) → `typhon-reviewer` → merge | the full pipeline; drop test-author when the test is obvious from the brief |
| Batch of independent items (roadmap, audit findings) | scout per item in parallel, then up to 5 implementers on disjoint packages, one reviewer per branch | parallel where packages do not overlap; shared files at integration by the orchestrator |
| Pure move or split (file, function, component) | implementer with a "pure move" brief, or alone when small | behaviour-free commit before the change that needs it |
| Rebuild or port of a frontend part | `typhon-hunter` on the old code first, then the pipeline above | the brief carries the defect list the rebuild must close |
| Frontend change with visible behaviour | pipeline as above, then the orchestrator runs `typhon-live-smoke` with screenshots (desktop and Big Picture) | agents cannot drive the live app; the orchestrator can |
| Bug report, log excerpt, state files, CI failure, flaky test | `typhon-triage` → then the fix pipeline for the package it names | diagnosis before any edit |
| "Is this code correct?", audit of a package or flow, pre-release sweep | `typhon-hunter` per scope chunk (one package or flow per message) | scope without a diff |
| Review of a branch, PR or commit range | `typhon-reviewer` | one diff against its claim |
| Change touched events, `uierr` codes, exported methods or TS types | `typhon-contract-keeper` on the diff range | Go ↔ TS drift is the most common breakage |
| Change altered a flow, state file, startup recovery or event wiring | `typhon-docs-keeper` on the diff range | the knowledge base must follow the code |
| Change touched `download`, `install`, `updates`, `relocate` or `storage` | `typhon-invariant-keeper` on the diff range | destructive paths and locks |
| Change added an `internal/` package, a service constructor, an import between two domain packages (not `storage`, `uierr`, `settings`, `platform`), a store, a page controller or a base component; in a sibling repository: a route, a migration, a worker, a site page or fetch, a bot module | `typhon-architecture-keeper` on the diff range, with the repository named | patterns erode one exception at a time; maps: `docs/PATTERNS.md`, `../.agents/architecture/` |
| Change touched what data leaves the device or which content exists | `typhon-legal-keeper` on the diff range; wording changes need the user's decision | consent versions and legal texts |
| Preparing release notes | `typhon-changelog-keeper` with the previous tag | signrelease parser format |
| Before a tag or a dev → main release merge | `typhon-release-gate` skill: `typhon-deps-keeper` and `typhon-legal-keeper`, then its checklist | the two mandatory pre-release keepers |
| Instructions changed (`CLAUDE.md`, rules, skills, agents) | `typhon-instructions-keeper` on the diff, before the `docs:` commit | dead references and contradictions |
| Windows-only behaviour, real game, CrossOver, elevation | nobody can run it here: name it as unverified in the report | hosted CI runs Windows tests only |

Limits that hold regardless of the row: no more than 5 implementers at once; two agents never edit
the same package; every agent gets a brief with what is already ruled out; every agent's result is
re-run or re-read by the orchestrator before it reaches a commit or the user; a keeper this table
triggers runs on the diff range only, a "full" keeper run is the user's request; a keeper's finding
is re-read in the code before it is applied. A reviewer's mutation checks run in a scratch
worktree of its own, never in the tree being integrated: a mutation left in place for a minute
makes the orchestrator's own run lie (`.claude/agents/typhon-reviewer.md`). After each stage the
orchestrator stops hung agents and background shells and removes the worktrees of merged or abandoned agent branches (an agent's worktree is locked: `git worktree unlock` first); a process this
session did not start is never killed, only listed for the owner. An implementer's worktree gets
its own `frontend/node_modules`: `npm ci`, or a clone of the integration worktree's (`cp -Rc`, same lock
file); never a symlink (an install or a `wails3 task` run through it empties the target for every
agent). The orchestrator runs `check:local` only where `ls -ld frontend/node_modules` shows a real folder.
A read-only agent's scratch copy goes in a folder it names itself, and its cleanup removes that
folder only; the orchestrator's own scripts live outside the shared scratchpad. A review finding
that repeats in a second package becomes a base helper or a guard before the next brief goes out,
not a per-package fix (focus hand-off was fixed package by package until `utils/focusHandOff.ts`).
## Integration

Cherry-pick conflicts: resolve line by line in one script under `set -e` that asserts both sides, runs
`cherry-pick --continue` itself and ends with a grep for markers; never a regex across the markers,
never a resolver chained to the commit with `;`; afterwards compare `git diff --stat <base> HEAD -- docs`.
Fix-up commits are folded into the commits they repair, onto the agent's own base commit (a branch name
moves), so every commit on the line type-checks. An agent folds by rebuilding its branch
(`git reset --hard <base>`, cherry-pick, amend): its worktree guard refuses `GIT_SEQUENCE_EDITOR`, so
a brief never prescribes `rebase -i`. The orchestrator's own fix to a test in another folder
that an incoming commit turns red is folded into that commit (`cherry-pick -n`, then amend) before the
push, never added as a last commit: the commits between stay red for good. An agent stopped by a server
error or a usage limit is resumed with a message; its worktree and context are intact. Agents with an
isolated worktree are launched one per message (two at once failed at `git worktree add`). When the
`typhon-*` agent types are missing from the session, run the role as a general-purpose agent on the
role's model, first instruction: read `.claude/agents/typhon-<role>.md`. Before a stage starts, `git fetch` and
read the remote `v2/…` branches that touch the same area: another session may have built it.

On the 2.0 line, under the user's standing authorization for it: integrated work that builds and
passes its suites fast-forwards `2.0` and is pushed the same day, open review findings included (they
are listed in the report and closed by the next rounds); no extra branches on origin; local working
branches are `v2/feat|fix|refactor/<name>`. A lesson is committed to the instruction files when it is
learned.

Chain a check and the commit or push it guards with `&&` on the check's own exit code (never `;` or
`| tail`; see `typhon-verifying`). A commit that touches
`.github/workflows/` is pushed by the owner or after their `gh auth refresh -s workflow`: the `gh`
token has no `workflow` scope and GitHub refuses the whole push. Hosted CI runs on `2.0` only by
`gh workflow run ci.yml --ref 2.0`.
