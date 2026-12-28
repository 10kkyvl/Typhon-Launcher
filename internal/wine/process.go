package wine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Process — один процесс, работающий внутри бутыля.
type Process struct {
	PID       int
	WinPath   string
	Path      string
	CreatedAt time.Time
}

type psEntry struct {
	pid       int
	winPath   string
	createdAt time.Time
}

// psLine разбирает строку `ps -axww -o pid,lstart,command`: pid, время старта в
// формате lstart, затем команда. Нас интересуют только строки, где команда
// начинается с буквы диска — так wine печатает windows-программы, и это
// единственный признак, отличающий их от нативных процессов.
const psHeader = `^\s*(\d+)\s+(\w{3}\s+\w{3}\s+\d+\s+\d+:\d+:\d+\s+\d{4})\s+`

var psLine = regexp.MustCompile(psHeader + `([A-Za-z]:\\.*)$`)

// psExeSuffix отрезает аргументы: путь до exe кончается на .exe, а всё после —
// параметры запуска. Пробелы внутри самого пути при этом сохраняются.
var psExeSuffix = regexp.MustCompile(`(?i)^(.*?\.exe)(\s.*)?$`)

const lstartLayout = "Mon Jan _2 15:04:05 2006"

func parsePS(out string) []psEntry {
	return parseCommands(out, psLine)
}

func parseCommands(out string, pattern *regexp.Regexp) []psEntry {
	entries := make([]psEntry, 0, 8)
	for _, line := range strings.Split(out, "\n") {
		match := pattern.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if match == nil {
			continue
		}
		pid, err := strconv.ParseInt(match[1], 10, 32)
		if err != nil || pid <= 0 {
			continue
		}
		started, err := time.ParseInLocation(lstartLayout, normalizeSpaces(match[2]), time.Local)
		if err != nil {
			continue
		}
		path := strings.TrimSpace(match[3])
		if exe := psExeSuffix.FindStringSubmatch(path); exe != nil {
			path = exe[1]
		}
		entries = append(entries, psEntry{pid: int(pid), winPath: path, createdAt: started})
	}
	return entries
}

// normalizeSpaces сводит двойной пробел lstart для однозначных дней к
// одинарному, который понимает layout с _2.
func normalizeSpaces(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// processList читает таблицу процессов. ps подчинён ctx: зависший ps иначе
// держал бы цикл детекта и остановку сервиса до своего завершения.
func (m *Manager) processList(ctx context.Context) (string, error) {
	if m.psOutput != nil {
		return m.psOutput()
	}
	out, err := psOutput(ctx, "-axww", "-o", "pid,lstart,command")
	if err != nil {
		return "", fmt.Errorf("перечисление процессов: %w", err)
	}
	return out, nil
}

// psOutput запускает ps под ctx. WaitDelay нужен, потому что убитый ps может
// оставить потомка с открытым stdout, и без него Wait ждал бы закрытия канала.
// Причина отмены возвращается как ошибка ctx, чтобы вызывающий отличил её от
// сбоя самого ps.
func psOutput(ctx context.Context, args ...string) (string, error) {
	//nolint:gosec // G204: аргументы ps собраны внутри пакета из констант и pid
	cmd := exec.CommandContext(ctx, "ps", args...)
	// lstart uses English month names, while game paths may use non-ASCII characters.
	cmd.Env = append(os.Environ(), "LC_ALL=en_US.UTF-8")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", err
	}
	return string(out), nil
}

func (m *Manager) processEnvironment(ctx context.Context, pid int) (string, error) {
	if m.processEnv != nil {
		return m.processEnv(pid)
	}
	out, err := psOutput(ctx, "e", "-p", strconv.Itoa(pid), "-o", "command=")
	if err != nil {
		return "", fmt.Errorf("ps %d: %w", pid, err)
	}
	return out, nil
}

var environmentAssignment = regexp.MustCompile(`\s+[A-Za-z_][A-Za-z0-9_]*=`)

func processRunsInBottle(environment, bottle string) bool {
	if bottle == "" {
		return false
	}
	value, ok := processEnvironmentValue(environment, "CX_BOTTLE")
	return ok && value == bottle
}

func processEnvironmentValue(environment, key string) (string, bool) {
	text := " " + environment
	marker := " " + key + "="
	start := strings.LastIndex(text, marker)
	if start < 0 {
		return "", false
	}
	value := text[start+len(marker):]
	if next := environmentAssignment.FindStringIndex(value); next != nil {
		value = value[:next[0]]
	}
	return strings.TrimSpace(value), true
}

