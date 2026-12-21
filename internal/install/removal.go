package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"typhon/internal/download"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/uierr"
)

type RemovalMethod string

const (
	RemovalFiles     RemovalMethod = "files"
	RemovalInstaller RemovalMethod = "installer"
	RemovalRecord    RemovalMethod = "record"
)

const (
	removingSuffix   = ".removing"
	msiCancelled     = 1602
	msiNotInstalled  = 1605
	msiRebootPending = 3010
)

var (
	errGameRunning        = uierr.New("install.game_running", "игра запущена, закройте её перед удалением")
	errGameBusy           = uierr.New("install.game_busy", "по этой игре идёт установка или обновление")
	errRemoveSeeding      = uierr.New("install.remove_seeding", "не удалось остановить раздачу перед удалением")
	errFilesLocked        = uierr.New("install.files_locked", "папка игры занята: закройте игру, окна Проводника с этой папкой и программы, которые её используют, и повторите")
	errUninstallCancelled = uierr.New("install.uninstall_cancelled", "удаление отменено в установщике")
	errUninstallFailed    = uierr.New("install.uninstall_failed", "деинсталлятор завершился с ошибкой")
	errNoUninstaller      = uierr.New("install.no_uninstaller", "деинсталлятор не найден")
	errBadCommand         = uierr.New("install.bad_command", "команда удаления записана неверно")
	errUnsafeRemoval      = uierr.New("install.unsafe_removal", "этот каталог нельзя удалять целиком")
	errNoLibraryAccess    = uierr.New("install.no_library_access", "библиотека недоступна")
	errNothingToRemove    = uierr.New("install.nothing_to_remove", "удалять с диска нечего")
	errGameMoving         = uierr.New("install.game_moving", "игра переносится на другой диск, удалить её можно после переноса")
	errFolderShared       = uierr.New("install.folder_shared", "в папке игры лежит другая игра библиотеки, её файлы удалились бы вместе с этой")
	errFolderChanged      = uierr.New("install.folder_changed", "папка игры изменилась, пока готовилось удаление, повторите удаление")
	// Part of the files is gone and the rest could not be deleted: the card
	// stays, and removing the game again or removing only its card settles it.
	errRemovedPartially = uierr.New("install.removed_partially", "the game was removed only in part, a file in its folder could not be deleted")
	errDriveMissing     = uierr.New("install.drive_missing", "the place the game folder lies in cannot be reached, its drive is not connected")
	// The uninstaller runs for every removal of its game, "remove from the
	// library" included, so this refusal cannot advise that.
	errFolderSharedUninstaller = uierr.New("install.folder_shared_uninstaller", "в папке игры лежит другая игра библиотеки, а деинсталлятор этой игры может удалить всю папку: сначала уберите другую игру из библиотеки")
)

type RemovalInfo struct {
	GameID           string        `json:"gameId"`
	Title            string        `json:"title"`
	InstallDir       string        `json:"installDir"`
	InstallType      string        `json:"installType"`
	Method           RemovalMethod `json:"method"`
	Owned            bool          `json:"owned"`
	UninstallUnknown bool          `json:"uninstallUnknown"`
	SizeBytes        int64         `json:"sizeBytes"`
	SizeUnknown      bool          `json:"sizeUnknown"`
	DirMissing       bool          `json:"dirMissing"`
	QuietUninstall   bool          `json:"quietUninstall"`
	Running          bool          `json:"running"`
	Busy             bool          `json:"busy"`
	DownloadID       string        `json:"downloadId"`
	DownloadPresent  bool          `json:"downloadPresent"`
	DownloadSeeding  bool          `json:"downloadSeeding"`
	DownloadBytes    int64         `json:"downloadBytes"`
	DownloadPath     string        `json:"downloadPath"`
	// SharedWith names the other games whose files lie in, around or at the
	// game folder; while it is not empty the files cannot be deleted and the
	// uninstaller cannot run.
	SharedWith []library.FolderNeighbour `json:"sharedWith"`
}

type RemoveOptions struct {
	DeleteFiles    bool `json:"deleteFiles"`
	DeleteDownload bool `json:"deleteDownload"`
	KeepInLibrary  bool `json:"keepInLibrary"`
}

type removalPlan struct {
	game        library.Game
	method      RemovalMethod
	uninstall   library.Uninstall
	spec        runSpec
	owned       bool
	installType string
	unknown     bool
}

