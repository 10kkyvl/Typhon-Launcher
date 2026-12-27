---
name: typhon-release-gate
description: Use right before tagging a Typhon Launcher release or merging dev into main for a release — to decide "can tag / cannot tag" with reasons.
---

# Release gate

"Can tag" is given only when every item is green. Any red item → the list of reasons and what to do;
the tag and the push each require current permission. Use the workspace `typhon-release` procedure
when available. The dev → main steps below apply to that release line only. Confirm the base and
target separately for a 2.0 release.

## Checks

1. **Version**: `VERSION`, `internal/app/app.go`, `build/config.yml`, `build/windows/info.json`,
   `build/darwin/Info.plist` and `Info.dev.plist` — `go test ./internal/app -run TestVersionSourcesMatch`;
   macOS bundle metadata if a Mac artifact ships.
2. **Changelog**: Match the summary, date and ordered changes in every changelog locale (ru, en,
   pt-BR). Omit dev-only items. Run `go generate ./cmd/signrelease` and `go test ./cmd/signrelease`.
   Verify the generated catalog is committed. Check that GitHub displays Russian and English,
   and that Spanish and German use English release notes in the launcher. See `typhon-changelog-keeper` in `dispatch.md`.
3. **Legal**: `legal.Version` and the "edition" lines agree; new outgoing data is described; site copies
   updated; the `CurrentTelemetryConsent` decision is made (`typhon-legal-keeper`).
4. **Dependencies and pipeline**: `typhon-deps-keeper` without reds; `release.yml`/`Taskfile` not
   changed without review; supply-chain rules hold (lifecycle scripts off, signer built apart from
   Node, artifact hash checked).
5. **Contract**: regenerate ignored `frontend/bindings` with `wails3 task common:generate:bindings`
   and verify the contract tests.
6. **Build and tests**: `wails3 task check:local` green on macOS; `GOOS=windows GOARCH=amd64 go vet ./...`;
   hosted CI green on the release candidate SHA.
7. **State migrations**: new fields or versions in `storage.Save` have a migration and an "old file →
   new version" test; `settings.sanitize` covers new fields.
8. **Release base**: for the dev → main flow, tag the merge commit and confirm
   `git log main..dev` is empty after the merge.
9. **Live smoke**: skill `typhon-live-smoke` on the release build or devmock if install, update or
   launch changed.

## Report

Table item → status → evidence (command and result); one-line verdict; what needs the user's decision
(legal, consent, skipping an item).
