package relocate

import (
	"time"
	"typhon/internal/uierr"
)

type Scope string

const (
	ScopeGame    Scope = "game"
	ScopeLibrary Scope = "library"
)

type Stage string

const (
	StagePrepare   Stage = "prepare"
	StageCopy      Stage = "copy"
	StageVerify    Stage = "verify"
	StageCommit    Stage = "commit"
	StageRepoint   Stage = "repoint"
	StageCleanup   Stage = "cleanup"
	StageDone      Stage = "done"
	StageFailed    Stage = "failed"
	StageCancelled Stage = "cancelled"
)

const (
	phaseCopying   = "копирование"
	phaseVerifying = "проверка"
)

// itemDownloads and itemScreenshots are pseudo game IDs used as Queue/GameID
// values while a library move works through the two directories that are
// not tied to a single game.
const (
	itemDownloads   = "@downloads"
	itemScreenshots = "@screenshots"
	itemSettings    = "@settings"
)

type Job struct {
	ID          string    `json:"id"`
	Scope       Scope     `json:"scope"`
	Stage       Stage     `json:"stage"`
	GameID      string    `json:"gameId,omitempty"`
	Title       string    `json:"title"`
	Source      string    `json:"source"`
	Target      string    `json:"target"`
	Staging     string    `json:"staging"`
	Renamed     bool      `json:"renamed"`
	TotalBytes  int64     `json:"totalBytes"`
	CopiedBytes int64     `json:"copiedBytes"`
	Phase       string    `json:"phase"`
	CurrentFile string    `json:"currentFile"`
	Queue       []string  `json:"queue,omitempty"`
	StartedAt   time.Time `json:"startedAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	Error       string    `json:"error,omitempty"`
	FailedAt    Stage     `json:"failedAt,omitempty"`

	RecoveryAttempts int `json:"recoveryAttempts,omitempty"`
	// Orphaned marks a move that is over for its game's card before it was
	// finished: the game left the library (ErrGameRemoved), or its card names
	// a folder the move no longer leads to (ErrMovedOn). The entry stays while
	// a copy it made is on disk, see OrphanedCopies.
	Orphaned bool `json:"orphaned,omitempty"`
	// OrphanedAt is the stage the move had reached when it became orphaned,
	// the cleanup when the repoint had landed by then; it says whether the
	// old folder is one of the move's copies.
	OrphanedAt Stage `json:"orphanedAt,omitempty"`
}

func (j Job) clone() Job {
	out := j
	out.Queue = append([]string(nil), j.Queue...)
	return out
}

var (
	ErrRollbackAvailable  = uierr.New("relocate.rollback_available", "перед переносом завершите откат или дождитесь удаления предыдущей версии")
	ErrEmptyInstallDir    = uierr.New("relocate.no_install_dir", "у игры не задан каталог установки")
	ErrGameRunning        = uierr.New("relocate.game_running", "игра сейчас запущена")
	ErrUpdateBusy         = uierr.New("relocate.updating", "для игры выполняется обновление")
	ErrInstallBusy        = uierr.New("relocate.installing", "для игры выполняется установка")
	ErrDownloadBusy       = uierr.New("relocate.downloading", "для игры идёт загрузка")
	ErrEmptySource        = uierr.New("relocate.no_source", "не указан исходный каталог")
	ErrEmptyTarget        = uierr.New("relocate.no_target", "не указан целевой каталог")
	ErrRelativeTarget     = uierr.New("relocate.invalid_path", "целевой каталог должен быть абсолютным путём")
	ErrTargetIsRoot       = uierr.New("relocate.target_is_drive_root", "целевой каталог не может быть корнем диска")
	ErrTargetInsideSource = uierr.New("relocate.target_inside_source", "целевой каталог не может быть внутри исходного")
	ErrSourceInsideTarget = uierr.New("relocate.source_inside_target", "исходный каталог не может быть внутри целевого")
	ErrSameLocation       = uierr.New("relocate.same_location", "игра уже лежит в этой папке")
	ErrTargetNotEmpty     = uierr.New("relocate.target_not_empty", "целевой каталог не пуст или недоступен")
	ErrFreeSpaceUnknown   = uierr.New("relocate.free_space_unknown", "не удалось определить свободное место на диске")
	ErrNotEnoughSpace     = uierr.New("relocate.not_enough_space", "недостаточно свободного места на диске")
	ErrVerifyFailed       = uierr.New("relocate.verify_failed", "проверка перенесённых файлов не прошла")
	ErrJobNotFound        = uierr.New("relocate.job_not_found", "операция переноса не найдена")
	ErrGameNotFound       = uierr.New("relocate.game_not_found", "игра не найдена")
	ErrAmbiguousRecovery  = uierr.New("relocate.ambiguous_recovery", "восстановление переноса неоднозначно, требуется вмешательство пользователя")
	ErrExternalGame       = uierr.New("relocate.external_game", "игра установлена другим лаунчером: перенесите её средствами этого лаунчера")
	ErrSourceChanged      = uierr.New("relocate.source_changed", "исходная папка изменилась после сбоя переноса; она сохранена, перенос не завершён")
	ErrSourceUnverifiable = uierr.New("relocate.source_unverifiable", "не удалось убедиться, что исходная папка не изменилась; она сохранена, перенос не завершён")
	ErrSourceDamaged      = uierr.New("relocate.source_damaged", "исходная папка повреждена или недоступна; обе папки сохранены, перенос не завершён")
	ErrGameRemoved        = uierr.New("relocate.game_removed", "игра удалена из библиотеки, перенос не завершён; файлы не тронуты")
	errRetryFailed        = uierr.New("relocate.retry_failed", "could not resume the move")
	ErrRetriesExhausted   = uierr.New("relocate.retries_exhausted", "перенос не удалось завершить после нескольких попыток")
	ErrMoveInProgress     = uierr.New("relocate.already_running", "перенос уже выполняется")
	ErrFolderShared       = uierr.New("relocate.folder_shared", "в папке игры лежит другая игра библиотеки, её файлы переехали бы вместе с этой")
	ErrGameRemoving       = uierr.New("relocate.game_removing", "игра удаляется, перенести её нельзя")
	ErrStagingLeft        = uierr.New("relocate.staging_left", "рядом с целевой папкой осталась временная папка другого переноса, перенос её не трогает")
	ErrMovedOn            = uierr.New("relocate.moved_on", "карточка игры указывает на другую папку, этот перенос закончен без неё; его копии не тронуты")
	// ErrLibraryMovedOn ends a library move the library left after it failed:
	// a later library move, or settings naming another library.
	ErrLibraryMovedOn = uierr.New("relocate.library_moved_on", "the library moved on since this move failed; it ended, its folders untouched")
)

// maxRecoveryAttempts bounds how many startups retry a failed repoint or
// cleanup before the job is surfaced as failed for good.
const maxRecoveryAttempts = 3

// spaceMarginPercent is the headroom required on top of the measured
// transfer size before a move is allowed to start.
const spaceMarginPercent = 5
