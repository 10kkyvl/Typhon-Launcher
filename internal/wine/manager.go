package wine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// bottleTemplate — шаблон CrossOver, из которого заводятся все наши бутыли.
// Один на всех сознательно: игры различаются твиками поверх, а не базой, и
// общий шаблон делает поломку воспроизводимой.
const bottleTemplate = "win10_64"

var errNoGamesPath = errors.New("wine: путь папки игр не задан")

// Manager владеет бутылями Typhon внутри каталога бутылей CrossOver.
type Manager struct {
	rt         Runtime
	BottlesDir string

	// psOutput подменяет чтение таблицы процессов в тестах: настоящий ps на
	// машине сборки покажет что угодно, кроме нужного.
	psOutput   func() (string, error)
	processEnv func(pid int) (string, error)

	// killTimeout переопределяет killTimeout по умолчанию в тестах: там нужен
	// короткий таймаут, чтобы не ждать настоящих секунд на зависшем скрипте.
	killTimeout time.Duration
}

func NewManager(rt Runtime) *Manager {
	return &Manager{rt: rt, BottlesDir: defaultBottlesDir(rt)}
}

func defaultBottlesDir(rt Runtime) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return ""
	}
	support := filepath.Join(home, "Library", "Application Support")
	if rt.Wine != "" {
		return filepath.Join(support, "Typhon", "Wine", "Bottles")
	}
	return filepath.Join(support, "CrossOver", "Bottles")
}

// Runtime отдаёт рантайм, с которым менеджер работает: версия нужна
// вызывающим для диагностики.
func (m *Manager) Runtime() Runtime { return m.rt }

// EnsureContext возвращает бутыль под этот каталог установки, заводя его при первом
// обращении. Буква диска возвращается на папку игр при каждом вызове.
func (m *Manager) EnsureContext(ctx context.Context, destDir, gamesPath string) (Bottle, error) {
	if err := ctx.Err(); err != nil {
		return Bottle{}, err
	}
	if strings.TrimSpace(gamesPath) == "" {
		return Bottle{}, errNoGamesPath
	}
	dest, err := filepath.Abs(destDir)
	if err != nil {
		return Bottle{}, fmt.Errorf("путь установки %s: %w", destDir, err)
	}
	games, err := filepath.Abs(gamesPath)
	if err != nil {
		return Bottle{}, fmt.Errorf("путь папки игр %s: %w", gamesPath, err)
	}

	if existing, ok := m.Lookup(dest); ok {
		if err := ensureDrive(existing.Path, existing.Drive, games); err != nil {
			return Bottle{}, err
		}
		return existing, nil
	}

	name := bottleName(dest)
	path := filepath.Join(m.BottlesDir, name)
	// A failed lookup does not prove the directory is free. Cleanup after
	// creation may only remove a directory this call could have created.
	if m.BottlesDir == "" || strings.EqualFold(name, SharedBottleName()) {
		return Bottle{}, fmt.Errorf("wine: cannot create private bottle %s", name)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = os.ErrExist
		}
		return Bottle{}, fmt.Errorf("wine: cannot create bottle %s: %w", path, err)
	}
	if m.rt.Wine != "" {
		if err := m.initPrefix(ctx, path); err != nil {
			return Bottle{}, err
		}
	} else {
		//nolint:gosec // G204: путь до cxbottle получен из Detect, имя бутыля построено bottleName
		cmd := exec.Command(m.rt.CxBottle, "--bottle", name, "--create",
			"--template", bottleTemplate, "--description", "Typhon: "+filepath.Base(dest))
		if out, err := cmd.CombinedOutput(); err != nil {
			return Bottle{}, fmt.Errorf("создание бутыля %s: %w: %s", name, err, strings.TrimSpace(string(out)))
		}
	}

	letter, err := freeDrive(filepath.Join(path, "dosdevices"))
	if err != nil {
		return Bottle{}, cleanupFailedBottle(path, err)
	}
	if err := ensureDrive(path, letter, games); err != nil {
		return Bottle{}, cleanupFailedBottle(path, err)
	}
	b := Bottle{Key: dest, Name: name, Path: path, Drive: letter, Games: games}
	if err := writeMarker(path, b); err != nil {
		return Bottle{}, cleanupFailedBottle(path, err)
	}
	return b, nil
}

