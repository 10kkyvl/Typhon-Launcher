package install

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	installGoCodePattern = regexp.MustCompile(`uierr\.(?:New|Wrap)\(\s*"([^"]+)"`)
	// Пакет отдаёт коды двух пространств: install — про саму установку, wine —
	// про окружение CrossOver на macOS. Переводятся оба в одной таблице,
	// поэтому и сверяются одинаково. Префикс download. приходит из другого
	// пакета и здесь не проверяется.
	installTSCodePattern = regexp.MustCompile(`'((?:install|wine)\.[a-z0-9_]+)':`)
)

func installCodesIn(t *testing.T, pattern *regexp.Regexp, paths ...string) []string {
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

func installPackageCodes(t *testing.T, dir string) []string {
	t.Helper()
	goFiles, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatalf("не найдены файлы пакета: %v", err)
	}
	sources := make([]string, 0, len(goFiles))
	for _, f := range goFiles {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		sources = append(sources, f)
	}
	return installCodesIn(t, installGoCodePattern, sources...)
}

// Коды ошибок — контракт между Go и интерфейсом: переименование с одной
// стороны не ломает сборку, а тихо возвращает пользователю запасной текст.
func TestErrorCodesMatchTheFrontendTable(t *testing.T) {
	goCodes := installPackageCodes(t, ".")
	// Операции переноса и проверки файлов сохраняют коды установщика.
	for _, code := range installPackageCodes(t, filepath.Join("..", "platform")) {
		if strings.HasPrefix(code, "install.") {
			goCodes = append(goCodes, code)
		}
	}
	if len(goCodes) < 40 {
		t.Fatalf("в пакете найдено %d кодов, ожидалось не меньше 40", len(goCodes))
	}

	tsPath := filepath.Join("..", "..", "frontend", "src", "lib", "install", "installErrors.ts")
	tsCodes := installCodesIn(t, installTSCodePattern, tsPath)

	inTS := map[string]bool{}
	for _, code := range tsCodes {
		inTS[code] = true
	}
	for _, code := range goCodes {
		if !inTS[code] {
			t.Errorf("код %q возвращается из Go, но не переводится в installErrors.ts", code)
		}
	}

	inGo := map[string]bool{}
	for _, code := range goCodes {
		inGo[code] = true
	}
	for _, code := range tsCodes {
		if !inGo[code] {
			t.Errorf("код %q переводится в installErrors.ts, но Go его не возвращает", code)
		}
	}
}
