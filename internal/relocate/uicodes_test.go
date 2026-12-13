package relocate

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	goCodePattern = regexp.MustCompile(`uierr\.(?:New|Wrap)\(\s*"([^"]+)"`)
	tsCodePattern = regexp.MustCompile(`'(relocate\.[a-z0-9_]+)':`)
)

func codesIn(t *testing.T, pattern *regexp.Regexp, paths ...string) []string {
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

// Коды ошибок — контракт между Go и интерфейсом: переименование с одной
// стороны не ломает сборку, а тихо возвращает пользователю запасной текст.
func TestErrorCodesMatchTheFrontendTable(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	var sources []string
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			sources = append(sources, file)
		}
	}
	goCodes := codesIn(t, goCodePattern, sources...)
	if len(goCodes) < 15 {
		t.Fatalf("в пакете найдено %d кодов, ожидалось не меньше 15", len(goCodes))
	}

	// The Disk usage screen shows a refusal over the move's temporary folders and
	// reads the install table; every other code reaches the move's own screens.
	// Each code is held to the table of its screen, not to either of the two.
	lib := filepath.Join("..", "..", "frontend", "src", "lib")
	tables := map[string]string{
		"moveMessages.ts":  filepath.Join(lib, "relocate", "moveMessages.ts"),
		"installErrors.ts": filepath.Join(lib, "install", "installErrors.ts"),
	}
	tableOf := func(code string) string {
		if code == "relocate.staging_refused" || code == "relocate.staging_reserved" {
			return "installErrors.ts"
		}
		return "moveMessages.ts"
	}
	inTable := map[string]map[string]bool{}
	for name, path := range tables {
		inTable[name] = map[string]bool{}
		for _, code := range codesIn(t, tsCodePattern, path) {
			inTable[name][code] = true
		}
	}

	inGo := map[string]bool{}
	for _, code := range goCodes {
		inGo[code] = true
		if table := tableOf(code); !inTable[table][code] {
			t.Errorf("код %q возвращается из Go, но не переводится в %s", code, table)
		}
	}
	for name, codes := range inTable {
		for code := range codes {
			if !inGo[code] {
				t.Errorf("код %q переводится в %s, но Go его не возвращает", code, name)
				continue
			}
			if table := tableOf(code); table != name {
				t.Errorf("код %q записан в %s, а его экран читает %s", code, name, table)
			}
		}
	}
}