func (s *Service) InspectRemoval(gameID string) (RemovalInfo, error) {
	plan, err := s.removalPlan(gameID)
	if err != nil {
		return RemovalInfo{}, err
	}
	missing, err := dirMissing(plan.game.InstallDir)
	if err != nil {
		return RemovalInfo{}, err
	}
	if missing && unreachable(plan.game.InstallDir) != nil {
		// Offering to drop only the card would leave the files on the drive
		// without a word; the removal with files says why it cannot run.
		missing = false
	}
	info := RemovalInfo{
		GameID:           plan.game.ID,
		Title:            plan.game.Title,
		InstallDir:       plan.game.InstallDir,
		InstallType:      plan.installType,
		Method:           plan.method,
		Owned:            plan.owned,
		UninstallUnknown: plan.unknown,
		SizeBytes:        plan.game.SizeBytes,
		SizeUnknown:      plan.game.SizeUnknown,
		DirMissing:       missing,
		QuietUninstall:   plan.method == RemovalInstaller && plan.spec.Background,
		Running:          s.library.IsRunning(gameID),
		Busy:             s.gameBusy(plan.game),
		DownloadID:       plan.game.SourceDownloadID,
	}
	if info.SharedWith, err = s.library.FolderNeighbours(gameID); err != nil {
		return RemovalInfo{}, err
	}
	d, present, err := s.downloadOf(plan.game.SourceDownloadID)
	if err != nil {
		return RemovalInfo{}, err
	}
	if present {
		info.DownloadPresent = true
		info.DownloadSeeding = d.Seeding
		info.DownloadBytes = d.Downloaded
		info.DownloadPath = downloadRoot(d)
		if info.DownloadPath == "" {
			info.DownloadPath = d.Destination
		}
	}
	return info, nil
}

func (s *Service) RemoveGame(gameID string, opts RemoveOptions) error {
	plan, err := s.removalPlan(gameID)
	if err != nil {
		return err
	}
	game := plan.game
	if opts.DeleteFiles && !plan.owned {
		return fmt.Errorf("%w: %s", errUnsafeRemoval, game.InstallDir)
	}
	if s.library.IsRunning(gameID) {
		return errGameRunning
	}
	if s.gameBusy(game) {
		return errGameBusy
	}
	d, present, err := s.downloadOf(game.SourceDownloadID)
	if err != nil {
		return err
	}
	seedsFromGame := present && d.Seeding && sharesPath(downloadRoot(d), game.InstallDir)

	deleteFiles := opts.DeleteFiles && plan.owned && plan.game.InstallDir != ""
	if opts.KeepInLibrary && !deleteFiles && plan.method != RemovalInstaller {
		return errNothingToRemove
	}
	var volume removalVolume
	if deleteFiles {
		if err := removableDir(game.InstallDir); err != nil {
			return err
		}
		volume, err = removalVolumeAt(game.InstallDir)
		if err != nil {
			return err
		}
		if err := unreachable(game.InstallDir); err != nil {
			return err
		}
		if err := s.removals.ready(); err != nil {
			return err
		}
		s.sweepLateRemovals()
		if err := s.checkHoldsOtherImage(game.InstallDir, game.ID); err != nil {
			return err
		}
		if game.Emulation != nil {
			if err := s.checkImageFolder(game); err != nil {
				return err
			}
		}
	}
	actsOn := ""
	if deleteFiles || plan.method == RemovalInstaller {
		actsOn = game.InstallDir
	}
	release, err := s.reserveRemoval(gameID, actsOn, plan.method == RemovalInstaller)
	if err != nil {
		return err
	}
	defer release()
	if seedsFromGame && (deleteFiles || plan.method == RemovalInstaller) {
		if err := s.downloads.StopSeeding(game.SourceDownloadID); err != nil {
			return fmt.Errorf("%w: %w", errRemoveSeeding, err)
		}
	}

	if plan.method == RemovalInstaller {
		base, err := s.baseContext()
		if err != nil {
			return err
		}
		if err := s.uninstallOnce(base, plan); err != nil {
			return err
		}
	}
	staged := ""
	if deleteFiles {
		staged, err = s.deleteGameFolder(volume, removalEntry{GameID: gameID, InstallDir: game.InstallDir, KeepInLibrary: opts.KeepInLibrary})
		if err != nil {
			return err
		}
		// Окружение запуска живёт вместе с файлами: пережившее их бутыль —
		// мусор, про который пользователь никогда не узнает. Но провал сноса
		// не отменяет удаления игры, поэтому предупреждение, а не ошибка.
		if game.Emulation == nil {
			if err := s.releaseRuntime(game.InstallDir); err != nil {
				slog.Warn("release game runtime", "id", gameID, "installDir", game.InstallDir, "error", err)
			}
		}
	}

	// forgetInstallations хранит только внутреннюю бухгалтерию сервиса
	// (историю записей Installation), а не источник правды о самой игре —
	// им остаётся library. Если файлы уже стёрты (deleteFiles=true), это
	// точка невозврата: RemoveAll не откатить, и падение здесь не должно
	// оставить запись библиотеки указывающей на удалённый каталог. Поэтому
	// ошибку откладываем и всё равно доводим library.RemoveGame/MarkUninstalled
	// до конца, а возвращаем её вызывающему уже после них — тот узнает о
	// сбое, но библиотека не разойдётся с диском. Пока точка невозврата не
	// пройдена (файлы не трогали), поведение прежнее: ошибка возвращается
	// сразу, до всякой мутации библиотеки, и пользователь может просто
	// повторить попытку.
	forgetErr := s.forgetInstallations(gameID)
	if source := game.SourceDownloadID; source != "" {
		forgetErr = errors.Join(forgetErr, s.cancelWaiting(func(item *Installation) bool { return item.DownloadID == source }))
	}
	if forgetErr != nil && !deleteFiles {
		return forgetErr
	}
	if opts.KeepInLibrary {
		if err := s.library.MarkUninstalled(gameID); err != nil {
			return errors.Join(forgetErr, err)
		}
	} else if err := s.library.RemoveGame(gameID); err != nil {
		return errors.Join(forgetErr, err)
	}
	if plan.method == RemovalInstaller {
		if err := s.removals.forgetUninstalled(game.InstallDir); err != nil {
			slog.Warn("forget the uninstaller's run of a finished removal", "id", gameID, "installDir", game.InstallDir, "error", err)
		}
	}
	if forgetErr != nil {
		return removedWithLeftovers(fmt.Errorf("forget the game's installs: %w", forgetErr))
	}
	if staged != "" {
		// Both halves are done; an entry left behind only makes the next
		// start check a folder that is gone and a card that is settled.
		if err := s.removals.drop(staged); err != nil {
			slog.Warn("forget finished removal", "path", staged, "error", err)
		}
	}
	slog.Info("game removed", "id", gameID, "title", game.Title, "method", plan.method,
		"files", deleteFiles, "kept", opts.KeepInLibrary)

	if opts.DeleteDownload && present {
		if err := s.downloads.DeleteData(game.SourceDownloadID); err != nil {
			return removedWithLeftovers(fmt.Errorf("delete download %s: %w", game.SourceDownloadID, err))
		}
	}
	return nil
}

