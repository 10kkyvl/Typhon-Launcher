package sources

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"typhon/internal/catalog"
	"typhon/internal/sources/feed"
)

type refreshPlan struct {
	run                  *refreshRun
	incoming             []*Release
	resolved             map[string]resolvedRemoteMatch
	now                  time.Time
	initial, notModified bool
}

type releaseBatch struct {
	titleDigests []string
	list         []*Release
	summary      Summary
	changed      bool
}

func (plan refreshPlan) apply(ctx context.Context, cat *catalog.Service, previous []*Release) (releaseBatch, error) {
	run, now, resolved := plan.run, plan.now, plan.resolved
	list := cloneReleases(previous)
	mergeSummary := Summary{SourceID: run.id, NotModified: plan.notModified}
	if !plan.notModified {
		merged, ms, err := mergeReleases(ctx, list, plan.incoming, now, plan.initial)
		if err != nil {
			return releaseBatch{}, err
		}
		list, mergeSummary = merged, ms
	} else if err := reparseList(ctx, run.memo, list, nil); err != nil {
		return releaseBatch{}, err
	}
	mergeSummary.SourceID = run.id
	if cat != nil {
		if err := applyMatches(cat, list); err != nil {
			return releaseBatch{}, err
		}
	}
	if len(resolved) > 0 {
		for i, r := range list {
			if err := interrupted(ctx, i); err != nil {
				return releaseBatch{}, err
			}
			if r.Locked || r.Ignored || r.MatchMethod == string(catalog.MethodOverride) {
				continue
			}
			key := run.memo.queryKey(r)
			rm, ok := resolved[key]
			if !ok {
				continue
			}
			assign(r, rm.Match)
			// Only a server answer restarts the TTL, or cache hits would never expire.
			if rm.fresh {
				r.RemoteMatch = &RemoteMatch{
					Key:        key,
					At:         now,
					Status:     rm.Status,
					GameID:     rm.GameID,
					Confidence: rm.Confidence,
					Method:     string(rm.Method),
					Rev:        remoteMatchRev,

					RulesVersion: rm.rules,
					Reason:       rm.Reason,
					Candidates:   remoteCandidates(rm.Candidates),
				}
			}
		}
	}
	changed, err := releasesChanged(ctx, previous, list)
	if err != nil {
		return releaseBatch{}, err
	}
	return releaseBatch{list: list, summary: mergeSummary, changed: changed}, nil
}

// Only writers wait during a refresh commit. Readers see the last published
// snapshot until the corresponding files have been written.
func (s *Service) lockEdits() {
	s.mu.Lock()
	for s.committing != nil {
		done := s.committing
		s.mu.Unlock()
		<-done
		s.mu.Lock()
	}
}

func sameList(a, b []*Release) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func (s *Service) settle(ctx context.Context, incoming []*Release, result feed.Result, started time.Time, initial bool, resolved map[string]resolvedRemoteMatch, partial *catalog.PartialMatchError, run *refreshRun) (Summary, error) {
	id := run.id
	plan := refreshPlan{run: run, incoming: incoming, resolved: resolved, now: s.now(), initial: initial, notModified: result.NotModified}
	s.mu.Lock()
	src, previous := s.findLocked(id), s.releases[id]
	s.mu.Unlock()
	if src == nil {
		return Summary{}, errSourceNotFound
	}

	total := len(incoming)
	if result.NotModified && len(resolved) == 0 {
		total = 0
	}
	endApply := run.begin(stageApply)
	run.progress(stageApply, 0, total)
	var batch releaseBatch
	for {
		next, err := plan.prepare(ctx, s.catalog, previous)
		if err != nil {
			s.fail(id, err, false, "stage", stageApply)
			return Summary{SourceID: id, Error: err.Error()}, err
		}
		if endApply != nil {
			endApply()
			endApply = nil
			run.finish(stageApply, total)
			run.progress(stageSave, 0, 1)
		}

		s.lockEdits()
		if s.findLocked(id) != src {
			s.mu.Unlock()
			return Summary{}, errSourceNotFound
		}
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			s.fail(id, err, false, "stage", stageSave)
			return Summary{SourceID: id, Error: err.Error()}, err
		}
		if sameList(previous, s.releases[id]) {
			batch = next
			break
		}
		// A manual edit won. Replay only the local merge, retaining the feed,
		// remote answers and progress already shown to the user.
		previous = s.releases[id]
		s.mu.Unlock()
	}

	snapshot := *src
	if !plan.notModified || len(plan.resolved) > 0 {
		snapshot.titleDigests = batch.titleDigests
	}
	run.memo = nil
	applyFeedResult(&snapshot, result, partial, plan.now)
	summary := batch.summary
	snapshot.Entries, snapshot.Matched = summary.Entries, summary.Matched
	snapshot.Review, snapshot.Unmatched = summary.Review, summary.Unmatched
	releaseErr, sourceErr := s.commitRefreshLocked(snapshot, batch, run)
	if releaseErr != nil {
		s.mu.Unlock()
		s.fail(id, releaseErr, false, "stage", stageSave)
		return Summary{SourceID: id, Error: releaseErr.Error()}, releaseErr
	}
	if sourceErr != nil {
		s.markSourceDegradedLocked(id, sourceErr)
		s.mu.Unlock()
		return Summary{SourceID: id, Error: sourceErr.Error()}, fmt.Errorf("save sources: %w", sourceErr)
	}
	*src = snapshot
	delete(s.failures, id)
	delete(s.retryAt, id)
	s.clearDegradedLocked()
	s.mu.Unlock()

	run.progress(stageSave, 1, 1)
	summary.Name = snapshot.Name
	summary.Invalid = snapshot.Invalid
	summary.DurationMs = time.Since(started).Milliseconds()
	s.reportSettled(snapshot, summary, partial)
	s.notifyRefreshed() //nolint:contextcheck // Listeners outlive the refresh timeout and use the service context and wait group.
	return summary, nil
}

