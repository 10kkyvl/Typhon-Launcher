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
	list    []*Release
	summary Summary
	changed bool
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
	if err := applyMatches(cat, list); err != nil {
		return releaseBatch{}, err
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

func (s *Service) settle(ctx context.Context, id string, incoming []*Release, result feed.Result, started time.Time, initial, notModified bool, resolved map[string]resolvedRemoteMatch, partial *catalog.PartialMatchError, run *refreshRun) (Summary, error) {
	now := s.now()

	s.mu.Lock()
	src := s.findLocked(id)
	if src == nil {
		s.mu.Unlock()
		return Summary{}, errSourceNotFound
	}
	beforeSrc := *src
	beforeFailures, hadFailures := s.failures[id]
	beforeRetry, hadRetry := s.retryAt[id]
	summary := Summary{SourceID: id, NotModified: notModified}
	var saving time.Duration
	if !notModified || len(resolved) > 0 {
		endApply := run.begin(stageApply)
		run.progress(stageApply, 0, len(incoming))
		previous := s.releases[id]
		plan := refreshPlan{run: run, incoming: incoming, resolved: resolved, now: now, initial: initial, notModified: notModified}
		batch, err := plan.apply(ctx, s.catalog, previous)
		if err != nil {
			s.mu.Unlock()
			s.fail(id, err, false, "stage", stageApply)
			return Summary{SourceID: id, Error: err.Error()}, err
		}
		summary = batch.summary
		endApply()
		run.progress(stageApply, len(incoming), len(incoming))
		run.progress(stageSave, 0, 1)
		// An unchanged list is dropped, not stored: memory must not run ahead
		// of the file it was not written to (invariant I.4).
		if batch.changed {
			savingStarted := time.Now()
			s.releases[id] = batch.list
			if err := s.store.saveReleases(id, batch.list); err != nil {
				s.releases[id] = previous
				s.mu.Unlock()
				s.fail(id, err, false)
				return Summary{SourceID: id, Error: err.Error()}, err
			}
			saving += time.Since(savingStarted)
		}
	} else {
		run.progress(stageApply, 0, 0)
		run.progress(stageSave, 0, 1)
	}
	applyFeedResult(src, result, partial, now)

	matched, review, unmatched := counts(s.releases[id])
	src.Entries = len(s.releases[id])
	src.Matched = matched
	src.Review = review
	src.Unmatched = unmatched
	delete(s.failures, id)
	delete(s.retryAt, id)
	savingStarted := time.Now()
	err := s.store.saveSources(flatten(s.sources))
	saving += time.Since(savingStarted)
	run.record(stageSave, saving)
	if err != nil {
		// The releases for this source (if any were merged above) are
		// already committed to disk; only the Source metadata computed from
		// them rolls back here, so the two never disagree (invariant I.4).
		*src = beforeSrc
		if hadFailures {
			s.failures[id] = beforeFailures
		} else {
			delete(s.failures, id)
		}
		if hadRetry {
			s.retryAt[id] = beforeRetry
		} else {
			delete(s.retryAt, id)
		}
		s.markSourceDegradedLocked(id, err)
		s.mu.Unlock()
		return Summary{SourceID: id, Error: err.Error()}, fmt.Errorf("save sources: %w", err)
	}
	s.clearDegradedLocked()
	run.progress(stageSave, 1, 1)

	summary.Name = src.Name
	summary.Entries = src.Entries
	summary.Invalid = src.Invalid
	summary.Matched = matched
	summary.Review = review
	summary.Unmatched = unmatched
	summary.DurationMs = time.Since(started).Milliseconds()
	snapshot := *src
	s.mu.Unlock()

	s.reportSettled(snapshot, summary, partial)
	s.notifyRefreshed() //nolint:contextcheck // Listeners outlive the refresh timeout and use the service context and wait group.
	return summary, nil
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
	if result.ETag != "" {
		src.ETag = result.ETag
	}
	if result.LastModified != "" {
		src.LastModified = result.LastModified
	}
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
