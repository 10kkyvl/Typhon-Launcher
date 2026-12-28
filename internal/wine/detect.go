package wine

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

// Finder launches usually have no Homebrew directories on PATH.
func defaultRoots() []string {
	apps := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		apps = append(apps, filepath.Join(home, "Applications"))
	}
	var roots []string
	for _, name := range []string{"CrossOver.app", "Wine Stable.app", "Wine Staging.app", "Wine Devel.app", "Wine.app"} {
		for _, base := range apps {
			roots = append(roots, filepath.Join(base, name))
		}
	}
	if runtime.GOOS == "darwin" {
		roots = append(roots, "/opt/homebrew/bin", "/usr/local/bin")
		roots = append(roots, filepath.SplitList(os.Getenv("PATH"))...)
	}
	return roots
}

func Detect() (Runtime, error) {
	roots := defaultRoots()
	if os.Getenv("TYPHON_WINE_RUNTIME") == "wine" {
		return findStandalone(roots)
	}
	return detectAt(roots...)
}

func detectAt(roots ...string) (Runtime, error) {
	// Preserve existing CrossOver installations and their prefixes.
	for _, root := range roots {
		if filepath.Ext(root) != ".app" || !filepath.IsAbs(root) {
			continue
		}
		if rt, err := runtimeAt(root); err == nil {
			return rt, nil
		}
	}
	return findStandalone(roots)
}

func findStandalone(roots []string) (Runtime, error) {
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		if rt, ok := standaloneAt(root); ok {
			return rt, nil
		}
	}
	return Runtime{}, ErrNotInstalled
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

func standaloneAt(root string) (Runtime, bool) {
	bin := root
	bundle := filepath.Ext(root) == ".app"
	if bundle {
		bin = filepath.Join(root, "Contents", "Resources", "wine", "bin")
	}
	server := filepath.Join(bin, "wineserver")
	if !executable(server) {
		return Runtime{}, false
	}
	for _, name := range []string{"wine", "wine64"} {
		path := filepath.Join(bin, name)
		if !executable(path) {
			continue
		}
		rt := Runtime{Root: filepath.Dir(bin), Wine: path, WineServer: server}
		if bundle {
			rt.Root = root
			rt.Version = bundleVersion(filepath.Join(root, "Contents", "Info.plist"))
		}
		return rt, true
	}
	return Runtime{}, false
}

func runtimeAt(root string) (Runtime, error) {
	bin := filepath.Join(root, "Contents", "SharedSupport", "CrossOver", "bin")
	rt := Runtime{
		Root:       root,
		CxBottle:   filepath.Join(bin, "cxbottle"),
		CxStart:    filepath.Join(bin, "cxstart"),
		WineServer: filepath.Join(bin, "wineserver"),
	}
	for _, path := range []string{rt.CxBottle, rt.CxStart, rt.WineServer} {
		if !executable(path) {
			return Runtime{}, ErrNotInstalled
		}
	}
	rt.Version = bundleVersion(filepath.Join(root, "Contents", "Info.plist"))
	return rt, nil
}

// versionPattern читает CFBundleShortVersionString без парсера plist: версия
// нужна только для строки в «О программе» и диагностики, поэтому зависимость
// ради неё не оправдана, а её отсутствие не ошибка.
var versionPattern = regexp.MustCompile(
	`(?s)<key>CFBundleShortVersionString</key>\s*<string>([^<]*)</string>`)

func bundleVersion(plistPath string) string {
	data, err := os.ReadFile(plistPath)
	if err != nil {
		return ""
	}
	match := versionPattern.FindSubmatch(data)
	if match == nil {
		return ""
	}
	return string(match[1])
}
