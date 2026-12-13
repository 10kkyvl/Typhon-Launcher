package achievements

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The codes are the contract with the interface: a code renamed or added on
// one side does not break the build, it quietly leaves the player the
// fallback words instead.
func TestErrorCodesMatchTheFrontendTable(t *testing.T) {
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var bodies [][]byte
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		bodies = append(bodies, body)
	}
	all := slices.Concat(bodies...)
	// A code is a uierr's literal, a constant a uierr is built from, or a
	// constant named for a code however it is cased (codeX, ErrCodeX); a file
	// name such as "achievements.json" is none of them.
	literal := regexp.MustCompile(`uierr\.(?:New|Wrap)\(\s*"(achievements\.[a-z0-9_]+)"`)
	named := regexp.MustCompile(`\b(?i:\w*code\w*)\s*(?:string\s*)?=\s*"(achievements\.[a-z0-9_]+)"`)
	built := regexp.MustCompile(`uierr\.(?:New|Wrap)\(\s*([A-Za-z_]\w*)\s*,`)
	var goCodes []string
	add := func(code string) {
		if !slices.Contains(goCodes, code) {
			goCodes = append(goCodes, code)
		}
	}
	for _, pattern := range []*regexp.Regexp{literal, named} {
		for _, match := range pattern.FindAllSubmatch(all, -1) {
			add(string(match[1]))
		}
	}
	for _, match := range built.FindAllSubmatch(all, -1) {
		value := regexp.MustCompile(`\b` + regexp.QuoteMeta(string(match[1])) + `\s*(?:string\s*)?=\s*"(achievements\.[a-z0-9_]+)"`).FindSubmatch(all)
		if value != nil {
			add(string(value[1]))
		}
	}
	if len(goCodes) < 3 {
		t.Fatalf("found %d achievements codes, want at least 3", len(goCodes))
	}

	tsPattern := regexp.MustCompile(`'(achievements\.[a-z0-9_]+)':`)
	for _, lang := range []string{"ru", "en"} {
		path := filepath.Join("..", "..", "frontend", "src", "lib", "i18n", "catalog", lang, "errLibrary.ts")
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		var tsCodes []string
		for _, match := range tsPattern.FindAllSubmatch(body, -1) {
			tsCodes = append(tsCodes, string(match[1]))
		}
		for _, code := range goCodes {
			if !slices.Contains(tsCodes, code) {
				t.Errorf("%q is returned from Go but %s/errLibrary.ts has no words for it", code, lang)
			}
		}
		for _, code := range tsCodes {
			if !slices.Contains(goCodes, code) {
				t.Errorf("%s/errLibrary.ts words %q, which achievements does not return", lang, code)
			}
		}
	}
}
