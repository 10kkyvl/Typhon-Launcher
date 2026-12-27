package emulators

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	goCodePattern = regexp.MustCompile(`uierr\.New\(\s*"(emulators\.[a-z0-9_]+)"`)
	tsCodePattern = regexp.MustCompile(`'(emulators\.[a-z0-9_]+)':`)
)

func codesIn(t *testing.T, pattern *regexp.Regexp, paths ...string) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	for _, path := range paths {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		for _, match := range pattern.FindAllStringSubmatch(string(body), -1) {
			seen[match[1]] = true
		}
	}
	return seen
}

// A list of file names goes stale the day a code moves to a new file: the guard
// reads every source of the package.
func goSources(t *testing.T) []string {
	t.Helper()
	all, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	for _, name := range all {
		if !strings.HasSuffix(name, "_test.go") {
			sources = append(sources, name)
		}
	}
	if len(sources) == 0 {
		t.Fatal("no sources of the package found")
	}
	return sources
}

func TestErrorCodesMatchTheFrontendTables(t *testing.T) {
	goCodes := codesIn(t, goCodePattern, goSources(t)...)
	if len(goCodes) < 20 {
		t.Fatalf("found %d codes in the package, want at least 20", len(goCodes))
	}
	for _, locale := range []string{"ru", "en"} {
		path := filepath.Join("..", "..", "frontend", "src", "lib", "i18n", "catalog", locale, "errEmulators.ts")
		tsCodes := codesIn(t, tsCodePattern, path)
		for code := range goCodes {
			if !tsCodes[code] {
				t.Errorf("%s: %q is returned from Go but has no text", locale, code)
			}
		}
		for code := range tsCodes {
			if !goCodes[code] {
				t.Errorf("%s: %q has a text but Go never returns it", locale, code)
			}
		}
	}
}
