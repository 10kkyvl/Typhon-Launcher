//go:build darwin && !devmock

package shortcut

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"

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

func Create(path string, link Link) (err error) {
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

	name, ok := bundleName(path)
	if !ok {
		return fmt.Errorf("shortcut: %s не является именем .app", path)
	}
	if existing, statErr := os.Lstat(path); statErr == nil {
		return checkBundle(path, link, existing, false)
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}

	// Publish a complete bundle without replacing anything that appeared
	// on the desktop during the write.
	stage, err := os.MkdirTemp(dir, ".typhon-shortcut-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(stage))
		}
	}()
	if err := writeBundle(stage, name, link); err != nil {
		return err
	}
	if err := unix.RenamexNp(stage, path, unix.RENAME_EXCL); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrOccupied
		}
		return fmt.Errorf("shortcut: публикация %s: %w", path, err)
	}
	return nil
}

func bundleName(path string) (string, bool) {
	name, ok := strings.CutSuffix(filepath.Base(path), shortcutExt)
	return name, ok && name != "" && name != "." && name != ".."
}

func writeBundle(path, name string, link Link) error {
	macOSDir := filepath.Join(path, "Contents", "MacOS")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		return fmt.Errorf("shortcut: создание %s: %w", macOSDir, err)
	}

	// Icon игнорируется: это путь к исполняемому файлу игры (.exe) или к
	// произвольному файлу-источнику иконки, а бандлу macOS нужен .icns —
	// конвертации в проекте нет, а без неё CFBundleIconFile указывал бы на
	// несуществующий ресурс. Finder в этом случае просто покажет бандлу
	// стандартную иконку приложения.
	plistPath := filepath.Join(path, "Contents", "Info.plist")
	if err := storage.WriteAtomicInExistingDir(plistPath, []byte(bundleInfoPlist(name))); err != nil {
		return fmt.Errorf("shortcut: запись Info.plist: %w", err)
	}

	execPath := filepath.Join(macOSDir, name)
	if err := storage.WriteAtomicInExistingDir(execPath, []byte(bundleLauncherScript(link))); err != nil {
		return fmt.Errorf("shortcut: запись исполняемого файла бандла: %w", err)
	}
	// storage.WriteAtomicInExistingDir сохраняет режим существующего файла или ставит
	// 0600 для нового: ни то, ни другое не даёт бита запуска, который нужен
	// исполняемому файлу бандла.
	//nolint:gosec // G302: это исполняемый файл бандла .app, ему нужен бит запуска; 0600 (как хочет gosec) сделал бы бандл незапускаемым
	if err := os.Chmod(execPath, 0o755); err != nil {
		return fmt.Errorf("shortcut: chmod исполняемого файла бандла: %w", err)
	}
	return nil
}

func removeExisting(path string, link Link, info fs.FileInfo) error {
	return checkBundle(path, link, info, true)
}

