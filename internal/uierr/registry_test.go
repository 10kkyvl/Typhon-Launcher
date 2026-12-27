package uierr_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the wire vocabulary independent of either implementation. Scan
// platform-specific files too. Readers of somebody else's codes do not
// need another translation test of their own.
func TestErrorCodeRegistry(t *testing.T) {
	body, err := os.ReadFile("codes.txt")
	if err != nil {
		t.Fatal(err)
	}
	registry := make(map[string]bool)
	var previous string
	for _, code := range strings.Fields(string(body)) {
		if !dottedCode.MatchString(code) || code <= previous {
			t.Fatalf("codes.txt: invalid, repeated or unsorted code %q after %q", code, previous)
		}
		previous = code
		registry[code] = false
	}

	root := os.DirFS("..")
	scan := func(pkg string) {
		codes, emits := packageCodes(t, pkg)
		for code, source := range codes {
			if _, ok := registry[code]; !ok {
				t.Errorf("%s: code %q missing from codes.txt", source, code)
			}
			registry[code] = true
		}
		if emits && frontendReaders[pkg] == "" {
			requirePackageCheck(t, pkg)
		}
	}
	scan("..") // launcher package
	err = fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			scan(name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for code, used := range registry {
		if !used {
			t.Errorf("codes.txt: %q has no Go producer", code)
		}
	}
}

func requirePackageCheck(t *testing.T, pkg string) {
	t.Helper()
	path := filepath.Join("..", pkg, "uicodes_test.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err == nil {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && strings.HasPrefix(fn.Name.Name, "Test") {
				return
			}
		}
	}
	t.Errorf("%s: add a frontend reader check for this package", pkg)
}