func (plan refreshPlan) prepare(ctx context.Context, cat *catalog.Service, previous []*Release) (releaseBatch, error) {
	if err := ctx.Err(); err != nil {
		return releaseBatch{}, err
	}
	batch := releaseBatch{list: previous, summary: Summary{SourceID: plan.run.id, NotModified: plan.notModified}}
	if !plan.notModified || len(plan.resolved) > 0 {
		var err error
		batch, err = plan.apply(ctx, cat, previous)
		if err != nil {
			return releaseBatch{}, err
		}
		if !batch.changed {
			batch.list = previous
		}
		batch.titleDigests, err = plan.run.memo.digests(ctx, batch.list)
		if err != nil {
			return releaseBatch{}, err
		}
	}
	batch.summary.Entries = len(batch.list)
	batch.summary.Matched, batch.summary.Review, batch.summary.Unmatched = counts(batch.list)
	return batch, nil
}

// The release file may have committed even if the source index failed.
// In that case publish only the releases and keep the old metadata.
func (s *Service) commitRefreshLocked(src Source, batch releaseBatch, run *refreshRun) (releaseErr, sourceErr error) {
	sources := flatten(s.sources)
	for i := range sources {
		if sources[i].ID == src.ID {
			sources[i] = src
			break
		}
	}
	s.committing = make(chan struct{})
	s.mu.Unlock()

	started := time.Now()
	if batch.changed {
		releaseErr = s.store.saveReleases(src.ID, batch.list)
	}
	if releaseErr == nil {
		sourceErr = s.store.saveSources(sources)
	}
	run.record(stageSave, time.Since(started))

	s.mu.Lock()
	close(s.committing)
	s.committing = nil
	if batch.changed && releaseErr == nil {
		s.releases[src.ID] = batch.list
	}
	return releaseErr, sourceErr
}

func applyFeedResult(src *Source, result feed.Result, partial *catalog.PartialMatchError, now time.Time) {
	if !result.NotModified {
		if result.Feed.Name != "" {
			src.Name = result.Feed.Name
		} else if src.Name == "" {
			src.Name = displayName(src.Type, locationOf(src))
		}
		src.FeedVersion = result.Feed.Version
		src.ParseVersion = sourceParseVersion
		src.Fingerprint = result.Feed.Fingerprint
		src.Invalid = result.Feed.Invalid
		src.Warnings = trimWarnings(result.Feed.Warnings)
	}
	src.LastError = ""
	src.LastUpdatedAt = &now
	// Fetch carries validators forward on 304 only. A replacement body
	// without validators must not keep those of the previous feed.
	src.ETag, src.LastModified = result.ETag, result.LastModified
	if src.Invalid > 0 || len(src.Warnings) > 0 {
		src.Health = HealthWarning
	} else {
		src.Health = HealthHealthy
	}
	if partial != nil {
		src.Health = HealthWarning
		src.LastError = fmt.Sprintf("не удалось сопоставить %d из %d названий: %v", len(partial.Failed), partial.Total, partial.Err)
	}
	src.Status = statusOf(src)
}

func (s *Service) reportSettled(snapshot Source, summary Summary, partial *catalog.PartialMatchError) {
	id := snapshot.ID
	slog.Info("source refreshed",
		"source_id", id,
		"name", snapshot.Name,
		"entries", summary.Entries,
		"invalid", summary.Invalid,
		"added", summary.Added,
		"removed", summary.Removed,
		"matched", summary.Matched,
		"review", summary.Review,
		"unmatched", summary.Unmatched,
		"new", summary.New,
		"notModified", summary.NotModified,
		"ms", summary.DurationMs)
	if partial != nil {
		slog.Warn("source refresh matched some releases only",
			"source_id", id,
			"name", snapshot.Name,
			"failed", len(partial.Failed),
			"total", partial.Total,
			"cause", partial.Err)
	}

	emit(EventUpdated, snapshot)
	if summary.Added > 0 {
		emit(EventReleaseAdded, ReleaseBatch{SourceID: id, Count: summary.Added})
	}
	if summary.Removed > 0 {
		emit(EventReleaseRemoved, ReleaseBatch{SourceID: id, Count: summary.Removed})
	}
	if summary.Matched > 0 {
		emit(EventReleaseMatched, ReleaseBatch{SourceID: id, Count: summary.Matched})
	}
	if summary.Review > 0 {
		emit(EventReleaseReview, ReleaseBatch{SourceID: id, Count: summary.Review})
	}
	if summary.Added > 0 || summary.Updated > 0 || summary.Restored > 0 {
		s.notifyChanged()
	}
}
