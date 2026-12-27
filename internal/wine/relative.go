package wine

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// A bootstrapper can leave a relative command line in ps. Never resolve it
// against Typhon's working directory. Only the game detector uses the file
// reported by the OS. Steam and stop commands still require absolute paths.
var relativeCommand = regexp.MustCompile("(?i)" + psHeader + `((?:\.\\[^/:]+|[^/:\s]+)\.exe)(?:\s.*)?$`)

func relativeGames(ctx context.Context, snapshot, root string, bottles []Bottle, shared driveMap, lookup func(int, time.Time) (string, string)) ([]Process, error) {
	if root == "" || len(bottles) == 0 && len(shared) == 0 {
		return nil, ctx.Err()
	}
	cx := filepath.Join(root, "Contents", "SharedSupport", "CrossOver")
	var found []Process
	for _, entry := range parseCommands(snapshot, relativeCommand) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		loader, image := lookup(entry.pid, entry.createdAt)
		if !underKey(loader, cx) || filepath.Clean(loader) != loader || !filepath.IsAbs(image) || filepath.Clean(image) != image {
			continue
		}
		rel := filepath.Clean(strings.ReplaceAll(entry.winPath, "\\", "/"))
		if !filepath.IsLocal(rel) || !strings.HasSuffix(strings.ToLower(image), "/"+strings.ToLower(rel)) {
			continue
		}
		win := imageWindowsPath(image, bottles, shared)
		if win != "" {
			found = append(found, Process{PID: entry.pid, Path: image, WinPath: win, CreatedAt: entry.createdAt})
		}
	}
	return found, ctx.Err()
}

func imageWindowsPath(path string, bottles []Bottle, shared driveMap) string {
	for _, b := range bottles {
		if underKey(path, b.Key) {
			win, err := b.ToWindows(path)
			if err == nil {
				return win
			}
		}
	}
	letter, root, ok := shared.drive(path)
	if !ok || letter == "c" {
		return ""
	}
	win, err := (Bottle{Games: root, Drive: letter}).ToWindows(path)
	if err != nil {
		return ""
	}
	return win
}
