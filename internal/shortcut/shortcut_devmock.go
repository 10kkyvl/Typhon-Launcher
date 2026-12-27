//go:build devmock && !windows

package shortcut

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"typhon/internal/storage"
)

func Supported() bool { return true }

func DesktopDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("shortcut: домашний каталог: %w", err)
	}
	dir := filepath.Join(home, "Desktop")
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("shortcut: каталог Desktop %s: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("shortcut: %s не является каталогом", dir)
	}
	return dir, nil
}

func Create(path string, link Link) error {
	if path == "" {
		return errors.New("shortcut: путь ярлыка пуст")
	}
	if link.Target == "" {
		return errors.New("shortcut: цель ярлыка (Target) пуста")
	}
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("shortcut: каталог назначения %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("shortcut: %s не является каталогом", dir)
	}

	if err := checkDestination(path, link); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(link, "", "  ")
	if err != nil {
		return fmt.Errorf("shortcut: сериализация %s: %w", path, err)
	}
	if err := storage.WriteAtomicInExistingDir(path, encoded); err != nil {
		return fmt.Errorf("shortcut: запись %s: %w", path, err)
	}
	return nil
}

func matchFile(path string, link Link) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Size() > 1<<20 {
		return ErrOccupied
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var existing Link
	if err := json.Unmarshal(data, &existing); err != nil {
		return errors.Join(ErrOccupied, err)
	}
	if existing.Target != link.Target || existing.Args != link.Args {
		return ErrOccupied
	}
	return nil
}
