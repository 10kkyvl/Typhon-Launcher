package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"typhon/internal/catalog"
	"typhon/internal/titles"
)

// Bump when title parsing, repacker detection, spellings or the query key
// algorithm changes. Dictionary changes have their own fingerprint.
const titleCacheVersion = 1

// An outdated match key should only invalidate a small part of a large feed.
const titlesPerDigest = 256

func reusableTitle(r *Release) bool {
	return r.Availability != AvailabilityRemoved && !r.Locked && !r.Ignored && r.MatchMethod != string(catalog.MethodOverride)
}

type titleInput struct {
	Raw, Hint, ToVersion string
}

func inputOf(r *Release) titleInput {
	return titleInput{r.RawTitle, r.GameHint, r.ToVersion}
}

func (m *titleMemo) current() bool {
	return m.generation == titles.Generation() && m.dict == titles.Active()
}

func (m *titleMemo) cached(r *Release) *Release {
	if m.previous == nil || !m.current() {
		return nil
	}
	return m.previous[inputOf(r)]
}

// A digest in sources.json must agree with the actual published releases.
// Either file may be older after a failed commit. Never infer a key from the
// release identity, which can survive a rename, or from a feed validator.
func (m *titleMemo) reuse(ctx context.Context, previous []*Release, saved []string) error {
	if len(saved) == 0 || len(previous) == 0 {
		return nil
	}
	for block := range slices.Chunk(previous, titlesPerDigest) {
		if len(saved) == 0 {
			break
		}
		want := saved[0]
		saved = saved[1:]
		if want == "" {
			continue
		}
		got, err := m.digest(ctx, block, false)
		if err != nil {
			return err
		}
		if got != want {
			continue
		}
		if m.previous == nil {
			m.previous = make(map[titleInput]*Release, len(previous))
		}
		for _, r := range block {
			if reusableTitle(r) {
				m.previous[inputOf(r)] = r
			}
		}
	}
	return nil
}

func (m *titleMemo) digests(ctx context.Context, list []*Release) ([]string, error) {
	var result []string
	for block := range slices.Chunk(list, titlesPerDigest) {
		digest, err := m.digest(ctx, block, true)
		if err != nil {
			return nil, err
		}
		result = append(result, digest)
	}
	return result, nil
}

// Only certify rows just parsed by this refresh. A partial match or manual
// override can leave a key from an earlier spelling attached to a release.
func (m *titleMemo) digest(ctx context.Context, list []*Release, publishing bool) (string, error) {
	if !m.current() {
		return "", nil
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	if err := enc.Encode([]any{titleCacheVersion, m.dict.Fingerprint()}); err != nil {
		return "", fmt.Errorf("encode title cache version: %w", err)
	}
	var row struct {
		Input                                                               titleInput
		Title, Normalized, Version, RawVersion, Edition, Platform, Repacker string
		Languages, Tags                                                     []string
		Year, DLCCount                                                      int
		Key                                                                 string
	}
	for i, r := range list {
		if err := interrupted(ctx, i); err != nil {
			return "", err
		}
		if !reusableTitle(r) {
			continue
		}
		row.Input = inputOf(r)
		row.Title, row.Normalized = r.Title, r.NormalizedTitle
		row.Version, row.RawVersion = r.Version, r.RawVersion
		row.Edition, row.Platform, row.Repacker = r.Edition, r.Platform, r.Repacker
		row.Languages, row.Tags = r.Languages, r.Tags
		row.Year, row.DLCCount = r.Year, r.DLCCount
		row.Key = ""
		if r.RemoteMatch != nil {
			row.Key = r.RemoteMatch.Key
			if row.Key == "" || publishing && row.Key != m.queryKey(r) {
				return "", nil
			}
		}
		if err := enc.Encode(&row); err != nil {
			return "", fmt.Errorf("encode release title: %w", err)
		}
	}
	if !m.current() {
		return "", nil
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