// removedWithLeftovers is a failure after the card left the library (or was
// marked uninstalled): the removal stands, only part of its data stays behind.
// The cause, with any code of its own, stays behind the wrap.
func removedWithLeftovers(cause error) error {
	return uierr.Wrap("install.removed_with_leftovers", cause)
}

// reserveRemoval takes the library's hold on the game for the whole removal:
// the check that no other card shares the folder the removal acts on (dir, by
// deleting it or by running the uninstaller in it) and no move or launch has
// the game, and the barring of launches, moves, other removals, rebinding the
// card and new cards in dir, are one step inside the library. gameBusy is not
// part of it: it asks this service's installs and the update service before
// the hold, so an install or update that starts after that answer is not
// excluded by the hold.
func (s *Service) reserveRemoval(gameID, dir string, uninstaller bool) (func(), error) {
	release, err := s.library.BeginRemoval(gameID, dir)
	switch {
	case err == nil:
		s.mu.Lock()
		s.removing++
		s.mu.Unlock()
		var once sync.Once
		return func() {
			once.Do(func() {
				s.mu.Lock()
				s.removing--
				s.mu.Unlock()
				release()
			})
		}, nil
	case errors.Is(err, library.ErrFolderChanged):
		return nil, fmt.Errorf("%w: %w", errFolderChanged, err)
	case errors.Is(err, library.ErrGameRelocating), errors.Is(err, library.ErrGameMoving):
		return nil, fmt.Errorf("%w: %w", errGameMoving, err)
	case errors.Is(err, library.ErrFolderShared) && uninstaller:
		return nil, fmt.Errorf("%w: %w", errFolderSharedUninstaller, err)
	case errors.Is(err, library.ErrFolderShared):
		return nil, fmt.Errorf("%w: %w", errFolderShared, err)
	case errors.Is(err, library.ErrRelocateGameRunning):
		return nil, errGameRunning
	case errors.Is(err, library.ErrGameUpdating):
		return nil, fmt.Errorf("%w: %w", errGameBusy, err)
	default:
		return nil, err
	}
}

