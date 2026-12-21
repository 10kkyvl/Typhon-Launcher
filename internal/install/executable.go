package install

import (
	"context"

	"typhon/internal/exepicker"
)

const maxCandidates = exepicker.MaxCandidates

func FindExecutables(ctx context.Context, root, title string) ([]Candidate, error) {
	return exepicker.FindExecutables(ctx, root, title)
}

func LooksInstalled(ctx context.Context, dir, title string) ([]Candidate, bool, error) {
	return exepicker.LooksInstalled(ctx, dir, title)
}

func HighConfidence(c []Candidate) bool {
	return exepicker.HighConfidence(c)
}
