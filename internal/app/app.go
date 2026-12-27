package app

import (
	"fmt"
	"log/slog"
	"runtime"
	"sync/atomic"

	"typhon/internal/devmock"
	"typhon/internal/dialogtext"
	"typhon/internal/emulators"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/version"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var Version = "2.0.0"

// NativeWindowControls keeps the main window frame and the page caption in sync.
func NativeWindowControls() bool {
	return runtime.GOOS == "darwin" && application.System.IsDesktop()
}

type AppInfo struct {
	Version              string `json:"version"`
	Platform             string `json:"platform"`
	Arch                 string `json:"arch"`
	DevMock              bool   `json:"devMock"`
	Portable             bool   `json:"portable"`
	DataDir              string `json:"dataDir"`
	Channel              string `json:"channel"`
	NativeWindowControls bool   `json:"nativeWindowControls"`
}

type Service struct {
	settings   *settings.Service
	language   atomic.Pointer[string]
	systemInfo func() (platform.SystemInfo, error)
}

func NewService(settingsService *settings.Service) *Service {
	s := &Service{settings: settingsService, systemInfo: platform.GetSystemInfo}
	s.SetUILanguage(settingsService.GetSettings().Language)
	return s
}

// SetUILanguage receives the resolved webview locale; "system" is resolved there.
func (s *Service) SetUILanguage(language string) {
	if !settings.ValidLanguage(language) || language == settings.LanguageSystem {
		language = settings.LanguageEN
	}
	s.language.Store(&language)
}

//wails:ignore
func (s *Service) UILanguage() string {
	if lang := s.language.Load(); lang != nil {
		return *lang
	}
	return settings.LanguageEN
}

// ServerLanguage picks a supported language for account emails and support requests.
//
//wails:ignore
func (s *Service) ServerLanguage() string {
	if s.UILanguage() == settings.LanguageRU {
		return settings.LanguageRU
	}
	return settings.LanguageEN
}

func CurrentInfo() AppInfo {
	info := AppInfo{
		Version:              Version,
		Platform:             runtime.GOOS,
		NativeWindowControls: NativeWindowControls(),
		Arch:                 runtime.GOARCH,
		DevMock:              devmock.Enabled,
		Channel:              version.Channel(version.Parse(Version)),
	}
	// A marker error stops the launcher before any service exists (main.go), so
	// by the time the UI asks, the portable state is settled.
	if dir, ok, err := settings.PortableDir(); err == nil && ok {
		info.Portable = true
		info.DataDir = dir
	}
	return info
}

func (s *Service) GetAppInfo() AppInfo {
	return CurrentInfo()
}

func (s *Service) GetSystemInfo() (platform.SystemInfo, error) {
	info, err := s.systemInfo()
	if err != nil {
		return platform.SystemInfo{}, fmt.Errorf("read system info: %w", err)
	}
	return info, nil
}

// GetWineStatus говорит интерфейсу, нужен ли на этой платформе CrossOver и
// установлен ли он: на macOS игры ставятся и запускаются только через него.
func (s *Service) GetWineStatus() platform.WineStatus {
	return platform.Wine()
}

func (s *Service) GetStorageInfo() (platform.StorageInfo, error) {
	library := s.settings.GetSettings().LibraryPath
	if library == "" {
		return platform.StorageInfo{}, settings.ErrLibraryNotConfigured
	}
	return s.GetStorageInfoFor(library)
}

func (s *Service) GetStorageInfoFor(path string) (platform.StorageInfo, error) {
	info, err := platform.GetStorageInfo(path)
	if err != nil {
		slog.Error("storage info", "path", path, "error", err)
		return platform.StorageInfo{}, err
	}
	return info, nil
}

func (s *Service) SelectExecutable(title, language string) (string, error) {
	labels := dialogtext.For(language)
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(title).
		SetMessage(title).
		CanChooseFiles(true).
		AddFilter(labels.Executables, "*.exe").
		AddFilter(labels.AllFiles, "*.*")
	path, err := dialogtext.Selection(dialog.PromptForSingleSelection())
	if err != nil {
		slog.Warn("select executable", "error", err)
		return "", err
	}
	return path, nil
}

// SelectEmulator picks an emulator program. Off Windows it has no .exe filter
// and takes folders as well: on macOS the program is an .app bundle, which
// emulators.Service.SetPath reduces to its binary.
func (s *Service) SelectEmulator(title, language string) (string, error) {
	if runtime.GOOS == "windows" {
		return s.SelectExecutable(title, language)
	}
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(title).
		SetMessage(title).
		CanChooseFiles(true).
		CanChooseDirectories(true)
	return dialogtext.Selection(dialog.PromptForSingleSelection())
}

// SelectImageFile picks a game image, filtered by the extensions of the given
// consoles or of all of them. imagesLabel is the filter's name in the UI language.
func (s *Service) SelectImageFile(title, imagesLabel, language string, platformIDs []string) (string, error) {
	patterns, err := emulators.ImagePatterns(platformIDs)
	if err != nil {
		return "", err
	}
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(title).
		SetMessage(title).
		CanChooseFiles(true).
		AddFilter(imagesLabel, patterns).
		AddFilter(dialogtext.For(language).AllFiles, "*.*")
	return dialogtext.Selection(dialog.PromptForSingleSelection())
}

// SelectGameExecutable opens the picker in the game's CrossOver bottle on
// macOS. Other platforms keep using their native dialog.
func (s *Service) SelectGameExecutable(title, installDir, current, language string) (string, error) {
	labels := dialogtext.For(language)
	if runtime.GOOS == "darwin" {
		return platform.SelectGameExecutable(title, installDir, current, language)
	}
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(title).
		SetMessage(title).
		SetDirectory(installDir).
		CanChooseFiles(true).
		AddFilter(labels.Executables, "*.exe").
		AddFilter(labels.AllFiles, "*.*")
	return dialogtext.Selection(dialog.PromptForSingleSelection())
}

func (s *Service) SelectFolder(title string) (string, error) {
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(title).
		SetMessage(title).
		CanChooseDirectories(true).
		CanChooseFiles(false)
	path, err := dialogtext.Selection(dialog.PromptForSingleSelection())
	if err != nil {
		slog.Warn("select folder", "error", err)
		return "", err
	}
	return path, nil
}

func (s *Service) OpenFolder(path string) error {
	if err := platform.OpenFolder(path); err != nil {
		slog.Error("open folder", "path", path, "error", err)
		return err
	}
	return nil
}

func (s *Service) OpenGameFolder(path, executable string) error {
	return platform.OpenGameFolder(path, executable)
}
