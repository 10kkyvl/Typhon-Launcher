package sources

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"typhon/internal/catalog"
	"typhon/internal/titles"
	"typhon/internal/uierr"
	"typhon/internal/version"
)

const (
	defaultPageSize = 50
	maxPageSize     = 200
)

var (
	errReleaseNotFound = uierr.New("sources.release_not_found", "релиз не найден")
	errNoURI           = uierr.New("sources.no_uri", "у релиза нет ссылки для загрузки")
	errNoCatalog       = uierr.New("sources.catalog_unavailable", "каталог игр недоступен")
)

func (s *Service) QueryReleases(q ReleaseQuery) ReleasePage {
	if q.PageSize <= 0 {
		q.PageSize = defaultPageSize
	}
	if q.PageSize > maxPageSize {
		q.PageSize = maxPageSize
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	search := strings.ToLower(strings.TrimSpace(q.Search))

	s.mu.Lock()
	defer s.mu.Unlock()

	filtered := s.filteredLocked(q.SourceID, search, func(r *Release) bool {
		return matchesStatus(r, q.Status)
	})
	sortReleases(filtered, q.Sort)

	total := len(filtered)
	start := (q.Page - 1) * q.PageSize
	if start > total {
		start = total
	}
	end := start + q.PageSize
	if end > total {
		end = total
	}
	items := s.viewsLocked(filtered[start:end])
	return ReleasePage{Items: items, Total: total, Page: q.Page, PageSize: q.PageSize}
}

func (s *Service) titlesLocked(list []*Release) []string {
	ids := make([]string, len(list))
	if s.catalog == nil {
		return ids
	}
	for i, r := range list {
		if r.CanonicalGameID != nil {
			ids[i] = *r.CanonicalGameID
		}
	}
	return s.catalog.TitlesOf(ids, nil)
}

func (s *Service) viewsLocked(list []*Release) []ReleaseView {
	names := s.titlesLocked(list)
	items := make([]ReleaseView, len(list))
	for i, r := range list {
		items[i] = s.viewLocked(r, names[i])
	}
	return items
}

func (s *Service) viewLocked(r *Release, title string) ReleaseView {
	return ReleaseView{Release: *r, SourceName: s.sourceNameLocked(r.SourceID), GameTitle: title}
}

func matchesStatus(r *Release, status string) bool {
	switch status {
	case "", "all":
		return !r.Ignored
	case "matched":
		return !r.Ignored && r.MatchStatus == catalog.StatusMatched && r.Availability == AvailabilityAvailable
	case "review":
		return !r.Ignored && r.MatchStatus == catalog.StatusReview && r.Availability == AvailabilityAvailable
	case "unmatched":
		return !r.Ignored && r.MatchStatus == catalog.StatusUnmatched && r.Availability == AvailabilityAvailable
	case "removed":
		return r.Availability == AvailabilityRemoved
	case "new":
		return r.New && !r.Ignored
	case "ignored":
		return r.Ignored
	default:
		return !r.Ignored
	}
}

// Search the raw release first. Only unmatched rows with a stored game
// need a catalog lookup. Bound the temporary storage and read-lock hold
// even for a full feed. Both callers sort the combined hits afterwards.
func (s *Service) filteredLocked(sourceID, search string, accept func(*Release) bool) []*Release {
	const batchSize = 256
	normalized := titles.Normalize(search)
	var hits []*Release
	var pending [batchSize]*Release
	var ids [batchSize]string
	var names []string
	n := 0
	flush := func() {
		if n == 0 {
			return
		}
		names = s.catalog.TitlesOf(ids[:n], names)
		for i, title := range names {
			if strings.Contains(strings.ToLower(title), search) {
				hits = append(hits, pending[i])
			}
		}
		n = 0
	}
	for id, list := range s.releases {
		if sourceID != "" && sourceID != id {
			continue
		}
		for _, r := range list {
			if !accept(r) {
				continue
			}
			if search == "" || releaseMatchesQuery(r, search, normalized) {
				hits = append(hits, r)
				continue
			}
			if r.CanonicalGameID == nil || s.catalog == nil {
				continue
			}
			pending[n], ids[n] = r, *r.CanonicalGameID
			n++
			if n == batchSize {
				flush()
			}
		}
	}
	flush()
	return hits
}

func sortReleases(list []*Release, mode string) {
	switch mode {
	case "title":
		sort.Slice(list, func(a, b int) bool {
			if list[a].RawTitle != list[b].RawTitle {
				return list[a].RawTitle < list[b].RawTitle
			}
			return list[a].ID < list[b].ID
		})
	case "size":
		sort.Slice(list, func(a, b int) bool {
			if list[a].Size != list[b].Size {
				return list[a].Size > list[b].Size
			}
			return list[a].ID < list[b].ID
		})
	default:
		sort.Slice(list, func(a, b int) bool {
			left, right := list[a], list[b]
			switch {
			case left.UploadedAt == nil && right.UploadedAt == nil:
				if !left.FirstSeenAt.Equal(right.FirstSeenAt) {
					return left.FirstSeenAt.After(right.FirstSeenAt)
				}
			case left.UploadedAt == nil:
				return false
			case right.UploadedAt == nil:
				return true
			case !left.UploadedAt.Equal(*right.UploadedAt):
				return left.UploadedAt.After(*right.UploadedAt)
			}
			if left.RawTitle != right.RawTitle {
				return left.RawTitle < right.RawTitle
			}
			return left.ID < right.ID
		})
	}
}

func (s *Service) GetReleasesForGame(gameID string) []ReleaseGroup {
	if gameID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var list []*Release
	for _, releases := range s.releases {
		for _, r := range releases {
			if r.Ignored || r.CanonicalGameID == nil || !s.sameGame(*r.CanonicalGameID, gameID) {
				continue
			}
			list = append(list, r)
		}
	}
	sortReleases(list, "")
	return s.groupLocked(list)
}

func (s *Service) GetReleasesForTitle(title string) []ReleaseGroup {
	if s.catalog == nil {
		return nil
	}
	game, ok := s.catalog.LookupByTitle(title)
	if !ok {
		return nil
	}
	return s.GetReleasesForGame(game.ID)
}

func (s *Service) groupLocked(list []*Release) []ReleaseGroup {
	return groupReleases(list, s.sourceNameLocked)
}

func groupReleases(list []*Release, sourceName func(string) string) []ReleaseGroup {
	groups := make([]ReleaseGroup, 0, len(list))
	byHash := map[string]int{}
	for _, r := range list {
		if r.InfoHash != "" {
			if pos, ok := byHash[r.InfoHash]; ok {
				groups[pos].Duplicates = append(groups[pos].Duplicates, SourceRef{
					ReleaseID:  r.ID,
					SourceID:   r.SourceID,
					SourceName: sourceName(r.SourceID),
				})
				continue
			}
			byHash[r.InfoHash] = len(groups)
		}
		groups = append(groups, ReleaseGroup{Release: *r, SourceName: sourceName(r.SourceID)})
	}
	return groups
}

func (s *Service) sourceNameLocked(id string) string {
	if src := s.findLocked(id); src != nil {
		return src.Name
	}
	return ""
}

func (s *Service) GetRelease(id string) (ReleaseView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findReleaseLocked(id)
	if r == nil {
		return ReleaseView{}, errReleaseNotFound
	}
	var title string
	if s.catalog != nil && r.CanonicalGameID != nil {
		title = s.catalog.TitleOf(*r.CanonicalGameID)
	}
	return s.viewLocked(r, title), nil
}

func (s *Service) findReleaseLocked(id string) *Release {
	for _, list := range s.releases {
		for _, r := range list {
			if r.ID == id {
				return r
			}
		}
	}
	return nil
}

func (s *Service) GetCandidates(releaseID string) ([]catalog.Candidate, error) {
	s.mu.Lock()
	r := s.findReleaseLocked(releaseID)
	if r == nil {
		s.mu.Unlock()
		return nil, errReleaseNotFound
	}
	query := catalog.Query{Title: r.Title, Normalized: r.NormalizedTitle, Year: r.Year}
	var remote []RemoteCandidate
	if r.RemoteMatch != nil {
		remote = append(remote, r.RemoteMatch.Candidates...)
	}
	cat := s.catalog
	s.mu.Unlock()

	if cat == nil {
		return nil, errNoCatalog
	}
	out := make([]catalog.Candidate, 0, len(remote)+catalog.MaxCandidates)
	seen := make(map[string]bool, len(remote))
	for _, c := range matchCandidates(remote) {
		seen[c.GameID] = true
		c.InCatalog = cat.HasGame(c.GameID)
		out = append(out, c)
	}
	for _, c := range cat.Resolve(query).Candidates {
		if seen[c.GameID] {
			continue
		}
		c.Source = catalog.SourceLocal
		c.InCatalog = true
		out = append(out, c)
	}
	return out, nil
}

const maxFamilyIDs = 32

func (s *Service) SimilarReleases(gameID string, familyIDs []string) ([]SimilarRelease, error) {
	if gameID == "" {
		return nil, errors.New("similar releases: empty game id")
	}
	if len(familyIDs) > maxFamilyIDs {
		return nil, fmt.Errorf("similar releases: %d family ids, at most %d", len(familyIDs), maxFamilyIDs)
	}
	for _, id := range familyIDs {
		if id == "" {
			return nil, errors.New("similar releases: empty family id")
		}
	}

	type hit struct {
		release   *Release
		candidate RemoteCandidate
		direct    bool
	}
	s.mu.Lock()
	var hits []hit
	byRelease := map[*Release]int{}
	var list []*Release
	for _, releases := range s.releases {
		for _, r := range releases {
			if r.Ignored || r.Availability != AvailabilityAvailable || r.RemoteMatch == nil {
				continue
			}
			if r.MatchStatus != catalog.StatusUnmatched && r.MatchStatus != catalog.StatusReview {
				continue
			}
			var best *RemoteCandidate
			direct := false
			for i := range r.RemoteMatch.Candidates {
				c := &r.RemoteMatch.Candidates[i]
				if s.sameGame(c.ID, gameID) {
					best, direct = c, true
					break
				}
				if best == nil && s.inFamily(c.ID, familyIDs) {
					best = c
				}
			}
			if best == nil {
				continue
			}
			byRelease[r] = len(hits)
			hits = append(hits, hit{release: r, candidate: *best, direct: direct})
			list = append(list, r)
		}
	}
	sortReleases(list, "")
	sort.SliceStable(list, func(a, b int) bool {
		return hits[byRelease[list[a]]].direct && !hits[byRelease[list[b]]].direct
	})
	names := s.titlesLocked(list)
	out := make([]SimilarRelease, 0, len(list))
	for i, r := range list {
		h := hits[byRelease[r]]
		out = append(out, SimilarRelease{
			ReleaseView:      s.viewLocked(r, names[i]),
			MatchedCandidate: MatchedCandidate{ID: h.candidate.ID, Title: h.candidate.Title, Year: h.candidate.Year},
			Reason:           r.RemoteMatch.Reason,
		})
	}
	s.mu.Unlock()
	return out, nil
}

func (s *Service) ConfirmMatch(releaseID, gameID string) error {
	s.mu.Lock()
	r := s.findReleaseLocked(releaseID)
	if r == nil {
		s.mu.Unlock()
		return errReleaseNotFound
	}
	cat := s.catalog
	normalized := r.NormalizedTitle
	platform := r.Platform
	s.mu.Unlock()

	if cat == nil {
		return errNoCatalog
	}
	game, err := cat.Promote(gameID)
	if err != nil {
		return err
	}
	gameID = game.ID
	// A console release reads exactly like its PC namesake, and a learned rule
	// knows only the title: it would pull the PC release onto the console game.
	learnPattern := !cat.HasRemoteCatalog() && platform == ""
	var undo catalog.MatchUndo
	if learnPattern {
		learned, err := cat.LearnMatch(normalized, gameID)
		if err != nil {
			return err
		}
		undo = learned
	}

	s.mu.Lock()
	touched := map[string]bool{}
	before := map[string][]Release{}
	for sourceID, list := range s.releases {
		for _, item := range list {
			if item.ID != releaseID && (!learnPattern || item.Locked || item.NormalizedTitle != normalized || item.Platform != platform) {
				continue
			}
			if !touched[sourceID] {
				before[sourceID] = snapshotReleases(list)
			}
			id := gameID
			item.CanonicalGameID = &id
			item.MatchStatus = catalog.StatusMatched
			item.MatchConfidence = 1
			item.MatchMethod = string(catalog.MethodOverride)
			if item.ID == releaseID {
				item.Locked = true
				item.MatchMethod = "manual"
			}
			touched[sourceID] = true
		}
	}
	saved, err := s.persistTouchedCountLocked(touched, before)
	if err != nil {
		s.markDegradedLocked(err)
		s.mu.Unlock()
		err = fmt.Errorf("save matched releases: %w", err)
		if saved > 0 {
			return err
		}
		// A rule with no saved release behind it would match the next
		// refresh on its own, which is a decision the user was told failed.
		if undoErr := cat.UndoMatch(undo); undoErr != nil {
			return errors.Join(err, fmt.Errorf("take back the learned rule: %w", undoErr))
		}
		return err
	}
	s.clearDegradedLocked()
	if err := s.recountLocked(touched); err != nil {
		s.markDegradedLocked(err)
		s.mu.Unlock()
		return fmt.Errorf("recount sources: %w", err)
	}
	s.clearDegradedLocked()
	snapshots := s.snapshotsLocked(touched)
	s.mu.Unlock()

	slog.Info("release matched manually", "release", releaseID, "game", gameID, "pattern", normalized)
	for _, snapshot := range snapshots {
		emit(EventUpdated, snapshot)
	}
	emit(EventReleaseMatched, ReleaseBatch{Count: len(touched)})
	return nil
}

func (s *Service) IgnoreRelease(releaseID string, ignored bool) error {
	s.mu.Lock()
	r := s.findReleaseLocked(releaseID)
	if r == nil {
		s.mu.Unlock()
		return errReleaseNotFound
	}
	before := map[string][]Release{r.SourceID: snapshotReleases(s.releases[r.SourceID])}
	r.Ignored = ignored
	r.New = false
	touched := map[string]bool{r.SourceID: true}
	if err := s.persistTouchedLocked(touched, before); err != nil {
		s.markDegradedLocked(err)
		s.mu.Unlock()
		return fmt.Errorf("save ignored release: %w", err)
	}
	s.clearDegradedLocked()
	if err := s.recountLocked(touched); err != nil {
		s.markDegradedLocked(err)
		s.mu.Unlock()
		return fmt.Errorf("recount sources: %w", err)
	}
	s.clearDegradedLocked()
	snapshots := s.snapshotsLocked(touched)
	s.mu.Unlock()

	for _, snapshot := range snapshots {
		emit(EventUpdated, snapshot)
	}
	return nil
}

func (s *Service) AcknowledgeNew(sourceID string) error {
	s.mu.Lock()
	touched := map[string]bool{}
	before := map[string][]Release{}
	for id, list := range s.releases {
		if sourceID != "" && id != sourceID {
			continue
		}
		for _, r := range list {
			if r.New {
				if !touched[id] {
					before[id] = snapshotReleases(list)
				}
				r.New = false
				touched[id] = true
			}
		}
	}
	if err := s.persistTouchedLocked(touched, before); err != nil {
		s.markDegradedLocked(err)
		s.mu.Unlock()
		return fmt.Errorf("save acknowledged releases: %w", err)
	}
	s.clearDegradedLocked()
	snapshots := s.snapshotsLocked(touched)
	s.mu.Unlock()

	for _, snapshot := range snapshots {
		emit(EventUpdated, snapshot)
	}
	return nil
}

func (s *Service) PrepareDownload(releaseID string) (DownloadRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findReleaseLocked(releaseID)
	if r == nil {
		return DownloadRequest{}, errReleaseNotFound
	}
	if len(r.URIs) == 0 {
		return DownloadRequest{}, errNoURI
	}
	request := DownloadRequest{
		URI:               r.URIs[0],
		Name:              r.RawTitle,
		ReleaseID:         r.ID,
		SourceID:          r.SourceID,
		DistributionID:    r.DistributionID,
		ReleaseUploadedAt: r.UploadedAt,
		Version:           releaseVersion(r),
	}
	if r.CanonicalGameID != nil {
		request.GameID = *r.CanonicalGameID
	}
	return request, nil
}

func releaseVersion(r *Release) string {
	if r.ToVersion != "" {
		return r.ToVersion
	}
	return r.Version
}

//wails:ignore
func (s *Service) ReleasesFor(canonicalGameID, title string) []Release {
	if canonicalGameID == "" && title != "" && s.catalog != nil {
		if game, ok := s.catalog.LookupByTitle(title); ok {
			canonicalGameID = game.ID
		}
	}
	if canonicalGameID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Release
	for _, list := range s.releases {
		for _, r := range list {
			if r.Ignored || r.CanonicalGameID == nil || !s.sameGame(*r.CanonicalGameID, canonicalGameID) {
				continue
			}
			// Present confirmed aliases in the caller's identity space. This is
			// a copy: persisted release/source/distribution provenance is unchanged.
			copy := *r
			id := canonicalGameID
			copy.CanonicalGameID = &id
			out = append(out, copy)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

//wails:ignore
func (s *Service) FindRelease(id string) (Release, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findReleaseLocked(id)
	if r == nil {
		return Release{}, false
	}
	return *r, true
}

// snapshotReleases copies the current values of list so a failed persist can
// restore them: list holds pointers that mutate in place, so the copy must
// be taken before those mutations, not derived from them afterwards.
func snapshotReleases(list []*Release) []Release {
	out := make([]Release, len(list))
	for i, r := range list {
		out[i] = *r
	}
	return out
}

// restoreReleasesLocked rewrites sourceID's releases back to before, which
// must have been captured by snapshotReleases from the same, unreordered
// list before it was mutated.
func (s *Service) restoreReleasesLocked(sourceID string, before []Release) {
	list := s.releases[sourceID]
	for i, r := range before {
		if i < len(list) {
			*list[i] = r
		}
	}
}

// persistTouchedLocked saves the release list for every touched source.
// Sources are independent files, so a failure for one does not stop the
// others from being attempted; each failing source's mutated releases are
// rolled back to before[sourceID] so its memory never runs ahead of its own
// file on disk (invariant I.4), while sources that saved successfully keep
// their change. All failures are combined with errors.Join for the caller.
func (s *Service) persistTouchedLocked(touched map[string]bool, before map[string][]Release) error {
	_, err := s.persistTouchedCountLocked(touched, before)
	return err
}

// persistTouchedCountLocked also reports how many sources were saved, for a
// caller that has to undo something outside the release files and must know
// whether any of them still carries the change.
func (s *Service) persistTouchedCountLocked(touched map[string]bool, before map[string][]Release) (int, error) {
	var errs []error
	saved := 0
	for sourceID := range touched {
		if err := s.store.saveReleases(sourceID, s.releases[sourceID]); err != nil {
			s.restoreReleasesLocked(sourceID, before[sourceID])
			errs = append(errs, fmt.Errorf("save releases for source %s: %w", sourceID, err))
			continue
		}
		saved++
	}
	return saved, errors.Join(errs...)
}

// recountLocked recomputes the cached Matched/Review/Unmatched counters on
// every touched source and persists sources.json. A persist failure rolls
// those counters back to their previous values instead of leaving sources.json
// out of sync with what is now in memory (invariant I.4).
func (s *Service) recountLocked(touched map[string]bool) error {
	before := map[string]Source{}
	changed := false
	for sourceID := range touched {
		src := s.findLocked(sourceID)
		if src == nil {
			continue
		}
		before[sourceID] = *src
		matched, review, unmatched := counts(s.releases[sourceID])
		src.Matched = matched
		src.Review = review
		src.Unmatched = unmatched
		changed = true
	}
	if !changed {
		return nil
	}
	if err := s.store.saveSources(flatten(s.sources)); err != nil {
		for sourceID, snap := range before {
			if src := s.findLocked(sourceID); src != nil {
				*src = snap
			}
		}
		return fmt.Errorf("save sources: %w", err)
	}
	return nil
}

func (s *Service) snapshotsLocked(touched map[string]bool) []Source {
	out := make([]Source, 0, len(touched))
	for sourceID := range touched {
		if src := s.findLocked(sourceID); src != nil {
			out = append(out, *src)
		}
	}
	return out
}

type versionRef struct {
	raw string
	at  *time.Time
	id  string
}

type releaseAgg struct {
	count    int
	sources  map[string]bool
	title    string
	titleID  string
	versions []versionRef
}

//wails:ignore
func (s *Service) SearchReleaseMatches(query string, gameIDs []string, unmatchedLimit int) ReleaseMatches {
	search := strings.ToLower(strings.TrimSpace(query))
	matches := ReleaseMatches{Games: map[string]GameReleaseInfo{}, Unmatched: []ReleaseView{}}
	if search == "" {
		return matches
	}
	if unmatchedLimit < 0 {
		unmatchedLimit = 0
	}
	normalized := titles.Normalize(search)
	wanted := make(map[string]bool, len(gameIDs))
	for _, id := range gameIDs {
		if id != "" {
			wanted[id] = true
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	agg := map[string]*releaseAgg{}
	var unmatched []*Release
	for sourceID, list := range s.releases {
		src := s.findLocked(sourceID)
		if src == nil || !src.Enabled {
			continue
		}
		for _, r := range list {
			if r.Ignored || r.Availability != AvailabilityAvailable {
				continue
			}
			hit := releaseMatchesQuery(r, search, normalized)
			if r.CanonicalGameID == nil || *r.CanonicalGameID == "" {
				if hit {
					unmatched = append(unmatched, r)
				}
				continue
			}
			gameID := *r.CanonicalGameID
			if !hit && !wanted[gameID] {
				continue
			}
			a := agg[gameID]
			if a == nil {
				a = &releaseAgg{sources: map[string]bool{}}
				agg[gameID] = a
			}
			a.count++
			a.sources[r.SourceID] = true
			if a.titleID == "" || r.ID < a.titleID {
				a.title, a.titleID = r.Title, r.ID
			}
			a.versions = append(a.versions, versionRef{raw: releaseVersion(r), at: r.UploadedAt, id: r.ID})
		}
	}
	for gameID, a := range agg {
		matches.Games[gameID] = GameReleaseInfo{
			Title:         a.title,
			Releases:      a.count,
			Sources:       len(a.sources),
			LatestVersion: latestVersion(a.versions),
		}
	}

	sortReleases(unmatched, "")
	if len(unmatched) > unmatchedLimit {
		matches.MoreUnmatched = len(unmatched) - unmatchedLimit
		unmatched = unmatched[:unmatchedLimit]
	}
	for _, r := range unmatched {
		matches.Unmatched = append(matches.Unmatched, s.viewLocked(r, ""))
	}
	return matches
}

func releaseMatchesQuery(r *Release, search, normalized string) bool {
	if strings.Contains(strings.ToLower(r.RawTitle), search) {
		return true
	}
	return normalized != "" && strings.Contains(r.NormalizedTitle, normalized)
}

func latestVersion(refs []versionRef) string {
	sort.Slice(refs, func(a, b int) bool {
		left, right := refs[a], refs[b]
		switch {
		case left.at == nil && right.at == nil:
		case left.at == nil:
			return false
		case right.at == nil:
			return true
		case !left.at.Equal(*right.at):
			return left.at.After(*right.at)
		}
		return left.id < right.id
	})
	var best version.Version
	raw := ""
	for _, ref := range refs {
		if ref.raw == "" {
			continue
		}
		parsed := version.Parse(ref.raw)
		if raw == "" {
			best, raw = parsed, ref.raw
			continue
		}
		if cmp, ok := version.Compare(parsed, best); ok && cmp > 0 {
			best, raw = parsed, ref.raw
		}
	}
	return raw
}

func (s *Service) inFamily(id string, family []string) bool {
	for _, member := range family {
		if s.sameGame(id, member) {
			return true
		}
	}
	return false
}

func (s *Service) sameGame(a, b string) bool {
	if a == b {
		return true
	}
	return s.catalog != nil && s.catalog.SameGame(a, b)
}

// SearchDownloadable returns at most limit releases matching query that can
// be downloaded as they are: from an enabled source, still available, not
// ignored, a full release rather than a patch, with a link. Newest first.
// Remote control offers these to the Discord bot.
func (s *Service) SearchDownloadable(query string, limit int) []ReleaseView {
	search := strings.ToLower(strings.TrimSpace(query))
	if search == "" || limit <= 0 {
		return []ReleaseView{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.filteredLocked("", search, s.downloadableLocked)
	sortReleases(found, "")
	if len(found) > limit {
		found = found[:limit]
	}
	return s.viewsLocked(found)
}

// downloadableLocked is the rule SearchDownloadable and PrepareDownloadable
// share: a full, available, not ignored release with a link, from an enabled
// source.
func (s *Service) downloadableLocked(r *Release) bool {
	if src := s.findLocked(r.SourceID); src == nil || !src.Enabled {
		return false
	}
	return !r.Ignored && r.Availability == AvailabilityAvailable && r.Kind != KindPatch && len(r.URIs) > 0
}

// PrepareDownloadable is PrepareDownload for a release SearchDownloadable
// would offer; any other release is reported as not found. Remote control
// uses it so a release id from Discord cannot reach what search hides.
func (s *Service) PrepareDownloadable(releaseID string) (DownloadRequest, error) {
	s.mu.Lock()
	r := s.findReleaseLocked(releaseID)
	ok := r != nil && s.downloadableLocked(r)
	s.mu.Unlock()
	if !ok {
		return DownloadRequest{}, errReleaseNotFound
	}
	return s.PrepareDownload(releaseID)
}