func (m *Manager) entries(snapshot string) []psEntry {
	if m.rt.Wine == "" {
		return parsePS(snapshot)
	}
	// Only allow the selected loader before the Windows path. A shell
	// mentioning the whole Wine command in its arguments is not the game.
	bin := regexp.QuoteMeta(filepath.Dir(m.rt.Wine))
	loader := `(?:"?(?:` + bin + `/)?wine(?:64)?(?:-preloader)?"?\s+)?`
	return parseCommands(snapshot, regexp.MustCompile("(?i)"+psHeader+loader+`"?([A-Za-z]:\\[^"]+)(?:".*)?$`))
}

func (m *Manager) prefix(pid int) (string, error) {
	if m.processEnv != nil {
		env, err := m.processEnv(pid)
		prefix, _ := processEnvironmentValue(env, "WINEPREFIX")
		return prefix, err
	}
	return wineProcessPrefix(pid)
}

// A drive letter can refer to different directories in different prefixes.
// Restrict each candidate before translating its path, including the shared Z: drive.
func (m *Manager) processDrives(pid int, bottles []Bottle, shared driveMap) ([]Bottle, driveMap) {
	if m.rt.Wine == "" {
		return bottles, shared
	}
	prefix, err := m.prefix(pid)
	if err != nil || !filepath.IsAbs(prefix) {
		return nil, nil
	}
	if shared != nil && prefix == filepath.Join(m.BottlesDir, SharedBottleName()) {
		return nil, shared
	}
	for i, b := range bottles {
		if prefix == b.Path {
			return bottles[i : i+1], nil
		}
	}
	return nil, nil
}

// Processes отбирает процессы, чей путь после перевода в native лежит внутри
// каталога установки этого бутыля. Буква сама по себе не признак: разные
// бутыли могут независимо выбрать одну и ту же свободную букву.
func (m *Manager) Processes(ctx context.Context, b Bottle) ([]Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := m.processList(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]Process, 0, 4)
	for _, entry := range m.entries(out) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p, ok := match(entry, b); ok {
			owned, _ := m.processDrives(entry.pid, []Bottle{b}, nil)
			if len(owned) > 0 {
				result = append(result, p)
			}
		}
	}
	return result, ctx.Err()
}