// cleanupFailedBottle убирает каталог, который этот же вызов Ensure только
// что материализовал через cxbottle --create (~300 МБ), если что-то после
// этого не задалось: без typhon-bottle.json (её пишет writeMarker — самый
// последний шаг) List и Lookup такой каталог никогда не увидят, и он
// останется сиротой до ручной уборки в Finder. Уже существующий бутыль
// (найденный через Lookup, см. ветку выше) сюда не попадает: у него другой
// путь возврата, до первого cxbottle --create этого вызова.
func cleanupFailedBottle(path string, cause error) error {
	if rmErr := os.RemoveAll(path); rmErr != nil {
		return fmt.Errorf("%w (уборка каталога бутыля %s: %w)", cause, path, rmErr)
	}
	return cause
}

// List перечисляет только наши бутыли: чужие, заведённые пользователем в
// CrossOver руками, метки не имеют и нас не касаются.
func (m *Manager) List() ([]Bottle, error) {
	if m.BottlesDir == "" {
		return nil, errors.New("wine: каталог бутылей неизвестен")
	}
	entries, err := os.ReadDir(m.BottlesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("чтение %s: %w", m.BottlesDir, err)
	}
	out := make([]Bottle, 0, len(entries))
	shared := SharedBottleName()
	for _, entry := range entries {
		if !entry.IsDir() || strings.EqualFold(entry.Name(), shared) {
			continue
		}
		// A copied or renamed bottle still contains the original CLI name.
		if b, ok := readMarker(filepath.Join(m.BottlesDir, entry.Name())); ok && b.Name == entry.Name() {
			out = append(out, b)
		}
	}
	return out, nil
}

// Lookup находит бутыль по любому пути внутри каталога установки: библиотека
// знает только путь исполняемого файла, а ключ бутыля — каталог установки.
func (m *Manager) Lookup(anyPath string) (Bottle, bool) {
	path, err := filepath.Abs(anyPath)
	if err != nil {
		return Bottle{}, false
	}
	list, err := m.List()
	if err != nil {
		return Bottle{}, false
	}
	best := Bottle{}
	found := false
	for _, b := range list {
		if !underKey(path, b.Key) {
			continue
		}
		// Вложенные каталоги установки маловероятны, но если есть —
		// выигрывает самый конкретный.
		if !found || len(b.Key) > len(best.Key) {
			best, found = b, true
		}
	}
	return best, found
}

func underKey(path, key string) bool {
	return path == key || strings.HasPrefix(path, key+string(filepath.Separator))
}

// Remove сносит бутыль установки. Отсутствие бутыля не ошибка: удаление игры,
// поставленной до появления macOS-поддержки, обязано доходить до конца.
func (m *Manager) Remove(destDir string) error {
	dest, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("wine: resolve installation path: %w", err)
	}
	b, ok := m.Lookup(dest)
	if !ok || b.Key != dest {
		return nil
	}
	if m.rt.Wine != "" {
		if b.Name != bottleName(dest) {
			return fmt.Errorf("wine: unexpected prefix %s", b.Name)
		}
		if err := os.RemoveAll(b.Path); err != nil {
			return fmt.Errorf("wine: remove prefix %s: %w", b.Name, err)
		}
		return nil
	}
	//nolint:gosec // G204: имя бутыля прочитано из нашей же метки
	cmd := exec.Command(m.rt.CxBottle, "--bottle", b.Name, "--delete", "--force")
	if out, err := cmd.CombinedOutput(); err != nil {
		// cxbottle мог не справиться, но каталог всё равно надо убрать:
		// осиротевший бутыль хуже, чем лишняя строка в логе.
		if rmErr := os.RemoveAll(b.Path); rmErr != nil {
			return fmt.Errorf("удаление бутыля %s: %w: %s", b.Name, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if err := os.RemoveAll(b.Path); err != nil {
		return fmt.Errorf("удаление каталога бутыля %s: %w", b.Path, err)
	}
	return nil
}