func (s *Service) removalPlan(gameID string) (removalPlan, error) {
	if s.library == nil {
		return removalPlan{}, errNoLibraryAccess
	}
	game, err := s.library.Find(gameID)
	if err != nil {
		return removalPlan{}, err
	}
	// The folder of an image is the user's: nothing in it, a marker of another
	// game included, may authorize deleting files or running an uninstaller. The
	// exception is a folder the launcher made for the image itself.
	if game.Emulation != nil {
		if ownedImage(game) {
			return removalPlan{game: game, method: RemovalFiles, owned: true, installType: game.InstallType}, nil
		}
		return removalPlan{game: game, method: RemovalRecord}, nil
	}
	plan := removalPlan{
		game:        game,
		uninstall:   game.Uninstall,
		owned:       game.Owned,
		installType: game.InstallType,
		unknown:     game.UninstallUnknown,
	}
	// Записи, сделанные до появления этих полей, и записи, восстановленные
	// сканированием: метка в каталоге доказывает, что установку делали мы.
	if plan.installType == "" && !plan.owned && game.InstallDir != "" {
		marker, err := library.ReadMarker(game.InstallDir)
		switch {
		case err == nil:
			// Untyped markers can also have been written by relocation of a
			// manually added folder; they do not authorize recursive deletion.
			plan.owned = marker.Owned && marker.InstallType != ""
			plan.installType = marker.InstallType
			if plan.uninstall.Empty() {
				plan.uninstall = marker.Uninstall
			}
		case !errors.Is(err, fs.ErrNotExist):
			return removalPlan{}, err
		}
	}
	if !plan.uninstall.Empty() {
		spec, ok, err := usableUninstallSpec(plan.uninstall)
		if err != nil {
			return removalPlan{}, err
		}
		if ok {
			plan.spec = spec
			plan.method = RemovalInstaller
		}
	}
	switch {
	case plan.method != "":
	case plan.owned && game.InstallDir != "":
		plan.method = RemovalFiles
	default:
		plan.method = RemovalRecord
	}
	return plan, nil
}

// usableUninstallSpec отделяет «деинсталлятора нет» от «деинсталлятор прочитать
// не удалось». Первое — обычное состояние: игру могли удалить мимо лаунчера, и
// тогда запись обязана удаляться как файлы или как запись, иначе она застрянет
// в библиотеке навсегда. Второе — ошибка, и она доходит до вызывающего.
func usableUninstallSpec(u library.Uninstall) (runSpec, bool, error) {
	spec, err := uninstallSpec(u)
	switch {
	case err == nil:
		spec.Outlive = true
		return spec, true, nil
	case errors.Is(err, errNoUninstaller), errors.Is(err, errBadCommand),
		errors.Is(err, errNoExecutable), errors.Is(err, fs.ErrNotExist):
		return runSpec{}, false, nil
	default:
		return runSpec{}, false, err
	}
}

func (s *Service) gameBusy(game library.Game) bool {
	s.mu.Lock()
	for _, item := range s.items {
		if !active(item.Status) {
			continue
		}
		// Установку, ждущую выбора по загрузке самой игры, RemoveGame отменит
		// сам: отказывать в удалении из-за неё — тот самый вечный тупик.
		if item.Status == StatusWaitingForUser && game.SourceDownloadID != "" && item.DownloadID == game.SourceDownloadID {
			continue
		}
		if item.GameID == game.ID || sharesFootprint(game, item.Destination) {
			s.mu.Unlock()
			return true
		}
	}
	busy := s.busy
	s.mu.Unlock()
	if busy == nil {
		return false
	}
	return busy(game.ID)
}

func (s *Service) downloadOf(id string) (download.Download, bool, error) {
	if id == "" || s.downloads == nil {
		return download.Download{}, false, nil
	}
	d, err := s.downloads.Get(id)
	if errors.Is(err, download.ErrNotFound) {
		return download.Download{}, false, nil
	}
	if err != nil {
		return download.Download{}, false, err
	}
	return d, true, nil
}

