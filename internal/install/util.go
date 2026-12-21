package install

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"typhon/internal/download"
	"typhon/internal/titles"
)

func (s *Service) freeBytes(path string) (int64, error) {
	if path == "" {
		return 0, errEmptyDestination
	}
	info, err := s.freeSpace(path)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %w", errFreeSpaceUnknown, path, err)
	}
	if info.FreeBytes > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(info.FreeBytes), nil
}

func (s *Service) checkSpace(destination string, need int64) error {
	if need <= 0 {
		return nil
	}
	free, err := s.freeBytes(destination)
	if err != nil {
		return err
	}
	if free >= need {
		return nil
	}
	return fmt.Errorf("%w: нужно %s, свободно %s", errNotEnoughSpace, humanSize(need), humanSize(free))
}

func (s *Service) installRoots() []string {
	if len(s.roots) > 0 {
		return append([]string(nil), s.roots...)
	}
	paths := s.config().GamesRoots()
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		paths = append(paths, os.Getenv(env))
	}
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		if path == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(path))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, filepath.Clean(path))
	}
	return out
}

// sourceDir — то, что скачала эта загрузка, а не каталог загрузок целиком:
// однофайловая раздача лежит файлом рядом с чужими загрузками, и разбор их
// общего каталога выбрал бы чужой установщик или не нашёл бы архив вовсе.
// Destination целиком берётся, только когда под именем загрузки на диске
// ничего нет: так лежат раздачи без своего каталога (flat, inPlace).
func sourceDir(d download.Download) (string, error) {
	if d.Destination == "" {
		return "", fmt.Errorf("%w: у загрузки %s нет каталога назначения", errNoSource, d.ID)
	}
	if d.Flat || d.InPlace || d.Name == "" {
		return d.Destination, nil
	}
	nested := filepath.Join(d.Destination, d.Name)
	_, err := os.Stat(nested)
	switch {
	case err == nil:
		return nested, nil
	case errors.Is(err, fs.ErrNotExist):
		return d.Destination, nil
	default:
		return "", fmt.Errorf("%w: %w", errNoSource, err)
	}
}

func partialPath(item *Installation) string {
	if item.Destination == "" || !controlled(item.Type) {
		return ""
	}
	return item.Destination + partialSuffix
}

func volumeTarget(destination, fallback string) string {
	if destination != "" {
		return destination
	}
	return fallback
}

// progressTotal — знаменатель прогресса установки. EstimatedSize внешнего
// установщика — размер раздачи (сжатого репака), а не установленной игры: им
// нельзя мерить записанное, поэтому для exe/msi знаменатель неизвестен (0), а
// EstimatedSize остаётся только для проверки места.
func progressTotal(kind Type, p Plan) int64 {
	if external(kind) {
		return 0
	}
	return p.EstimatedSize
}

func requiredBytes(p Plan) int64 {
	size := p.EstimatedSize
	if size <= 0 && p.CompressedSize > 0 {
		size = p.CompressedSize * 3
	}
	if size <= 0 {
		return 0
	}
	return size + size/20
}

func validExecutable(path, destination string, kind Type) error {
	if path == "" {
		return errNoExecutable
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return errNoExecutable
	}
	dir := filepath.Dir(path)
	if dir == filepath.VolumeName(dir)+string(filepath.Separator) {
		return errOutsideInstall
	}
	if controlled(kind) && destination != "" && !inside(destination, path) {
		return errOutsideInstall
	}
	return nil
}

func gameTitle(raw string) string {
	if base := titles.Parse(raw).Base; base != "" {
		return base
	}
	return strings.TrimSpace(raw)
}

func sanitizeName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20, strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	cleaned = strings.TrimRight(cleaned, ". ")
	if cleaned == "" {
		return "Game"
	}
	return cleaned
}

func humanSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f ГБ", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f КБ", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d Б", bytes)
	}
}

func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("i%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