// AllProcesses перечисляет процессы всех наших бутылей: цикл детекта игр
// спрашивает про систему целиком, а не про конкретную игру.
//
// Общий бутыль (тот, где стоит Steam) добавляется сюда отдельной веткой, и
// это не роскошь: без неё игра, запущенная в нём, не попадает ни в один
// снимок, а цикл детекта закрывает её сессию на первом же тике — то есть
// через секунду после старта.
func (m *Manager) AllProcesses(ctx context.Context) ([]Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bottles, err := m.List()
	if err != nil {
		return nil, err
	}
	out, err := m.processList(ctx)
	if err != nil {
		return nil, err
	}
	shared, err := m.sharedDrives()
	if err != nil {
		return nil, err
	}
	if len(bottles) == 0 && len(shared) == 0 {
		return nil, ctx.Err()
	}
	entries := m.entries(out)
	result := make([]Process, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		onC := strings.HasPrefix(entry.winPath, `C:\`) || strings.HasPrefix(entry.winPath, `c:\`)
		if m.rt.Wine != "" && onC {
			continue
		}
		owned, common := m.processDrives(entry.pid, bottles, shared)
		if p, ok := matchAny(entry, owned); ok {
			result = append(result, p)
			continue
		}
		// Ключа установки у общего бутыля здесь нет: какие каталоги
		// принадлежат играм, знает библиотека, и она же сверит путь. Наше
		// дело — перевести путь в native, чтобы ей было что сверять.
		//
		// Диск c: пропускается: за ним внутренности самого бутыля — Steam,
		// системные службы, explorer, — а игры в общем бутыле лежат
		// снаружи. Без этого каждый снимок приносил бы десяток чужих строк.
		if onC {
			continue
		}
		if native, ok := common.toNative(entry.winPath); ok {
			result = append(result, Process{
				PID: entry.pid, WinPath: entry.winPath, Path: native, CreatedAt: entry.createdAt,
			})
		}
	}
	relative, err := m.relativeGames(ctx, out, bottles, shared, wineImage)
	if err != nil {
		return nil, err
	}
	return append(result, relative...), nil
}

// sharedDrives отдаёт буквы общего бутыля. Отсутствие бутыля не ошибка: на
// машине без Steam общих игр просто нет.
func (m *Manager) sharedDrives() (driveMap, error) {
	if m.BottlesDir == "" {
		return nil, nil
	}
	driveTable, err := drives(filepath.Join(m.BottlesDir, SharedBottleName()))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return driveTable, err
}

func matchAny(entry psEntry, bottles []Bottle) (Process, bool) {
	for _, b := range bottles {
		if p, ok := match(entry, b); ok {
			return p, true
		}
	}
	return Process{}, false
}

func match(entry psEntry, b Bottle) (Process, bool) {
	native, err := b.ToNative(entry.winPath)
	if err != nil || !underKey(native, b.Key) {
		return Process{}, false
	}
	return Process{PID: entry.pid, WinPath: entry.winPath, Path: native, CreatedAt: entry.createdAt}, true
}

// defaultKillTimeout ограничивает Kill(b Bottle) error — сигнатуру без ctx,
// оставленную ради вызывающих вне пакета (internal/library, а после недавней
// правки и internal/wine/run.go), которым сигнатуру менять нельзя. Без этого
// таймаута подвисший wineserver (известный класс проблем wine) вешал вызов
// навсегда: горутина Wails-биндинга не возвращалась, и «Стоп» переставал
// работать для этой игры до перезапуска лаунчера.
const defaultKillTimeout = 10 * time.Second

// killReapGrace — сколько ждём cmd.Wait() уже после SIGKILL. Процесса к
// этому моменту нет, ждём только закрытия унаследованного пайпа, и ждать
// его дольше нечего: вызывающему всё равно вернётся ошибка таймаута.
const killReapGrace = 200 * time.Millisecond

func (m *Manager) serverEnv(b Bottle) ([]string, error) {
	if b.Shared {
		return nil, errors.New("wine: refusing to stop a shared bottle")
	}
	if m.rt.Wine == "" {
		return append(os.Environ(), "WINEPREFIX="+b.Path, "CX_BOTTLE="+b.Name), nil
	}
	if !filepath.IsAbs(b.Path) || filepath.Dir(b.Path) != m.BottlesDir || filepath.Base(b.Path) != b.Name ||
		strings.EqualFold(b.Name, SharedBottleName()) || filepath.Clean(b.Path) != b.Path {
		return nil, fmt.Errorf("wine: invalid private prefix %q", b.Path)
	}
	info, err := os.Lstat(b.Path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("wine: invalid prefix directory %q", b.Path)
	}
	return m.wineEnv(b), nil
}

// Kill валит бутыль целиком. Это безопасно ровно потому, что бутыль заведён
// под одну установку: чужого в нём нет.
//
// Сигнатура намеренно без ctx: её меняют вызывающие вне этого пакета
// (internal/library, run.go), а их трогать нельзя. Таймаут собран вручную, а
// не через context.WithTimeout(context.Background(), ...): последнее завело
// бы внутри пакета корневой контекст без родителя, а contextcheck справедливо
// считает это поводом требовать проброса ctx от вызывающих — которым, в
// отличие от KillContext, взять ctx неоткуда по своей сигнатуре.
func (m *Manager) Kill(b Bottle) error {
	timeout := m.killTimeout
	if timeout <= 0 {
		timeout = defaultKillTimeout
	}
	env, err := m.serverEnv(b)
	if err != nil {
		return err
	}
	//nolint:gosec // G204: путь до wineserver получен из Detect
	cmd := exec.Command(m.rt.WineServer, "-k")
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("остановка бутыля %s: %w", b.Name, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("остановка бутыля %s: %w: %s", b.Name, err, strings.TrimSpace(out.String()))
		}
		return nil
	case <-timer.C:
		if killErr := cmd.Process.Kill(); killErr != nil {
			return fmt.Errorf("остановка бутыля %s: не уложился в %s, и не удалось прибить wineserver: %w",
				b.Name, timeout, killErr)
		}
		// Дожидаемся Wait ограниченно, иначе таймаут выше не соблюдается.
		// Stdout/Stderr здесь — bytes.Buffer, то есть os/exec отдаёт процессу
		// пайп и копирует из него в отдельной горутине; Wait возвращается
		// только после того, как пайп закрыли все, кто его унаследовал.
		// Зависший wineserver — это ровно тот случай, когда у него есть живые
		// потомки: убитый родитель пайп не закрывает, и Wait ждёт их, а не
		// его. Горутина с Wait завершится сама, когда потомки уйдут; out в
		// этой ветке никто не читает, так что гонки за буфер нет.
		select {
		case <-done:
		case <-time.After(killReapGrace):
		}
		return fmt.Errorf("остановка бутыля %s: wineserver не уложился в %s", b.Name, timeout)
	}
}

// KillContext — как Kill, но с настоящей отменой: вызывающий с собственным
// ctx не обязан ждать таймаут по умолчанию.
func (m *Manager) KillContext(ctx context.Context, b Bottle) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	env, err := m.serverEnv(b)
	if err != nil {
		return err
	}
	//nolint:gosec // G204: путь до wineserver получен из Detect
	cmd := exec.CommandContext(ctx, m.rt.WineServer, "-k")
	cmd.Env = env
	cmd.WaitDelay = killReapGrace
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("остановка бутыля %s: %w", b.Name, ctxErr)
		}
		return fmt.Errorf("остановка бутыля %s: %w: %s", b.Name, err, strings.TrimSpace(string(out)))
	}
	return nil
}
