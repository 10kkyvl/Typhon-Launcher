package metadata

import (
	"bytes"
	"fmt"
	"image"
	"log/slog"
	"time"

	"typhon/internal/catalog"
)

// Keep the library background and wordmark independent of the gallery.
// A changed URL can be tried without losing the last usable local file.
type libraryImage struct {
	kind     AssetType
	previous MediaAsset
	download string
}

func (s *Service) libraryImages(game catalog.Game, meta GameMetadata, previous []MediaAsset) [2]libraryImage {
	_, app := matchIDs(meta)
	slots := [2]libraryImage{{kind: AssetLibraryHero}, {kind: AssetLogo}}
	if app == "" {
		return slots
	}
	same := sameMatch(game, meta) && game.ExternalIDs.Steam == app
	for i, ref := range []*ImageRef{meta.LibraryHero, meta.Logo} {
		slot := &slots[i]
		if ref != nil {
			slot.download = ref.URL
		}
		if !same {
			continue
		}
		for _, a := range previous {
			if a.Type != slot.kind {
				continue
			}
			// A missing cache file is not a usable fallback.
			if file, err := s.assetFile(a); err == nil && file != "" {
				slot.previous = a
				if a.SourceURL == slot.download && time.Since(a.CreatedAt) < s.ttl {
					slot.download = ""
				}
			}
			break
		}
	}
	return slots
}

// acceptLibraryImages consumes exactly the requests that libraryImages
// scheduled. Rolled-back batches remove new files only.
func (batch *assetBatch) acceptLibraryImages(gameID string, slots [2]libraryImage, results []storedImage) int {
	used := 0
	for _, slot := range slots {
		selected := slot.previous
		if slot.download != "" {
			r := results[used]
			used++
			if r.err == nil {
				selected = r.asset
				batch.created = append(batch.created, selected)
			} else {
				slog.Debug("optional Steam image unavailable", "kind", slot.kind, "game", gameID, "error", r.err)
			}
		}
		if selected.ID != "" {
			batch.assets = append(batch.assets, selected)
			if slot.kind == AssetLibraryHero {
				batch.hero = selected.ID
			}
		}
	}
	return used
}

func fitsLibraryHero(w, h int) bool {
	if w < minHeroWidth || h <= 0 {
		return false
	}
	// The standard 1920×620 Steam background is wider than a screenshot.
	ratio := float64(w) / float64(h)
	return ratio >= 2.7 && ratio <= 3.5
}

// Validate the downloaded file, not the dimensions the provider reported.
// Bound decoding before allocation, and keep text instead of an empty or
// rectangular logo. A header alone is no proof that the file can be shown.
func validateLibraryImage(kind AssetType, img fetchedImage) error {
	switch kind {
	case AssetLogo:
		if img.Format != "png" || img.Width < 8 || img.Height < 8 || img.Width > 4096 || img.Height > 4096 || img.Width*img.Height > 4<<20 {
			return errImageFormat
		}
	case AssetLibraryHero:
		if !fitsLibraryHero(img.Width, img.Height) || img.Width > 5120 || img.Height > 2048 {
			return errImageFormat
		}
	default:
		return nil
	}
	decoded, _, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return fmt.Errorf("%w: %w", errImageFormat, err)
	}
	if kind == AssetLogo && !usableWordmark(decoded) {
		return errImageFormat
	}
	return nil
}

func usableWordmark(img image.Image) bool {
	b := img.Bounds()
	alpha := func(x, y int) uint32 {
		_, _, _, a := img.At(x, y).RGBA()
		return a >> 8
	}
	left, right, top, bottom := b.Min.X, b.Max.X-1, b.Min.Y, b.Max.Y-1
	if alpha(left, top) >= 200 && alpha(right, top) >= 200 && alpha(left, bottom) >= 200 && alpha(right, bottom) >= 200 {
		return false
	}
	for y := top; y <= bottom; y++ {
		for x := left; x <= right; x++ {
			if alpha(x, y) >= 32 {
				return true
			}
		}
	}
	return false
}
