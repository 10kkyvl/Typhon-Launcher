//go:build !windows

package updates

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/settings"
	"typhon/internal/uierr"
)

// Unix temporary volumes support a sparse fixture without allocating
// the entire carry-over budget on the test runner.
func TestFullReleaseKeepsSavesBeyondCarryOverBudget(t *testing.T) {
	h := newHarness(t)
	plan := h.plan(t)
	h.service.settings = settingsWith(t, func(cfg *settings.Settings) { cfg.KeepPreviousVersion = settings.KeepPreviousOff })
	const name = "z.sav"
	writeFile(t, h.installDir, name, "data")
	if err := os.Truncate(filepath.Join(h.installDir, name), carryOverLimit+1); err != nil {
		t.Fatal(err)
	}
	if err := h.service.applyFullRelease(t.Context(), plan); !errors.Is(err, errCarryOver) || uierr.Code(err) != "updates.carry_over_limit" {
		t.Errorf("no specific carry-over limit code in %v", err)
	}
	assertCarryRecovery(t, h)
	if stat, err := os.Stat(filepath.Join(h.installDir, name)); err != nil || stat.Size() != carryOverLimit+1 {
		t.Fatalf("large save after recovery = %v, %v", stat, err)
	}
}