// Older bundles have no marker. Recognise the original two generated files
// byte for byte, including the launcher and the --play / --profile arguments.
// Keep the directory handle throughout and never recursively unlink a desktop path.
func checkBundle(path string, link Link, info fs.FileInfo, remove bool) (err error) {
	name, ok := bundleName(path)
	if !ok || !info.IsDir() {
		return ErrOccupied
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer func() {
		if errors.Is(err, fs.ErrNotExist) {
			err = errors.Join(ErrOccupied, err)
		}
		err = errors.Join(err, root.Close())
	}()
	opened, err := root.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(opened, info) {
		return ErrOccupied
	}
	const plist = "Contents/Info.plist"
	script := "Contents/MacOS/" + name
	for _, d := range []struct {
		path  string
		count int
	}{{".", 1}, {"Contents", 2}, {"Contents/MacOS", 1}} {
		if err := checkBundleDir(root, d.path, d.count); err != nil {
			return err
		}
	}
	for file, want := range map[string]string{plist: bundleInfoPlist(name), script: bundleLauncherScript(link)} {
		stat, err := root.Lstat(file)
		if err != nil {
			return err
		}
		if !stat.Mode().IsRegular() || stat.Size() != int64(len(want)) {
			return ErrOccupied
		}
		data, err := root.ReadFile(file)
		if err != nil {
			return err
		}
		if string(data) != want {
			return ErrOccupied
		}
		if !remove && file == script && stat.Mode()&0o100 == 0 {
			return ErrOccupied
		}
	}
	if !remove {
		return nil
	}
	for _, rel := range []string{script, plist, "Contents/MacOS", "Contents"} {
		if err := root.Remove(rel); err != nil {
			return err
		}
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(opened, current) {
		return ErrOccupied
	}
	return os.Remove(path)
}

func checkBundleDir(root *os.Root, dir string, want int) error {
	info, err := root.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return ErrOccupied
	}
	f, err := root.Open(dir)
	if err != nil {
		return err
	}
	names, err := f.Readdirnames(want + 1)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if len(names) != want {
		return ErrOccupied
	}
	return nil
}

const plistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>%s</string>
	<key>CFBundleExecutable</key>
	<string>%s</string>
	<key>CFBundleIdentifier</key>
	<string>%s</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
</dict>
</plist>
`

func bundleInfoPlist(name string) string {
	return fmt.Sprintf(plistTemplate, xmlEscape(name), xmlEscape(name), xmlEscape(bundleIdentifier(name)))
}

// bundleIdentifier строит CFBundleIdentifier из имени бандла: только ASCII
// буквы/цифры, остальное — дефис. Название игры не обязано быть валидным
// bundle id (там может быть кириллица, эмодзи, амперсанд), а бандл всё равно
// нужно собрать. Совпадение идентификаторов у разных ярлыков не страшно: они
// не регистрируются в системе, а просто запускаются двойным щелчком.
func bundleIdentifier(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "game"
	}
	return "com.typhon.shortcut." + slug
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "'", "&apos;")
	return s
}

// bundleLauncherScript формирует shell-скрипт, который cd'ается в WorkDir
// (если задан) и запускает Target с аргументами Args. Args — единая строка
// в стиле Windows (её же собирают вызывающие пакеты, ориентируясь на
// SetArguments из shortcut_windows.go), поэтому она разбивается на отдельные
// аргументы splitArgs так же, как Windows разобрал бы командную строку
// ярлыка при запуске, а не передаётся процессу одним слитным словом.
func bundleLauncherScript(link Link) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	if link.WorkDir != "" {
		fmt.Fprintf(&b, "cd %s || exit 1\n", shellQuote(link.WorkDir))
	}
	b.WriteString("exec")
	fmt.Fprintf(&b, " %s", shellQuote(link.Target))
	for _, arg := range splitArgs(link.Args) {
		fmt.Fprintf(&b, " %s", shellQuote(arg))
	}
	b.WriteString("\n")
	return b.String()
}

// shellQuote оборачивает s в одинарные кавычки для POSIX sh. Каждая
// одинарная кавычка внутри s заменяется на четыре символа: закрывающая
// кавычка, обратный слэш, экранированная кавычка, открывающая кавычка —
// классический приём для POSIX sh, где внутри одинарных кавычек нет вообще
// никаких escape-последовательностей. Без этого одинарная кавычка в пути к
// игре разорвала бы скрипт, либо — что хуже — позволила бы остатку строки
// выполниться как команда shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// splitArgs разбивает Args на отдельные аргументы так же, как Windows
// разбирает командную строку ярлыка при запуске: пробел — разделитель,
// двойные кавычки группируют кусок с пробелами в один аргумент. Кавычки в
// результат не попадают — их роль исчерпывается группировкой, как и в
// CommandLineToArgvW.
func splitArgs(args string) []string {
	var result []string
	var cur strings.Builder
	inQuotes := false
	hasCur := false
	for _, r := range args {
		switch {
		case r == '"':
			inQuotes = !inQuotes
			hasCur = true
		case unicode.IsSpace(r) && !inQuotes:
			if hasCur {
				result = append(result, cur.String())
				cur.Reset()
				hasCur = false
			}
		default:
			cur.WriteRune(r)
			hasCur = true
		}
	}
	if hasCur {
		result = append(result, cur.String())
	}
	return result
}
