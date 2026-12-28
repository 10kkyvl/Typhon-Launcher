---
name: typhon-verifying
description: Use before claiming any Typhon Launcher work is done, fixed or ready — before the final report, the commit message that says "fixes", or a push request.
---

# Checking before saying "done"

Green tests and subagent reports are not requirement fulfilment. Fulfilment is each item of the
request matching observable behaviour, with the evidence next to it.

## Checklist

1. Return to the request or plan. For each item: done / not done / how verified.
2. Every new test has a shown RED without the change and GREEN with it. For an implementer's branch
   the orchestrator reruns the package tests in the main tree after the merge; the agent's output is
   not the proof.
3. Impact map: what was touched (`grep` usages) → how checked → result. Regression of old behaviour
   gets its own line.
4. Go: `go test ./internal/<pkg>/ -count=1`, plus `-race` for concurrent code. Vet the Windows
   target when platform files change. On macOS use `caffeinate -i` for long checks. Rerun suspected
   timeouts in isolation and report both results.
5. Frontend: `npm run check`, affected `vitest` files, `npx vitest run --project node --maxWorkers=2`;
   for screen behaviour, a live run with before/after screenshots (desktop and Big Picture). Bindings
   regenerated if exports changed.
6. Live scenario "from click to result" for user-facing changes: status, modal, error, retry. Use the
   isolation steps in [typhon-live-smoke](../typhon-live-smoke/SKILL.md) before launch.
7. Destructive paths: a "killed between X and Y" test and a manual look at the on-disk state after
   recovery.
8. Anything that cannot be checked here (Windows-only, a real game, CrossOver) is named, not hidden.
9. "Is X on the branch?" is answered by `git log <range> -- <paths>`, not by the files being there.
10. Check the command's own exit code before filtering output or committing. In PowerShell inspect
    `$LASTEXITCODE` immediately after each native command. A Vitest run can fail after its last test.

## Before push

1. Verify current authorization, target branch and fetched base. Inspect the outgoing log and diff.
   Apply the documentation check in [AGENTS.md](../../../AGENTS.md#verification). Review changes to
   instructions with `typhon-instructions-keeper`. Verify paths, commands, permissions and consistency
   across tools. Run `git diff --check <base>..HEAD`. For prose alone these checks suffice.
2. For launcher code, run `wails3 task check:local` on macOS. On Windows follow the Windows job in
   `.github/workflows/ci.yml` for formatting, vet, build, tag guards and `go test ./...`. Run
   `-race` on affected concurrent packages. Linux lint needs a real Linux environment.
3. Before pushing frontend changes, run both test projects. Generate bindings at the root
   with `wails3 task common:generate:bindings`. Match the CLI version in `.github/workflows/ci.yml`.
   On Windows make `cat` available on the task PATH (Git for Windows `usr/bin`) and verify
   `frontend/bindings/events/index.ts` exists before running the contract tests.
   In `frontend/` run `npm run check`, `npm test -- --maxWorkers=2` (node and DOM), then `npm run build`.
   Compare suspected environment failures with the same tests on the base. Report failures and skips.
4. Recheck the final SHA and outgoing paths. Push only the approved target and verify its remote SHA.
   Pushes to `dev` and pull requests trigger fast checks unless all paths are excluded.
   For an authorized full run on the integrated changes, use
   `gh workflow run ci.yml --ref dev -f full_checks=true` and verify the run's head SHA.

## Report

Short: result → impact map as a table → unverified → next step. No apologies or self-assessment. Do not
ask the user to check by hand what you could have checked yourself.