// forgetInstallations drops the finished installation records of a game. The
// events go out after the lock is released: a listener may call back in.
func (s *Service) forgetInstallations(gameID string) error {
	s.mu.Lock()
	kept := make([]*Installation, 0, len(s.items))
	dropped := make([]string, 0, 2)
	for _, item := range s.items {
		if item.GameID == gameID && !active(item.Status) {
			dropped = append(dropped, item.ID)
			continue
		}
		kept = append(kept, item)
	}
	if len(dropped) == 0 {
		s.mu.Unlock()
		return nil
	}
	previous := s.items
	s.items = kept
	if err := s.persistNowLocked(); err != nil {
		s.items = previous
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	for _, id := range dropped {
		platform.Emit(EventRemoved, RemovedEvent{ID: id})
	}
	return nil
}

// removeInstallDir deletes a folder no card depends on: once the files are
// gone, nothing of the removal is left to finish.
func (s *Service) removeInstallDir(dir string) error {
	staged, err := s.deleteStaged(removalEntry{InstallDir: dir})
	if err != nil || staged == "" {
		return err
	}
	return s.removals.drop(staged)
}

// deleteStaged deletes entry.InstallDir and returns the staged path whose
// journal entry stays until the caller has updated the library too: a process
// killed in between is finished by the startup sweep, both halves of it.
func (s *Service) deleteStaged(entry removalEntry) (string, error) {
	staged, err := s.stageForRemoval(entry)
	if err != nil {
		return "", err
	}
	if staged == "" {
		return "", nil
	}
	if err := os.RemoveAll(staged); err != nil {
		return "", fmt.Errorf("удалить %s: %w", entry.InstallDir, err)
	}
	return staged, nil
}

// deleteGameFolder deletes the folder a card names, as deleteStaged does. A
// file it cannot delete (held by another program, or its permissions refuse
// it) stops the removal with part of the files gone: the rest goes back under
// the card's folder and the journal forgets it, so the card does not name a
// folder that is gone and removing the game again starts over. When the rest
// cannot go back, the journal keeps it and the next start finishes the files
// and the card both. Either way the files are no longer whole, which is what
// the player is told. RemoveGame saw the folder or its location in place
// before it got here, so a folder missing now went in this removal: an
// uninstaller may take the emptied folder around it along, and only a volume
// that is gone (the drive unplugged meanwhile) keeps the card.
func (s *Service) deleteGameFolder(volume removalVolume, entry removalEntry) (string, error) {
	// An uninstaller can outlive the drive. Do not stage a folder on another volume.
	if err := volume.check(entry.InstallDir); err != nil {
		return "", err
	}
	staged, err := s.stageForRemoval(entry)
	if err != nil {
		return "", err
	}
	if staged == "" {
		return "", volume.check(entry.InstallDir)
	}
	removeErr := os.RemoveAll(staged)
	if removeErr == nil {
		// RemoveAll also succeeds on a missing path. Keep the journal if the drive disappeared.
		return staged, volume.check(entry.InstallDir)
	}
	failed := fmt.Errorf("%w: delete %s: %w", errRemovedPartially, entry.InstallDir, removeErr)
	if err := os.Rename(staged, entry.InstallDir); err != nil {
		return "", errors.Join(failed, fmt.Errorf("put back %s: %w", entry.InstallDir, err))
	}
	if err := s.removals.drop(staged); err != nil {
		// The entry left names a folder that is gone; the next start's sweep
		// finds the card's folder in place and leaves the card alone.
		return "", errors.Join(failed, err)
	}
	return "", failed
}

// stageForRemoval переименовывает каталог перед удалением: переименование либо
// проходит целиком, либо не трогает ничего, поэтому занятый каталог виден сразу,
// а не после того, как половина файлов уже удалена.
func (s *Service) stageForRemoval(entry removalEntry) (string, error) {
	dir := entry.InstallDir
	missing, err := dirMissing(dir)
	if err != nil {
		return "", err
	}
	if missing {
		return "", nil
	}
	staged, err := s.removals.claim(entry)
	if err != nil {
		return "", err
	}
	s.sweepLateRemovals()
	if err := os.Rename(dir, staged); err != nil {
		locked := fmt.Errorf("%w: %w", errFilesLocked, err)
		if dropErr := s.removals.drop(staged); dropErr != nil {
			return "", errors.Join(locked, dropErr)
		}
		return "", locked
	}
	return staged, nil
}

// freeRemovalPath picks the first staged name for dir that is neither on disk
// nor taken.
func freeRemovalPath(dir string, taken func(string) bool) (string, error) {
	base := dir + removingSuffix
	for attempt := 0; attempt < maxSuffixAttempt; attempt++ {
		candidate := base
		if attempt > 0 {
			candidate = fmt.Sprintf("%s-%d", base, attempt)
		}
		if taken(candidate) {
			continue
		}
		missing, err := dirMissing(candidate)
		if err != nil {
			return "", err
		}
		if missing {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: %s", errFilesLocked, base)
}

// removalStagingName принимает только имена, которые выдаёт freeRemovalPath:
// `<dir>.removing` и `<dir>.removing-N`. Журнал лежит в пользовательском
// каталоге, поэтому подстроки в середине имени права на удаление не дают.
var removalStagingName = regexp.MustCompile(`\.removing(-\d+)?$`)

// IsRemovalFolder reserves the staging names for discovery. Deletion still
// requires the exact name, trusted location and journal entry.
func IsRemovalFolder(name string) bool {
	return removalStagingName.MatchString(strings.ToLower(name))
}

// sweepRemovals доводит до конца удаления, прерванные выключением, — и файлы,
// и запись библиотеки. Каждая запись проверяется так же, как путь перед
// stageForRemoval: абсолютный, не корень, не symlink, настоящий каталог с
// суффиксом staging. Запись, не прошедшая проверку, остаётся в журнале и
// попадает в лог, но не удаляется; запись, у которой не удалась половина в
// библиотеке, тоже остаётся до следующего запуска. Карточку решает только
// самая поздняя запись игры, по которой проход может действовать: более ранняя
// лишь удаляет свою папку и уходит из журнала, иначе прежний выбор игрока
// перекрыл бы новый; отвергнутая запись не решает ничего и ничего не
// перекрывает. Отмена ctx здесь не прерывает проход: журнал делает удаление
// идемпотентным, а ServiceShutdown ждёт завершения этой горутины
// (TestSweepRemovalsFinishesPending).
func (s *Service) sweepRemovals(entries []removalEntry) {
	for _, entry := range entries {
		if entry.note() {
			continue
		}
		path := entry.Path
		if err := sweepable(path); err != nil {
			slog.Error("refuse pending removal", "path", path, "error", err)
			continue
		}
		if err := locationPresent(path); err != nil {
			slog.Warn("keep pending removal, its location is not reachable", "path", path, "game", entry.GameID, "error", err)
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			slog.Warn("remove pending", "path", path, "error", err)
			continue
		}
		older, err := s.supersededBySweepable(entry)
		if err != nil {
			slog.Warn("compare pending removals of a game", "path", path, "game", entry.GameID, "error", err)
			continue
		}
		if older {
			slog.Info("pending removal superseded by a later one of the game", "path", path, "game", entry.GameID)
		} else if err := s.finishRemoval(entry); err != nil {
			slog.Warn("finish pending removal in the library", "path", path, "game", entry.GameID, "error", err)
			continue
		} else if err := s.removals.forgetUninstalled(entry.InstallDir); err != nil {
			slog.Warn("forget the uninstaller's run of a finished removal", "path", path, "game", entry.GameID, "error", err)
		}
		if err := s.removals.drop(path); err != nil {
			slog.Warn("forget pending removal", "path", path, "error", err)
			continue
		}
		slog.Info("pending removal finished", "path", path, "game", entry.GameID)
	}
}

// locationPresent says whether the folder a staged path lies in is there. A
// staged folder that is missing reads as deleted only then: on a drive that
// is unplugged, or a library folder that cannot be reached, the files and the
// card wait for a start that can see them.
func locationPresent(path string) error {
	parent := filepath.Dir(filepath.Clean(path))
	info, err := os.Stat(parent)
	if err != nil {
		return fmt.Errorf("stat %s: %w", parent, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", parent)
	}
	return nil
}

// sweepable says whether the sweep may act on a journaled path: only a name
// freeRemovalPath gives, and a real folder or nothing at all.
func sweepable(path string) error {
	if !removalStagingName.MatchString(filepath.Base(path)) {
		return fmt.Errorf("%w: not a removal staging name: %s", errUnsafeRemoval, path)
	}
	return removableDir(path)
}

// supersededBySweepable says whether a later entry of the same game is one the
// sweep may act on: only such an entry says what the player wants for the card
// now. The disk is looked at outside the journal's lock.
func (s *Service) supersededBySweepable(entry removalEntry) (bool, error) {
	later, err := s.removals.later(entry)
	if err != nil {
		return false, err
	}
	for _, next := range later {
		if sweepable(next.Path) == nil {
			return true, nil
		}
	}
	return false, nil
}

// sweepLateRemovals runs the startup sweep's work once the journal it could
// not read becomes readable later in the run: in the background, tracked by
// s.wg so ServiceShutdown waits for it, and not at all once the service is
// closing (the next start sweeps instead).
func (s *Service) sweepLateRemovals() {
	entries, ok := s.removals.takeLate()
	if !ok || len(entries) == 0 {
		return
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		slog.Info("skip pending removals, service is closing", "count", len(entries))
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	slog.Info("removal journal readable again, finishing pending removals", "count", len(entries))
	go func() {
		defer s.wg.Done()
		s.sweepRemovals(entries)
	}()
}

// finishRemoval does what a killed removal did not get to after its files: the
// installation records and the card as the player asked. Both are touched only
// while the card still names the removed folder and that folder is gone, so a
// game installed again since then keeps its card and its records; a card that
// left the library leaves records nobody owns. A bare path of an older journal
// names no game and leaves the card as it is.
func (s *Service) finishRemoval(entry removalEntry) error {
	if entry.GameID == "" || s.library == nil {
		return nil
	}
	game, err := s.library.Find(entry.GameID)
	if library.IsGameNotFound(err) {
		return s.forgetInstallations(entry.GameID)
	}
	if err != nil {
		return err
	}
	if !samePath(game.InstallDir, entry.InstallDir) {
		return nil
	}
	// The check and the act run under the game's removal reservation: until the
	// card is settled no install or scan rebinds it and it neither starts nor
	// moves. No folder is held: nothing is deleted here, and other cards in the
	// folder do not change what this card should say.
	release, err := s.library.BeginRemoval(entry.GameID, "")
	if library.IsGameNotFound(err) {
		return s.forgetInstallations(entry.GameID)
	}
	if err != nil {
		return err
	}
	defer release()
	game, err = s.library.Find(entry.GameID)
	if library.IsGameNotFound(err) {
		return s.forgetInstallations(entry.GameID)
	}
	if err != nil {
		return err
	}
	if !samePath(game.InstallDir, entry.InstallDir) {
		return nil
	}
	gone, err := dirMissing(entry.InstallDir)
	if err != nil || !gone {
		return err
	}
	if err := s.forgetInstallations(entry.GameID); err != nil {
		return err
	}
	if game.Uninstalled {
		return nil
	}
	if entry.KeepInLibrary {
		return s.library.MarkUninstalled(entry.GameID)
	}
	return s.library.RemoveGame(entry.GameID)
}

// unreachable refuses a missing dir whose location is missing too: on a drive
// that is unplugged, or a library folder that cannot be reached, the files may
// still be there, so the folder does not read as deleted. It is the test the
// startup sweep applies to a pending removal, on the same parent folder.
func unreachable(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	missing, err := dirMissing(dir)
	if err != nil || !missing {
		return err
	}
	if err := locationPresent(dir); err != nil {
		return fmt.Errorf("%w: %w", errDriveMissing, err)
	}
	return nil
}

func (v removalVolume) check(dir string) error {
	now, err := removalVolumeAt(dir)
	if err != nil {
		return err
	}
	if now != v {
		return fmt.Errorf("%w: volume changed under %s", errDriveMissing, dir)
	}
	return nil
}

func dirMissing(path string) (bool, error) {
	if strings.TrimSpace(path) == "" {
		return true, nil
	}
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat %s: %w", path, err)
	}
	return false, nil
}

// removableDir не пускает удаление в корень тома и в каталог, до которого мы
// добрались по ссылке: RemoveAll по junction уносит содержимое цели.
func removableDir(dir string) error {
	clean := filepath.Clean(dir)
	if clean == "" || clean == "." {
		return errEmptyDestination
	}
	if !filepath.IsAbs(clean) {
		return fmt.Errorf("%w: %s", errUnsafeRemoval, dir)
	}
	parent := filepath.Dir(clean)
	if parent == clean || filepath.Dir(parent) == parent && filepath.Base(parent) == "" {
		return fmt.Errorf("%w: %s", errUnsafeRemoval, dir)
	}
	info, err := os.Lstat(clean)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat %s: %w", clean, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: %s", errUnsafeRemoval, dir)
	}
	return nil
}

// downloadRoot is the folder a download occupies. A flat or in-place download
// has no folder of its own and writes into its destination, which is what a
// seeding guard has to compare against the game folder.
func downloadRoot(d download.Download) string {
	if root, ok := d.DataRoot(); ok {
		return root
	}
	if (d.Flat || d.InPlace) && d.Destination != "" {
		return d.Destination
	}
	return ""
}

func sharesPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return samePath(a, b) || inside(a, b) || inside(b, a)
}

// uninstallOnce runs the game's uninstaller unless an earlier try of this
// removal already did: an Inno uninstaller deletes its own uninstall data, so
// a second run fails or asks, and a removal that failed after the uninstaller
// (the folder locked, the library not saved) could never be finished. The note
// is kept in the removal journal, so a restart between the tries keeps it too.
func (s *Service) uninstallOnce(ctx context.Context, plan removalPlan) error {
	dir := plan.game.InstallDir
	if dir != "" {
		ran, err := s.removals.uninstallerRan(dir, plan.uninstall)
		if err != nil {
			return err
		}
		if ran {
			slog.Info("uninstaller already ran for this removal, not running it again", "game", plan.game.ID, "installDir", dir)
			return nil
		}
	}
	if err := s.runUninstaller(ctx, plan); err != nil {
		return err
	}
	if dir == "" {
		return nil
	}
	if err := s.removals.noteUninstalled(removalEntry{GameID: plan.game.ID, InstallDir: dir}, plan.uninstall); err != nil {
		// The removal goes on: the note matters only if a later step fails.
		slog.Warn("note the uninstaller's run", "game", plan.game.ID, "installDir", dir, "error", err)
	}
	return nil
}

func (s *Service) runUninstaller(ctx context.Context, plan removalPlan) error {
	spec := plan.spec
	if spec.Path == "" {
		return errNoUninstaller
	}
	slog.Info("uninstaller started", "game", plan.game.ID, "path", spec.Path, "quiet", spec.Background)
	code, err := s.runner.run(ctx, spec)
	if err != nil {
		return err
	}
	switch code {
	case 0, msiRebootPending, msiNotInstalled:
		return nil
	case msiCancelled:
		return errUninstallCancelled
	default:
		slog.Error("uninstaller exit code", "game", plan.game.ID, "path", spec.Path, "code", code)
		return fmt.Errorf("%w: %d", errUninstallFailed, code)
	}
}

// uninstallSpec собирает запуск деинсталлятора так, чтобы он не задавал
// вопросов. Ключи по определённому движку идут раньше строки QuietUninstallString:
// вендор пишет туда в лучшем случае /SILENT, который всё равно рисует окно, и
// никогда не пишет _?=, без которого удаление уходит в фон и его код возврата
// перестаёт что-либо значить.
func uninstallSpec(u library.Uninstall) (runSpec, error) {
	if u.ProductCode != "" {
		path, err := systemExecutable("msiexec.exe")
		if err != nil {
			return runSpec{}, err
		}
		args := []string{"/x", u.ProductCode, "/qn", "/norestart"}
		return runSpec{Path: path, Args: args, Background: true}, nil
	}
	spec, err := commandSpec(u.Command)
	if err != nil {
		if u.QuietCommand == "" {
			return runSpec{}, err
		}
		return quietCommandSpec(u.QuietCommand)
	}
	engine, err := DetectEngine(spec.Path)
	if err != nil {
		return runSpec{}, err
	}
	if quiet, ok := quietUninstallArgs(engine, filepath.Dir(spec.Path)); ok {
		spec.Args = append(spec.Args, quiet...)
		spec.Background = true
		return spec, nil
	}
	if u.QuietCommand != "" {
		return quietCommandSpec(u.QuietCommand)
	}
	return spec, nil
}

func quietCommandSpec(command string) (runSpec, error) {
	spec, err := commandSpec(command)
	if err != nil {
		return runSpec{}, err
	}
	spec.Background = true
	return spec, nil
}

// quietUninstallArgs: _?= обязан идти последним и удерживает деинсталлятор от
// перезапуска копией из %TEMP% — без него процесс возвращает управление сразу,
// его код возврата ничего не значит, а каталог удаляется из-под работающего
// удаления. Ценой остаётся сам unins000.exe, который снимет уборка остатков.
func quietUninstallArgs(engine Engine, dir string) ([]string, bool) {
	var args []string
	switch engine {
	case EngineInno:
		args = []string{"/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"}
	case EngineNsis:
		args = []string{"/S"}
	default:
		return nil, false
	}
	if dir != "" {
		args = append(args, "_?="+filepath.Clean(dir))
	}
	return args, true
}

func commandSpec(command string) (runSpec, error) {
	path, args, err := splitCommand(command)
	if err != nil {
		return runSpec{}, err
	}
	resolved, err := resolveExecutable(path)
	if err != nil {
		return runSpec{}, err
	}
	return runSpec{Path: resolved, Args: args, Dir: filepath.Dir(resolved)}, nil
}

func splitCommand(command string) (string, []string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", nil, errNoUninstaller
	}
	if strings.HasPrefix(command, `"`) {
		end := strings.Index(command[1:], `"`)
		if end < 0 {
			return "", nil, errBadCommand
		}
		return command[1 : end+1], splitArgs(command[end+2:]), nil
	}
	if idx := strings.Index(strings.ToLower(command), ".exe"); idx >= 0 {
		end := idx + len(".exe")
		return command[:end], splitArgs(command[end:]), nil
	}
	fields := splitArgs(command)
	if len(fields) == 0 {
		return "", nil, errBadCommand
	}
	return fields[0], fields[1:], nil
}

func splitArgs(tail string) []string {
	out := make([]string, 0, 4)
	current := strings.Builder{}
	quoted := false
	for _, r := range tail {
		switch {
		case r == '"':
			quoted = !quoted
		case r == ' ' && !quoted:
			if current.Len() > 0 {
				out = append(out, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		out = append(out, current.String())
	}
	return out
}
