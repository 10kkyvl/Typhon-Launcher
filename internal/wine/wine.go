// Package wine запускает windows-программы на macOS через CrossOver или Wine.
// Пакет ничего не знает про игры, библиотеку и установку: он умеет найти
// рантайм, завести бутыль, запустить в нём команду, перечислить и убить
// процессы, перевести путь между native и windows.
package wine

import "errors"

// ErrNotInstalled — нет подходящего комплекта инструментов.
var ErrNotInstalled = errors.New("wine: CrossOver и Wine не найдены")

// Runtime — пути до CLI одного движка. Wine для CrossOver пуст.
type Runtime struct {
	Root       string
	Wine       string
	CxBottle   string
	CxStart    string
	WineServer string
	Version    string
}
