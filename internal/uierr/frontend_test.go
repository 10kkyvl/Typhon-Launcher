package uierr_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var frontendReaders = map[string]string{
	"autostart":    "settings",
	"diagnostics":  "services/logsUploadErrors.ts",
	"diskusage":    "diskusage/errors.ts",
	"extlib":       "errLibrary",
	"gamemode":     "errGameMode",
	"media":        "services/media.ts",
	"messaging":    "errChat",
	"overlay":      "errLibrary",
	"platform":     "errLibrary",
	"playlog":      "errLibrary",
	"redist":       "redist",
	"savebackup":   "errSaves",
	"screenshots":  "errLibrary",
	"sources/feed": "sources/sourceErrors.ts",
	"steamlink":    "errLibrary",
	"support":      "services/supportMessages.ts",
	"watchlist":    "errLibrary",
	"wrappers":     "modals",
}

// A code is either a translation key in each language, or is handled by
// a mapper before its text is looked up. Check the actual reader so that
// a second mention of the code elsewhere cannot mask a missing mapping.
func TestFrontendErrorCodes(t *testing.T) {
	for pkg, table := range frontendReaders {
		t.Run(pkg, func(t *testing.T) {
			codes, _ := packageCodes(t, pkg)
			if len(codes) == 0 {
				t.Fatal("no Go error codes found")
			}
			readers := make(map[string]map[string]string)
			for code, source := range codes {
				reader := table
				// Copy operations keep the install wire codes even when
				// called by other consumers of the shared filesystem code.
				if strings.HasPrefix(code, "install.") {
					reader = "install/installErrors.ts"
				}
				if readers[reader] == nil {
					readers[reader] = make(map[string]string)
				}
				readers[reader][code] = source
			}
			for reader, subset := range readers {
				checkReader(t, reader, subset)
			}
		})
	}
}

func checkReader(t *testing.T, table string, codes map[string]string) {
	t.Helper()
	paths := []string{table}
	if !strings.HasSuffix(table, ".ts") {
		paths = []string{"i18n/catalog/ru/" + table + ".ts", "i18n/catalog/en/" + table + ".ts"}
	}
	for _, path := range paths {
		body, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", path))
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		for code, source := range codes {
			if !strings.Contains(text, "'"+code+"'") && !strings.Contains(text, strconv.Quote(code)) {
				t.Errorf("%s: missing %q from %s", path, code, source)
			}
		}
	}
}

var dottedCode = regexp.MustCompile("^[a-z][a-z0-9_]*([.][a-z0-9_]+)+$")

// Include every platform's files, even when running on a different OS.
// Named codes can also travel through a classifier before uierr.Wrap.
func packageCodes(t *testing.T, pkg string) (map[string]string, bool) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", pkg, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]string)
	emits := false
	constants := make(map[string]string)
	used := make(map[string]string)
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.ValueSpec:
				for i, id := range node.Names {
					if i < len(node.Values) {
						if code := stringCode(node.Values[i]); code != "" {
							constants[id.Name] = code
							if strings.HasPrefix(id.Name, "ErrCode") || strings.HasPrefix(id.Name, "Code") || strings.HasPrefix(id.Name, "code") {
								used[id.Name] = path
							}
						}
					}
				}
			case *ast.CallExpr:
				fn, ok := node.Fun.(*ast.SelectorExpr)
				if !ok || len(node.Args) == 0 {
					break
				}
				if fn.Sel.Name == "noteLaunchFailureLocked" && len(node.Args) > 1 {
					if code := stringCode(node.Args[1]); code != "" {
						found[code] = path
					}
				}
				if fn.Sel.Name != "New" && fn.Sel.Name != "Wrap" {
					break
				}
				if name, ok := fn.X.(*ast.Ident); ok && name.Name == "uierr" {
					emits = true
					if id, ok := node.Args[0].(*ast.Ident); ok {
						used[id.Name] = path
					} else if code := stringCode(node.Args[0]); code != "" {
						found[code] = path
					} else if lit, ok := node.Args[0].(*ast.BasicLit); ok {
						t.Errorf("%s: invalid uierr code %s", path, lit.Value)
					}
				}
			}
			return true
		})
	}
	for name, path := range used {
		if code := constants[name]; code != "" {
			found[code] = path
		}
	}
	return found, emits
}

func stringCode(expr ast.Expr) string {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if value, err := strconv.Unquote(lit.Value); err == nil && dottedCode.MatchString(value) {
			return value
		}
	}
	return ""
}
