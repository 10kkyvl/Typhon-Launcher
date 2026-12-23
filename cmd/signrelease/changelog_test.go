package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"typhon/internal/selfupdate"
	"typhon/internal/storage"
	"typhon/internal/version"
)

func TestBundledReleaseNotesMatchChangelogs(t *testing.T) {
	root := filepath.Join("..", "..")
	want, err := launcherCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(catalogPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
		t.Fatal("release translations changed: run go generate ./cmd/signrelease")
	}
}

func TestTranslationGenerationRefusesMismatchedNotes(t *testing.T) {
	dir := t.TempDir()
	source, err := parseChangelog([]byte(sampleChangelog))
	if err != nil {
		t.Fatal(err)
	}
	if err := withTranslations(dir, source); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing translation: %v", err)
	}
	write := func(lang, body string) {
		t.Helper()
		if err := storage.WriteAtomicInExistingDir(filepath.Join(dir, "CHANGELOG."+lang+".md"), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write("en", sampleChangelog)
	for _, bad := range []string{
		strings.Replace(sampleChangelog, "0.2.4", "0.2.5", 1),
		strings.Replace(sampleChangelog, "2026-08-28", "2026-08-27", 1),
		strings.Replace(sampleChangelog, "### Добавлено", "### Fixed", 1),
		strings.Replace(sampleChangelog, "### Добавлено", "### Added\n- Extra", 1),
	} {
		write("pt-BR", bad)
		if err := withTranslations(dir, source); err == nil {
			t.Error("accepted misaligned translation")
		}
	}
	write("pt-BR", sampleChangelog)
	if err := withTranslations(dir, source); err != nil {
		t.Fatal(err)
	}
}

func TestLauncherTranslationsInRelease(t *testing.T) {
	root := filepath.Join("..", "..")
	data, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	v := strings.TrimSpace(string(data))
	if version.IsPrerelease(version.Parse(v)) {
		t.Skip("beta builds use custom notes")
	}
	notes, err := loadReleaseNotes(config{version: v, changelog: filepath.Join(root, "CHANGELOG.md"), maxReleases: 7})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(notes)
	if err != nil {
		t.Fatal(err)
	}
	var wire []struct {
		Translations map[string]struct {
			Summary string
			Changes []string
		}
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"en", "pt-BR"} {
		tr, ok := wire[0].Translations[language]
		if !ok || tr.Summary == "" || len(tr.Changes) != len(notes[0].Changes) {
			t.Errorf("missing or incomplete %s translation", language)
		}
	}
}

const sampleChangelog = `# Changelog

Вводный текст, который не относится ни к одной версии.

## 0.2.4 — 2026-08-28
Ярлыки игр на рабочем столе.

### Добавлено
- Ярлык игры на рабочем столе
- Длинный пункт, который
  продолжается на следующей строке

### Исправлено
- Обновление больше не возвращает удалённые ярлыки

## 0.2.3 - 2026-08-27

### Fixed
- Что-то ещё
`

func TestParseChangelog(t *testing.T) {
	notes, err := parseChangelog([]byte(sampleChangelog))
	if err != nil {
		t.Fatalf("parseChangelog() error = %v", err)
	}
	if len(notes) != 2 {
		t.Fatalf("len(notes) = %d, want 2", len(notes))
	}

	top := notes[0]
	if top.Version != "0.2.4" {
		t.Fatalf("Version = %q, want 0.2.4", top.Version)
	}
	if got := top.PublishedAt.Format("2006-01-02"); got != "2026-08-28" {
		t.Fatalf("PublishedAt = %q, want 2026-08-28", got)
	}
	if top.Summary != "Ярлыки игр на рабочем столе." {
		t.Fatalf("Summary = %q", top.Summary)
	}
	if len(top.Changes) != 3 {
		t.Fatalf("len(Changes) = %d, want 3", len(top.Changes))
	}
	if top.Changes[0].Kind != selfupdate.ChangeAdded {
		t.Fatalf("Changes[0].Kind = %q, want added", top.Changes[0].Kind)
	}
	if top.Changes[1].Text != "Длинный пункт, который продолжается на следующей строке" {
		t.Fatalf("Changes[1].Text = %q, want the continuation joined in", top.Changes[1].Text)
	}
	if top.Changes[2].Kind != selfupdate.ChangeFixed {
		t.Fatalf("Changes[2].Kind = %q, want fixed", top.Changes[2].Kind)
	}
	if notes[1].Version != "0.2.3" || notes[1].Summary != "" {
		t.Fatalf("second entry = %+v, want 0.2.3 with no summary", notes[1])
	}
	if notes[1].Changes[0].Kind != selfupdate.ChangeFixed {
		t.Fatalf("english section did not map to a kind: %+v", notes[1].Changes[0])
	}
}

func TestParseChangelogRejects(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr error
	}{
		{
			name:    "no entries",
			body:    "# Changelog\n\nПросто текст.\n",
			wantErr: errChangelogEmpty,
		},
		{
			name:    "heading without a date",
			body:    "## 0.2.4\n\n### Добавлено\n- пункт\n",
			wantErr: errChangelogHeading,
		},
		{
			name:    "unparsable date",
			body:    "## 0.2.4 — вчера\n\n### Добавлено\n- пункт\n",
			wantErr: errChangelogHeading,
		},
		{
			name:    "unknown section",
			body:    "## 0.2.4 — 2026-08-28\n\n### Придумано\n- пункт\n",
			wantErr: errChangelogSection,
		},
		{
			name:    "bullet outside a section",
			body:    "## 0.2.4 — 2026-08-28\n- пункт\n",
			wantErr: errChangelogStray,
		},
		{
			name:    "continuation without a bullet",
			body:    "## 0.2.4 — 2026-08-28\n\n### Добавлено\nпродолжение ниоткуда\n",
			wantErr: errChangelogOrphan,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseChangelog([]byte(tt.body))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("parseChangelog() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestParseChangelogEntriesAreValidReleaseNotes(t *testing.T) {
	notes, err := parseChangelog([]byte(sampleChangelog))
	if err != nil {
		t.Fatalf("parseChangelog() error = %v", err)
	}
	for _, n := range notes {
		if err := n.Validate(); err != nil {
			t.Fatalf("%s: Validate() error = %v", n.Version, err)
		}
	}
}

func TestReleaseNotesFor(t *testing.T) {
	t.Run("trims to the limit", func(t *testing.T) {
		notes, err := releaseNotesFor([]byte(sampleChangelog), "0.2.4", 1)
		if err != nil {
			t.Fatalf("releaseNotesFor() error = %v", err)
		}
		if len(notes) != 1 || notes[0].Version != "0.2.4" {
			t.Fatalf("notes = %+v, want only 0.2.4", notes)
		}
	})

	t.Run("refuses to release a version the changelog does not describe", func(t *testing.T) {
		_, err := releaseNotesFor([]byte(sampleChangelog), "0.2.5", 10)
		if !errors.Is(err, errChangelogVersionHead) {
			t.Fatalf("releaseNotesFor() error = %v, want errChangelogVersionHead", err)
		}
	})
}

func TestBuildManifestTakesNotesFromTheChangelog(t *testing.T) {
	notes, err := parseChangelog([]byte(sampleChangelog))
	if err != nil {
		t.Fatalf("parseChangelog() error = %v", err)
	}
	artifacts := []selfupdate.Artifact{{
		OS:     "windows",
		Arch:   "amd64",
		Kind:   selfupdate.KindInstaller,
		Name:   "typhon-amd64-installer.exe",
		URL:    "https://api.example.com/launcher/download/0.2.4/typhon-amd64-installer.exe",
		Size:   1024,
		SHA256: strings.Repeat("0123456789abcdef", 4),
	}}

	m, err := buildManifest("0.2.4", "", notes[0].PublishedAt, notes, artifacts)
	if err != nil {
		t.Fatalf("buildManifest() error = %v", err)
	}
	if m.Notes != notes[0].Summary {
		t.Fatalf("Notes = %q, want the summary of the top entry", m.Notes)
	}
	if len(m.Releases) != len(notes) {
		t.Fatalf("len(Releases) = %d, want %d", len(m.Releases), len(notes))
	}

	explicit, err := buildManifest("0.2.4", "своя строка", notes[0].PublishedAt, notes, artifacts)
	if err != nil {
		t.Fatalf("buildManifest() error = %v", err)
	}
	if explicit.Notes != "своя строка" {
		t.Fatalf("Notes = %q, want the explicit -notes value to win", explicit.Notes)
	}
}

// The release workflow signs whatever this file says; a changelog that no
// longer parses, or whose top entry drifted from VERSION, breaks the release
// and is worth catching here instead.
func TestRepositoryChangelogMatchesVersion(t *testing.T) {
	root := filepath.Join("..", "..")
	data, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("read CHANGELOG.md: %v", err)
	}
	rawVersion, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	release := strings.TrimSpace(string(rawVersion))

	// A beta is signed with -notes and no changelog, so the top entry is still
	// the last stable release.
	var notes []selfupdate.ReleaseNote
	if version.IsPrerelease(version.Parse(release)) {
		notes, err = parseChangelog(data)
	} else {
		notes, err = releaseNotesFor(data, release, 10)
	}
	if err != nil {
		t.Fatalf("releaseNotesFor(CHANGELOG.md, %q) error = %v", release, err)
	}
	for _, n := range notes {
		if err := n.Validate(); err != nil {
			t.Fatalf("%s: Validate() error = %v", n.Version, err)
		}
	}
}
