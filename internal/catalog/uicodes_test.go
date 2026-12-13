package catalog

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	catalogGoCodePattern = regexp.MustCompile(`uierr\.(?:New|Wrap)\(\s*"([^"]+)"`)
	catalogTSCodePattern = regexp.MustCompile(`'(catalog\.[a-z0-9_]+)':`)
)

func catalogCodesIn(t *testing.T, pattern *regexp.Regexp, paths ...string) []string {
	t.Helper()
	seen := map[string]bool{}
	for _, path := range paths {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("не прочитан %s: %v", path, err)
		}
		for _, match := range pattern.FindAllStringSubmatch(string(body), -1) {
			seen[match[1]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for code := range seen {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// A list of file names went stale the day a code moved to a new file: the guard
// reads every source of the package.
func catalogGoSources(t *testing.T) []string {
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
	if len(sources) < 10 {
		t.Fatalf("found %d sources of the package, expected at least 10", len(sources))
	}
	return sources
}

// Коды ошибок — контракт между Go и интерфейсом: переименование с одной
// стороны не ломает сборку, а тихо возвращает пользователю запасной текст.
func TestErrorCodesMatchTheFrontendTable(t *testing.T) {
	goCodes := catalogCodesIn(t, catalogGoCodePattern, catalogGoSources(t)...)
	if len(goCodes) < 8 {
		t.Fatalf("в пакете найдено %d кодов, ожидалось не меньше 8", len(goCodes))
	}

	tsPath := filepath.Join("..", "..", "frontend", "src", "lib", "metadata", "metadataErrors.ts")
	tsCodes := catalogCodesIn(t, catalogTSCodePattern, tsPath)

	inTS := map[string]bool{}
	for _, code := range tsCodes {
		inTS[code] = true
	}
	for _, code := range goCodes {
		if !inTS[code] {
			t.Errorf("код %q возвращается из Go, но не переводится в metadataErrors.ts", code)
		}
	}

	inGo := map[string]bool{}
	for _, code := range goCodes {
		inGo[code] = true
	}
	for _, code := range tsCodes {
		if !inGo[code] {
			t.Errorf("код %q переводится в metadataErrors.ts, но Go его не возвращает", code)
		}
	}
}
