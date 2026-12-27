package deeplink

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every link code any file of the package returns is mapped in
// sourceErrors.ts to a key that has words in both catalogs: a code missing on
// either step leaves the player the fallback words.
func TestErrorCodesMatchTheFrontendTable(t *testing.T) {
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var goBody []byte
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		goBody = append(goBody, body...)
	}
	frontend := filepath.Join("..", "..", "frontend", "src", "lib")
	tsBody, err := os.ReadFile(filepath.Join(frontend, "sources", "sourceErrors.ts"))
	if err != nil {
		t.Fatalf("read sourceErrors.ts: %v", err)
	}
	catalogs := map[string][]byte{}
	for _, lang := range []string{"ru", "en"} {
		body, err := os.ReadFile(filepath.Join(frontend, "i18n", "catalog", lang, "errSources.ts"))
		if err != nil {
			t.Fatalf("read %s/errSources.ts: %v", lang, err)
		}
		catalogs[lang] = body
	}
	goCodes := regexp.MustCompile(`"(link\.[a-z_]+)"`).FindAllSubmatch(goBody, -1)
	if len(goCodes) < 5 {
		t.Fatalf("found %d link codes in the package, want at least 5", len(goCodes))
	}
	for _, match := range goCodes {
		code := string(match[1])
		row := regexp.MustCompile(`'` + regexp.QuoteMeta(code) + `':\s*'([\w.]+)'`).FindSubmatch(tsBody)
		if row == nil {
			t.Errorf("%q is returned from Go but sourceErrors.ts has no text for it", code)
			continue
		}
		key := regexp.MustCompile(`'` + regexp.QuoteMeta(string(row[1])) + `':`)
		for lang, body := range catalogs {
			if !key.Match(body) {
				t.Errorf("%q is said by %s, which %s/errSources.ts has no words for", code, row[1], lang)
			}
		}
	}
}
