package titles

import (
	"math"
	"testing"
)

func TestAutomaticMatchThresholds(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		profile                         MatchProfile
		minimum, closeRival, clearRival float64
	}{
		{"catalog", CatalogProfile(), 0.93, 0.961, 0.959},
		{"provider", ProviderProfile(), 0.90, 0.951, 0.949},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.profile.CanPick(math.Nextafter(tc.minimum, 0), -1) || !tc.profile.CanPick(tc.minimum, -1) {
				t.Fatalf("automatic threshold changed from %.2f", tc.minimum)
			}
			if tc.profile.CanPick(1, tc.closeRival) || !tc.profile.CanPick(1, tc.clearRival) {
				t.Fatal("changed ambiguity margin")
			}
		})
	}
}
