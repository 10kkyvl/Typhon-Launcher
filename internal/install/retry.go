package install

import (
	"fmt"
	"log/slog"
	"path/filepath"

	"typhon/internal/library"
	"typhon/internal/platform"
)

func (s *Service) Retry(id string) error {
	return s.retry(id, false)
}

// RetryInteractive повторяет упавшую установку внешним установщиком без ключей
// тишины: пользователь проходит мастер сам. Выбор запоминается в записи, и
// обычный Retry или перезапуск лаунчера его не сбрасывают.
func (s *Service) RetryInteractive(id string) error {
	return s.retry(id, true)
}

func canRetry(item *Installation, interactive bool) bool {
	return retryable(item.Status) && (!interactive || (external(item.Type) && item.Status != StatusCancelled))
}

func (s *Service) retry(id string, forceInteractive bool) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if !canRetry(item, forceInteractive) || s.jobs[id] != nil {
		s.mu.Unlock()
		return errUnavailable
	}
	if err := s.startBlockedLocked(item, item.DownloadID); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.usedByOtherLocked(item) != nil {
		s.mu.Unlock()
		return errBusy
	}
	interactive := item.Interactive || forceInteractive
	base, err := s.baseLocked()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	// Проверка и решение — под одним и тем же захватом (инвариант 17): статус
	// мог стать retryable по устаревшему прочтению (воркер, о котором
	// ServiceStartup не успел узнать, ещё пишет по тем же детерминированным
	// путям state/spec/cancel), и вызвать retry поверх него — поднять второго
	// воркера на то же место.
	switch s.workerLiveness(id) {
	case workerAlive:
		s.mu.Unlock()
		return errInstallerStillRunning
	case workerUnknown:
		s.mu.Unlock()
		return errWorkerStateUnknown
	}
	if s.moveBlocksLocked(item) {
		s.mu.Unlock()
		return library.ErrGameMoving
	}
	if crashFinalizable(snapshotOf(item)) {
		// Тот же случай, что и в ServiceStartup (finding 4): .partial уже
		// нет, Destination заполнен — файлы на месте, не хватает только
		// регистрации. Запускать распаковку заново означало бы упасть на
		// platform.ErrDestExists поверх уже установленной игры.
		next := *item
		next.Status = StatusVerifying
		next.Error = ""
		if err := s.replaceAndPersistLocked(item, next); err != nil {
			s.mu.Unlock()
			return err
		}
		snap := snapshotOf(item)
		s.mu.Unlock()
		s.spawnFinalize(base, id)
		slog.Info("install retried, finalizing already-committed install", "id", id, "name", snap.Name)
		platform.Emit(EventUpdated, snap)
		return nil
	}
	downloadID := item.DownloadID
	kind := item.Type
	installer := item.InstallerPath
	manual := item.ManualInstaller
	destination := item.Destination
	title := item.Name
	storedMode := item.Mode
	console := item.Platform
	refused := snapshotOf(item)
	s.mu.Unlock()

	// The new download may have a different root. Check the original
	// move before replacing its only record with the retry's source.
	if partial := partialPath(&refused); partial != "" && storedMode == ModeMove {
		missing, err := dirMissing(partial)
		if err != nil {
			return err
		}
		if !missing {
			if ok, _, reason := s.PartialVerdict(partial); !ok {
				return fmt.Errorf("%w: %s", errPartialRefused, reason)
			}
		}
	}
	if err := s.checkImageInstall(refused.Origin, console); err != nil {
		return err
	}
	d, err := s.completedDownload(downloadID)
	if err != nil {
		return err
	}
	source, err := sourceDir(d)
	if err != nil {
		return err
	}
	plan, err := inspectSource(base, source, console)
	if err != nil {
		return err
	}
	mode := storedMode
	switch {
	case takesSource(kind, plan.ArchivePath):
		mode, err = resolveMode(storedMode, d, plan.ContentRoot)
		if err != nil {
			return err
		}
	case kind == TypeImage:
		mode = ""
	}
	placeImage := kind == TypeImage && destination == ""
	if placeImage {
		destination, err = s.placeRefusedImage(refused, plan, mode)
		if err != nil {
			return err
		}
	}

	// Установщик, выбранный пользователем вручную, переживает повтор вместе со
	// своим движком; автоматический выбор берётся из свежего плана, иначе запись
	// прошлой версии лаунчера навсегда останется с неверным файлом.
	engine := plan.Engine
	extras := plan.ExtraInstallers
	if external(kind) && manual && installer != "" && !samePath(installer, plan.InstallerPath) {
		engine, err = DetectEngine(installer)
		if err != nil {
			return err
		}
		extras = nil
	} else if external(kind) {
		installer = plan.InstallerPath
	}
	if external(kind) && installer == "" {
		return errNoExecutable
	}
	silent := supportsSilent(engine) && !interactive
	if external(kind) && silent && destination == "" {
		destination, err = s.proposeDestinationFor(s.config(), title)
		if err != nil {
			return err
		}
		if destination == "" {
			return errNoDestination
		}
	}

	// Первая проверка шла до разбора загрузки, и за это время запись мог занять
	// другой вызов: статус перечитывается и меняется под одним захватом
	// (инвариант 17), иначе каждый из параллельных повторов запустит установщик.
	s.mu.Lock()
	item = s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if !canRetry(item, forceInteractive) || s.jobs[id] != nil {
		s.mu.Unlock()
		return errUnavailable
	}
	if s.usedByOtherLocked(item) != nil {
		s.mu.Unlock()
		return errBusy
	}
	if err := s.startBlockedLocked(&Installation{Destination: destination}, downloadID); err != nil {
		s.mu.Unlock()
		return err
	}
	switch s.workerLiveness(id) {
	case workerAlive:
		s.mu.Unlock()
		return errInstallerStillRunning
	case workerUnknown:
		s.mu.Unlock()
		return errWorkerStateUnknown
	}
	// Итог прошлого прогона убирается до записи Pending: смерть лаунчера между
	// ними оставила бы запись в работе рядом с чужим Done, который
	// ServiceStartup принял бы за итог нового воркера.
	if err := removeWorkerFiles(s.workerFiles(id)...); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось убрать файлы предыдущего запуска установщика: %w", err)
	}
	next := *item
	next.Status = StatusPending
	next.Error = ""
	next.Progress = 0
	next.BytesDone = 0
	next.CurrentFile = ""
	next.Executable = ""
	next.Candidates = nil
	next.CompletedAt = nil
	next.SourcePath = plan.SourcePath
	if controlled(next.Type) {
		next.ContentRoot = plan.ContentRoot
		next.ArchivePath = plan.ArchivePath
		next.BytesTotal = progressTotal(next.Type, plan)
		if next.Type == TypePortable || next.Type == TypeImage {
			next.Mode = mode
		}
	}
	if placeImage {
		next.Destination = destination
		next.Owned = true
	}
	if external(next.Type) {
		next.InstallerPath = installer
		next.ExtraInstallers = extras
		next.WorkingDir = filepath.Dir(installer)
		next.Engine = engine
		next.Silent = silent
		next.Interactive = interactive
		next.BytesTotal = progressTotal(next.Type, plan)
		switch {
		case next.Silent:
			next.Destination = destination
		case interactive:
			// Мастер сам выбирает папку: каталог тихой попытки не годится.
			next.Destination = ""
			next.Unattended = false
		}
	}
	if err := s.claimLocked(&next, d.Destination); err != nil {
		s.mu.Unlock()
		return err
	}
	if err := s.replaceAndPersistLocked(item, next); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := snapshotOf(item)
	s.mu.Unlock()

	s.sweepPartialItem(base, snap, false)

	s.mu.Lock()
	claimed := s.findLocked(id)
	if claimed == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if claimed.Status != StatusPending || s.closing {
		// Пока шла уборка, запись отменили или сервис закрылся: запускать нечего.
		s.mu.Unlock()
		return errUnavailable
	}
	if err := s.spawnLocked(id); err != nil {
		s.mu.Unlock()
		slog.Error("spawn install job right after retrying it", "id", id, "error", err)
		return err
	}
	s.mu.Unlock()

	slog.Info("install retried", "id", id, "name", snap.Name)
	platform.Emit(EventUpdated, snap)
	return nil
}
