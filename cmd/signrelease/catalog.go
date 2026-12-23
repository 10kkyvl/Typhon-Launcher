package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"typhon/internal/storage"
)

//go:generate go run . -generate-launcher-catalog

func catalogPath(root string) string {
	return filepath.Join(root, "frontend", "src", "lib", "i18n", "releaseNotes.generated.json")
}

// 1.x clients cache the Russian text before installing the new executable.
// Bundle translations for that cache as well as the new release.
func launcherCatalog(root string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		return nil, fmt.Errorf("read release history: %w", err)
	}
	notes, err := parseChangelog(data)
	if err != nil {
		return nil, err
	}
	for i, n := range notes {
		if n.Version == "1.0.2" {
			notes = notes[:i+1]
			break
		}
	}
	if err := withTranslations(root, notes); err != nil {
		return nil, err
	}
	for _, n := range notes {
		if err := n.Validate(); err != nil {
			return nil, fmt.Errorf("validate %s: %w", n.Version, err)
		}
	}
	b, err := json.MarshalIndent(notes, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode launcher release notes: %w", err)
	}
	return append(b, '\n'), nil
}

func generateCatalog(root string) error {
	b, err := launcherCatalog(root)
	if err != nil {
		return err
	}
	return storage.WriteAtomicInExistingDir(catalogPath(root), b)
}
