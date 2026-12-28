package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"typhon/internal/platform"
	"typhon/internal/storage"
	"typhon/internal/uierr"
)

const EventUpdated = "settings:updated"

const (
	CleanupKeep   = "keep"
	CleanupAsk    = "ask"
	CleanupDelete = "delete"

	RefreshManual   = "manual"
	RefreshHourly   = "1h"
	RefreshSixHours = "6h"
	RefreshHalfDay  = "12h"
	RefreshDaily    = "24h"

	LanguageSystem = "system"
	LanguageRU     = "ru"
	LanguageEN     = "en"
	LanguagePTBR   = "pt-BR"
	LanguageES     = "es"
	LanguageDE     = "de"

	PresenceOnline    = "online"
	PresenceAway      = "away"
	PresenceBusy      = "busy"
	PresenceInvisible = "invisible"

	KeepPreviousOff         = "off"
	KeepPreviousFirstLaunch = "first_launch"
	KeepPreviousDay         = "24h"

	DefaultSaveBackupLimit = 5
	MinSaveBackupLimit     = 1
	MaxSaveBackupLimit     = 50

	NetworkDirect    = "direct"
	NetworkInterface = "interface"
	NetworkProxy     = "proxy"

	PlayDownloadOff   = "off"
	PlayDownloadPause = "pause"
	PlayDownloadLimit = "limit"

	ProxySOCKS5 = "socks5"
	ProxyHTTP   = "http"

	OverlayHotkeyAltBacktick = "Alt+`"
	OverlayHotkeyShiftF1     = "Shift+F1"
	OverlayHotkeyShiftF2     = "Shift+F2"
	OverlayHotkeyCtrlShiftO  = "Ctrl+Shift+O"

	ScreenshotHotkeyF12      = "F12"
	ScreenshotHotkeyF11      = "F11"
	ScreenshotHotkeyShiftF12 = "Shift+F12"
	ScreenshotHotkeyCtrlF12  = "Ctrl+F12"

	maxNetworkInterfaceLen = 256
	maxProxyHostLen        = 253
	maxProxyLabelLen       = 63
	maxProxyUsernameLen    = 255

	LibraryFolderName = "TyphonLibrary"

	// CurrentTelemetryConsent is the version of the consent prompt this build
	// shows. A stored version of zero means the user has never been asked,
	// which is a different state from having been asked and declined: the
	// first is worth one prompt, the second must never be re-prompted.
	//
	// Version 2 added compatibility reports, which carry the chip family and
	// the macOS version. Version 1 promised no hardware at all, so an answer
	// given to it cannot cover them.
	//
	// Version 3 moves the installation ID and the catalog game ID of the
	// session heartbeat under the usage statistics switch. An answer given to
	// version 2 did not cover them.
	CurrentTelemetryConsent = 3

	// legacyTelemetryConsent is the version a switch turned on by hand before
	// the prompt existed answers. That is the version whose text the user
	// acted on, and recording anything higher would hand the newer text an
	// answer nobody gave it.
	legacyTelemetryConsent = 1

	dirGames       = "Games"
	dirDownloads   = "Downloads"
	dirScreenshots = "Screenshots"
)

var (
	ErrPlayDownloadModeInvalid = uierr.New("settings.play_download_mode_invalid", "неизвестный режим загрузок во время игры")
	ErrPlayRateLimitRequired   = uierr.New("settings.play_rate_limit_required", "для ограничения на время игры нужна скорость больше нуля")
)

var (
	ErrLibraryNotConfigured = uierr.New("settings.library_not_configured", "библиотека не настроена")
	ErrLibraryPathRelative  = uierr.New("settings.library_path_relative", "путь библиотеки должен быть абсолютным")
	ErrLibraryPathRoot      = uierr.New("settings.library_path_root", "библиотека не может быть корнем диска")
	ErrLibraryParentEmpty   = uierr.New("settings.library_parent_empty", "не выбрана папка для библиотеки")

	ErrNetworkModeInvalid       = uierr.New("settings.network_mode_invalid", "неизвестный режим сети")
	ErrNetworkInterfaceRequired = uierr.New("settings.network_interface_required", "не выбран сетевой адаптер")
	ErrNetworkInterfaceInvalid  = uierr.New("settings.network_interface_invalid", "недопустимое имя сетевого адаптера")
	ErrProxyTypeInvalid         = uierr.New("settings.proxy_type_invalid", "неизвестный тип прокси")
	ErrProxyHostRequired        = uierr.New("settings.proxy_host_required", "не указан адрес прокси")
	ErrProxyHostInvalid         = uierr.New("settings.proxy_host_invalid", "недопустимый адрес прокси")
	ErrProxyPortInvalid         = uierr.New("settings.proxy_port_invalid", "порт прокси должен быть от 1 до 65535")
	ErrProxyUsernameInvalid     = uierr.New("settings.proxy_username_invalid", "недопустимое имя пользователя прокси")

	ErrOverlayHotkeyInvalid = uierr.New("settings.overlay_hotkey_invalid", "недопустимая клавиша оверлея")

	ErrScreenshotHotkeyInvalid = uierr.New("settings.screenshot_hotkey_invalid", "недопустимая клавиша снимка экрана")
)

func OverlayHotkeys() []string {
	return []string{OverlayHotkeyAltBacktick, OverlayHotkeyShiftF1, OverlayHotkeyShiftF2, OverlayHotkeyCtrlShiftO}
}

func ScreenshotHotkeys() []string {
	return []string{ScreenshotHotkeyF12, ScreenshotHotkeyF11, ScreenshotHotkeyShiftF12, ScreenshotHotkeyCtrlF12}
}

// ErrCodeConsentSaveFailed marks a consent answer that could not be written.
const ErrCodeConsentSaveFailed = "settings.consent_save_failed"

// ErrCodeLegalAcceptanceSaveFailed marks an acceptance of the terms that could
// not be written.
const ErrCodeLegalAcceptanceSaveFailed = "settings.legal_acceptance_save_failed"

type Settings struct {
	Theme               string  `json:"theme"`
	AccentColor         string  `json:"accentColor"`
	TintLogo            bool    `json:"tintLogo"`
	UIScale             float64 `json:"uiScale"`
	Language            string  `json:"language"`
	LibraryPath         string  `json:"libraryPath"`
	DownloadsPath       string  `json:"downloadsPath"`
	GamesPath           string  `json:"gamesPath"`
	ScreenshotsPath     string  `json:"screenshotsPath"`
	LaunchOnStartup     bool    `json:"launchOnStartup"`
	MinimizeToTray      bool    `json:"minimizeToTray"`
	DiscordRichPresence bool    `json:"discordRichPresence"`
	// DiscordRemoteControl lets the linked Discord account check and steer
	// this launcher's downloads through the Typhon bot. Off by default and
	// kept per machine: it is not part of the portable settings.
	DiscordRemoteControl bool `json:"discordRemoteControl"`
	// DiscordRemoteDownloads also lets that account start a download of a
	// release from this launcher's own sources. It only matters while
	// DiscordRemoteControl is on. Off by default, kept per machine.
	DiscordRemoteDownloads bool `json:"discordRemoteDownloads"`
	// DiscordNotifications asks the Typhon bot to message the linked Discord
	// account when a download finishes or fails. Off by default, kept per
	// machine.
	DiscordNotifications   bool   `json:"discordNotifications"`
	HardwareAcceleration   bool   `json:"hardwareAcceleration"`
	AnimationsEnabled      bool   `json:"animationsEnabled"`
	MaxActiveDownloads     int    `json:"maxActiveDownloads"`
	DownloadRateLimit      int64  `json:"downloadRateLimit"`
	UploadRateLimit        int64  `json:"uploadRateLimit"`
	PlayDownloadMode       string `json:"playDownloadMode"`
	PlayDownloadRateLimit  int64  `json:"playDownloadRateLimit"`
	PlayUploadRateLimit    int64  `json:"playUploadRateLimit"`
	UploadWhileDownloading bool   `json:"uploadWhileDownloading"`
	SeedAfterDownload      bool   `json:"seedAfterDownload"`
	InstallCleanupPolicy   string `json:"installCleanupPolicy"`
	AutoInstall            bool   `json:"autoInstall"`
	ElevateAhead           bool   `json:"elevateAhead"`
	SourceRefreshInterval  string `json:"sourceRefreshInterval"`
	VerifyAfterInstall     bool   `json:"verifyAfterInstall"`
	InstallSkipShortcuts   bool   `json:"installSkipShortcuts"`
	InstallSkipExtras      bool   `json:"installSkipExtras"`
	InstallVerifyRepack    bool   `json:"installVerifyRepack"`
	DesktopShortcuts       bool   `json:"desktopShortcuts"`

	ExtraLibraryPaths []string `json:"extraLibraryPaths"`
	LastInstallRoot   string   `json:"lastInstallRoot"`

	DownloadSchedule []ScheduleWindow `json:"downloadSchedule"`

	UpdateCheckAutomatically bool   `json:"updateCheckAutomatically"`
	UpdateAutoDownload       bool   `json:"updateAutoDownload"`
	UpdateAutoInstall        bool   `json:"updateAutoInstall"`
	UpdateSaveBackup         bool   `json:"updateSaveBackup"`
	UpdateBetaChannel        bool   `json:"updateBetaChannel"`
	KeepPreviousVersion      string `json:"keepPreviousVersion"`
	AllowTorrentReuse        bool   `json:"allowTorrentReuse"`

	SaveBackupAfterSession bool `json:"saveBackupAfterSession"`
	SaveBackupBeforeLaunch bool `json:"saveBackupBeforeLaunch"`
	SaveBackupLimit        int  `json:"saveBackupLimit"`

	CloudSaves bool `json:"cloudSaves"`

	LANSharing bool `json:"lanSharing"`

	NetworkMode      string `json:"networkMode"`
	NetworkInterface string `json:"networkInterface"`
	ProxyType        string `json:"proxyType"`
	ProxyHost        string `json:"proxyHost"`
	ProxyPort        int    `json:"proxyPort"`
	ProxyUsername    string `json:"proxyUsername"`

	OverlayEnabled bool   `json:"overlayEnabled"`
	OverlayHotkey  string `json:"overlayHotkey"`

	ScreenshotsEnabled bool   `json:"screenshotsEnabled"`
	ScreenshotHotkey   string `json:"screenshotHotkey"`

	PresenceStatus   string `json:"presenceStatus"`
	PresenceAutoAway bool   `json:"presenceAutoAway"`

	AccountSync           bool `json:"accountSync"`
	SourcesNoticeAccepted bool `json:"sourcesNoticeAccepted"`
	AnonymousUsageStats   bool `json:"anonymousUsageStats"`
	AnonymousDiagnostics  bool `json:"anonymousDiagnostics"`
	SessionHeartbeat      bool `json:"sessionHeartbeat"`

	TelemetryConsentVersion int `json:"telemetryConsentVersion"`

	LegalAcceptedVersion string `json:"legalAcceptedVersion"`

	GameMode GameMode `json:"gameMode"`

	// EmulatorPaths is keyed by platform id. A map is replaced, never edited in
	// place: copies of Settings share it. Only the emulators service writes it,
	// because it validates a program that will be executed.
	EmulatorPaths map[string]string `json:"emulatorPaths"`
}

type GameMode struct {
	HighPerformance bool `json:"highPerformance"`
	HideLauncher    bool `json:"hideLauncher"`
	RaisePriority   bool `json:"raisePriority"`
}

// TelemetryConsentRecorded reports whether the user has answered the consent
// prompt. Until they have, the switches hold defaults nobody agreed to.
func (s Settings) TelemetryConsentRecorded() bool {
	return s.TelemetryConsentVersion > 0
}

// UsageStatsAllowed and DiagnosticsAllowed are the only two questions callers
// may ask before sending anything. Reading the switch on its own would send
// the default answer of a question that has not been put to the user yet.
func (s Settings) UsageStatsAllowed() bool {
	return s.TelemetryConsentRecorded() && s.AnonymousUsageStats
}

func (s Settings) DiagnosticsAllowed() bool {
	return s.TelemetryConsentRecorded() && s.AnonymousDiagnostics
}

// UsageStatsAllowedCurrent gates the data the usage statistics switch has
// covered only since the current prompt. An answer given to an older prompt
// stays valid for what it covered, and covers nothing else: raising the
// version is how the promise made in that older text keeps being kept.
func (s Settings) UsageStatsAllowedCurrent() bool {
	return s.TelemetryConsentVersion >= CurrentTelemetryConsent && s.AnonymousUsageStats
}

// CompatReportsAllowed gates the compatibility reports on the current consent
// rather than on any recorded answer.
func (s Settings) CompatReportsAllowed() bool {
	return s.UsageStatsAllowedCurrent()
}

func Defaults() Settings {
	return Settings{
		Theme:                  "dark",
		UIScale:                1,
		Language:               LanguageSystem,
		LaunchOnStartup:        false,
		MinimizeToTray:         true,
		DiscordRichPresence:    false,
		DiscordRemoteControl:   false,
		DiscordRemoteDownloads: false,
		DiscordNotifications:   false,
		HardwareAcceleration:   true,
		AnimationsEnabled:      true,
		MaxActiveDownloads:     2,
		DownloadRateLimit:      0,
		UploadRateLimit:        0,
		PlayDownloadMode:       PlayDownloadOff,
		UploadWhileDownloading: false,
		SeedAfterDownload:      false,
		InstallCleanupPolicy:   CleanupDelete,
		AutoInstall:            false,
		ElevateAhead:           false,
		SourceRefreshInterval:  RefreshSixHours,
		VerifyAfterInstall:     true,
		InstallSkipShortcuts:   true,
		InstallSkipExtras:      true,
		InstallVerifyRepack:    false,
		DesktopShortcuts:       true,
		ExtraLibraryPaths:      []string{},

		UpdateCheckAutomatically: true,
		UpdateAutoDownload:       false,
		UpdateAutoInstall:        false,
		UpdateSaveBackup:         true,
		UpdateBetaChannel:        false,
		KeepPreviousVersion:      KeepPreviousFirstLaunch,
		AllowTorrentReuse:        true,

		SaveBackupAfterSession: true,
		SaveBackupBeforeLaunch: true,
		SaveBackupLimit:        DefaultSaveBackupLimit,

		CloudSaves: false,

		LANSharing: false,

		NetworkMode: NetworkDirect,
		ProxyType:   ProxySOCKS5,

		OverlayEnabled: true,
		OverlayHotkey:  OverlayHotkeyAltBacktick,

		ScreenshotsEnabled: true,
		ScreenshotHotkey:   ScreenshotHotkeyCtrlF12,

		PresenceStatus:   PresenceOnline,
		PresenceAutoAway: true,

		AccountSync:           false,
		SourcesNoticeAccepted: false,

		// These are the values the consent prompt starts from on a fresh
		// install, not values anything may act on: DiagnosticsAllowed stays
		// false until the prompt is answered. Both switches start unselected,
		// so sending anything takes an explicit choice.
		AnonymousUsageStats:     false,
		AnonymousDiagnostics:    false,
		TelemetryConsentVersion: 0,

		// Not a consent: the heartbeat was always on and could not be turned
		// off, and its base payload carries nothing that identifies anyone.
		// The installation ID and the game ID it may add are gated by
		// UsageStatsAllowedCurrent, not by this switch.
		SessionHeartbeat: true,

		EmulatorPaths: map[string]string{},
	}
}

// consentProbe re-reads the consent keys with pointers so an absent key can be
// told from a stored false. Unmarshalling into Defaults() cannot make that
// distinction, and the two mean opposite things here.
type consentProbe struct {
	UsageStats     *bool `json:"anonymousUsageStats"`
	Diagnostics    *bool `json:"anonymousDiagnostics"`
	ConsentVersion *int  `json:"telemetryConsentVersion"`
}

// applyStoredConsent decides what an existing settings file means. It runs for
// every file that has one, and its whole job is to make sure a launcher update
// never turns telemetry on for somebody who was already installed: the new
// default applies to installations with no settings file at all, and to
// nothing else.
func applyStoredConsent(s Settings, p consentProbe) Settings {
	if p.ConsentVersion != nil {
		// A build that knows about the prompt wrote this file, so the stored
		// version is the whole answer: above zero it was answered, at zero it
		// was not. Nothing may be inferred from the switches here — at zero
		// they hold the prompt's preselection, and reading a preselection as
		// an answer is how a settings save made before the prompt was ever
		// shown would turn into consent.
		return s
	}

	// No version key at all: the file predates the prompt. Defaults() is the
	// wrong fallback for a missing switch here, because before the prompt
	// both switches shipped off — an absent key means the user never touched
	// one, not that they wanted the value this build now starts from.
	s.AnonymousUsageStats = p.UsageStats != nil && *p.UsageStats
	s.AnonymousDiagnostics = p.Diagnostics != nil && *p.Diagnostics

	// A switch found on in a file this old can only have been turned on by
	// hand, in settings, on purpose. That is an answer, and asking again would
	// be asking someone to repeat themselves. Both off is genuinely ambiguous
	// — it is equally the shipped default nobody ever touched — so those
	// installs see the prompt once.
	if s.AnonymousUsageStats || s.AnonymousDiagnostics {
		s.TelemetryConsentVersion = legacyTelemetryConsent
	} else {
		s.TelemetryConsentVersion = 0
	}
	return s
}

func ValidLanguage(lang string) bool {
	switch lang {
	case LanguageSystem, LanguageRU, LanguageEN, LanguagePTBR, LanguageES, LanguageDE:
		return true
	default:
		return false
	}
}

func ValidPresenceStatus(status string) bool {
	switch status {
	case PresenceOnline, PresenceAway, PresenceBusy, PresenceInvisible:
		return true
	default:
		return false
	}
}

func normalizeLibraryPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: %s", ErrLibraryPathRelative, path)
	}
	path = filepath.Clean(path)
	if filepath.Dir(path) == path {
		return "", fmt.Errorf("%w: %s", ErrLibraryPathRoot, path)
	}
	return path, nil
}

func derivePaths(s Settings) Settings {
	if s.LibraryPath == "" {
		s.GamesPath = ""
		s.DownloadsPath = ""
		s.ScreenshotsPath = ""
		return s
	}
	s.GamesPath = filepath.Join(s.LibraryPath, dirGames)
	s.DownloadsPath = filepath.Join(s.LibraryPath, dirDownloads)
	s.ScreenshotsPath = filepath.Join(s.LibraryPath, dirScreenshots)
	return s
}

func legacyLibraryPath(gamesPath string) string {
	gamesPath = strings.TrimSpace(gamesPath)
	if gamesPath == "" || !filepath.IsAbs(gamesPath) {
		return ""
	}
	root := filepath.Clean(gamesPath)
	if filepath.Base(root) == dirGames {
		root = filepath.Dir(root)
	}
	if filepath.Dir(root) == root {
		return ""
	}
	return root
}

func validProxyHost(host string) bool {
	if host == "" || len(host) > maxProxyHostLen {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > maxProxyLabelLen || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			default:
				return false
			}
		}
	}
	return true
}

func hasControl(text string) bool {
	return strings.IndexFunc(text, unicode.IsControl) >= 0
}

// sanitizeNetwork never repairs a value: a mode or an address that is not
// understood must stop the save, because falling back to direct would send
// torrent traffic outside the tunnel the user asked for.
func sanitizeNetwork(s Settings) (Settings, error) {
	s.NetworkInterface = strings.TrimSpace(s.NetworkInterface)
	s.ProxyHost = strings.TrimSpace(s.ProxyHost)

	switch s.NetworkMode {
	case NetworkDirect, NetworkInterface, NetworkProxy:
	default:
		return Settings{}, fmt.Errorf("%w: %q", ErrNetworkModeInvalid, s.NetworkMode)
	}

	if s.NetworkMode == NetworkInterface && s.NetworkInterface == "" {
		return Settings{}, ErrNetworkInterfaceRequired
	}
	if len(s.NetworkInterface) > maxNetworkInterfaceLen || hasControl(s.NetworkInterface) || !utf8.ValidString(s.NetworkInterface) {
		return Settings{}, ErrNetworkInterfaceInvalid
	}

	switch s.ProxyType {
	case ProxySOCKS5, ProxyHTTP:
	case "":
		if s.NetworkMode == NetworkProxy {
			return Settings{}, ErrProxyTypeInvalid
		}
	default:
		return Settings{}, fmt.Errorf("%w: %q", ErrProxyTypeInvalid, s.ProxyType)
	}

	if s.ProxyHost == "" && s.NetworkMode == NetworkProxy {
		return Settings{}, ErrProxyHostRequired
	}
	if s.ProxyHost != "" && !validProxyHost(s.ProxyHost) {
		return Settings{}, ErrProxyHostInvalid
	}

	if s.ProxyPort < 0 || s.ProxyPort > 65535 || (s.ProxyPort == 0 && s.NetworkMode == NetworkProxy) {
		return Settings{}, ErrProxyPortInvalid
	}

	user, err := NormalizeProxyUsername(s.ProxyUsername)
	if err != nil {
		return Settings{}, err
	}
	s.ProxyUsername = user
	return s, nil
}

// NormalizeProxyUsername is the one rule for a proxy login, shared by the
// settings save and by whoever takes a password for a login that is not saved
// yet: what it refuses here, the save would refuse too.
func NormalizeProxyUsername(name string) (string, error) {
	name = strings.TrimSpace(name)
	if len(name) > maxProxyUsernameLen || hasControl(name) ||
		strings.ContainsRune(name, ':') || !utf8.ValidString(name) {
		return "", ErrProxyUsernameInvalid
	}
	return name, nil
}

func sanitizePlayDownload(s *Settings) error {
	if s.PlayDownloadRateLimit < 0 {
		s.PlayDownloadRateLimit = 0
	}
	if s.PlayUploadRateLimit < 0 {
		s.PlayUploadRateLimit = 0
	}
	switch s.PlayDownloadMode {
	case PlayDownloadOff, PlayDownloadPause:
		return nil
	case PlayDownloadLimit:
		if s.PlayDownloadRateLimit <= 0 || s.PlayUploadRateLimit <= 0 {
			return ErrPlayRateLimitRequired
		}
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrPlayDownloadModeInvalid, s.PlayDownloadMode)
	}
}

func (s Settings) PlayRates(gamesRunning bool) (down, up int64) {
	down, up = s.DownloadRateLimit, s.UploadRateLimit
	if !gamesRunning || s.PlayDownloadMode != PlayDownloadLimit {
		return down, up
	}
	return minRate(down, s.PlayDownloadRateLimit), minRate(up, s.PlayUploadRateLimit)
}

func minRate(user, game int64) int64 {
	if user <= 0 || game < user {
		return game
	}
	return user
}

func sanitizeOverlay(s Settings) error {
	if !slices.Contains(OverlayHotkeys(), s.OverlayHotkey) {
		return fmt.Errorf("%w: %q", ErrOverlayHotkeyInvalid, s.OverlayHotkey)
	}
	if !slices.Contains(ScreenshotHotkeys(), s.ScreenshotHotkey) {
		return fmt.Errorf("%w: %q", ErrScreenshotHotkeyInvalid, s.ScreenshotHotkey)
	}
	return nil
}

func sanitize(s Settings) (Settings, error) {
	if s.AccentColor != "" {
		if len(s.AccentColor) != 7 || s.AccentColor[0] != '#' || strings.IndexFunc(s.AccentColor[1:], func(r rune) bool { return !strings.ContainsRune("0123456789abcdefABCDEF", r) }) >= 0 {
			return Settings{}, errors.New("accent color must be #RRGGBB")
		}
		s.AccentColor = strings.ToUpper(s.AccentColor)
	}
	library, err := normalizeLibraryPath(s.LibraryPath)
	if err != nil {
		return Settings{}, err
	}
	s.LibraryPath = library
	s = derivePaths(s)
	s, err = sanitizeExtraLibraryPaths(s)
	if err != nil {
		return Settings{}, err
	}
	s, err = sanitizeNetwork(s)
	if err != nil {
		return Settings{}, err
	}
	if err := sanitizeOverlay(s); err != nil {
		return Settings{}, err
	}
	if s.UIScale < 0.9 || s.UIScale > 1.25 {
		s.UIScale = 1
	}
	if s.MaxActiveDownloads < 1 {
		s.MaxActiveDownloads = 1
	}
	if s.MaxActiveDownloads > 10 {
		s.MaxActiveDownloads = 10
	}
	if err := sanitizePlayDownload(&s); err != nil {
		return Settings{}, err
	}
	if err := sanitizeSchedule(&s); err != nil {
		return Settings{}, err
	}
	if s.DownloadRateLimit < 0 {
		s.DownloadRateLimit = 0
	}
	if s.UploadRateLimit < 0 {
		s.UploadRateLimit = 0
	}
	if s.TelemetryConsentVersion < 0 {
		s.TelemetryConsentVersion = 0
	}
	switch s.InstallCleanupPolicy {
	case CleanupKeep, CleanupAsk, CleanupDelete:
	default:
		s.InstallCleanupPolicy = CleanupDelete
	}
	switch s.SourceRefreshInterval {
	case RefreshManual, RefreshHourly, RefreshSixHours, RefreshHalfDay, RefreshDaily:
	default:
		s.SourceRefreshInterval = RefreshSixHours
	}
	if !ValidLanguage(s.Language) {
		s.Language = LanguageSystem
	}
	if !ValidPresenceStatus(s.PresenceStatus) {
		s.PresenceStatus = PresenceOnline
	}
	switch s.KeepPreviousVersion {
	case KeepPreviousOff, KeepPreviousFirstLaunch, KeepPreviousDay:
	default:
		s.KeepPreviousVersion = KeepPreviousFirstLaunch
	}
	if s.SaveBackupLimit < MinSaveBackupLimit {
		s.SaveBackupLimit = MinSaveBackupLimit
	}
	if s.SaveBackupLimit > MaxSaveBackupLimit {
		s.SaveBackupLimit = MaxSaveBackupLimit
	}
	if s.EmulatorPaths == nil {
		s.EmulatorPaths = map[string]string{}
	}
	return s, nil
}

var migrateConfigDirOnce sync.Once

func ConfigDir() (string, error) {
	if dir, err := configDirOverride(); dir != "" || err != nil {
		return dir, err
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	newDir := filepath.Join(dir, "Typhon")
	migrateConfigDirOnce.Do(func() {
		oldDir := filepath.Join(dir, "Aurora")
		if _, err := os.Stat(newDir); !errors.Is(err, os.ErrNotExist) {
			return
		}
		if _, err := os.Stat(oldDir); errors.Is(err, os.ErrNotExist) {
			return
		}
		if err := os.Rename(oldDir, newDir); err != nil {
			slog.Warn("migrate config dir", "from", oldDir, "to", newDir, "error", err)
		}
	})
	return newDir, nil
}

type Service struct {
	profileGate sync.RWMutex
	mu          sync.Mutex
	path        string
	current     Settings
	subs        map[int]func(Settings)
	nextSub     int
	appliers    []func(prev, next Settings) error
	saveOnly    []func(prev, next Settings) error
	version     uint64

	storageInfo func(path string) (platform.StorageInfo, error)
}

func NewService() (*Service, error) {
	dir, err := ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	return NewServiceAt(filepath.Join(dir, "settings.json"))
}

func NewServiceAt(path string) (*Service, error) {
	if path == "" {
		return nil, errors.New("settings path unavailable")
	}
	s := &Service{current: Defaults(), path: path, storageInfo: platform.GetStorageInfo}
	current, err := s.load()
	if err != nil {
		return nil, err
	}
	s.current = current
	return s, nil
}

func (s *Service) load() (Settings, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read settings %s: %w", s.path, err)
	}
	loaded := Defaults()
	if err := json.Unmarshal(data, &loaded); err != nil {
		return Settings{}, fmt.Errorf("parse settings %s: %w", s.path, err)
	}
	var probe consentProbe
	if err := json.Unmarshal(data, &probe); err != nil {
		return Settings{}, fmt.Errorf("parse settings consent %s: %w", s.path, err)
	}
	loaded = applyStoredConsent(loaded, probe)
	if loaded.LibraryPath == "" {
		loaded.LibraryPath = legacyLibraryPath(loaded.GamesPath)
	}
	current, err := sanitize(loaded)
	if err != nil {
		return Settings{}, fmt.Errorf("settings %s: %w", s.path, err)
	}
	return current, nil
}

// An applier is handed the stored settings alongside the incoming ones so it
// can sit out saves that do not touch its own field: a registry or tray failure
// must not block saving an unrelated setting such as the theme.
//
//wails:ignore
func (s *Service) AddApplier(fn func(prev, next Settings) error) error {
	if fn == nil {
		return errors.New("settings: nil applier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appliers = append(s.appliers, fn)
	return nil
}

// AddSaveApplier runs only for edits to the current profile. While switching
// profiles the credential still belongs to the previous account, so applying
// account-bound changes there could edit the wrong account or prevent login.
//
//wails:ignore
func (s *Service) AddSaveApplier(fn func(prev, next Settings) error) error {
	if fn == nil {
		return errors.New("settings: nil applier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveOnly = append(s.saveOnly, fn)
	return nil
}

//wails:ignore
func (s *Service) Subscribe(fn func(Settings)) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs == nil {
		s.subs = map[int]func(Settings){}
	}
	id := s.nextSub
	s.nextSub++
	s.subs[id] = fn
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subs, id)
	}
}

func (s *Service) GetSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

//wails:ignore
func (s *Service) SaveSettings(next Settings) error {
	s.profileGate.RLock()
	defer s.profileGate.RUnlock()
	next, err := sanitize(next)
	if err != nil {
		return err
	}

	s.mu.Lock()
	prev := s.current
	s.mu.Unlock()

	next = keepNewerConsent(next, prev)
	_, _, err = s.publish(prev, next, nil)
	return err
}

// Update changes some settings without owning the rest. The callback gets a
// copy of what is stored and edits only its own fields, so a field somebody
// else saved while this change was being applied is not overwritten by a
// stale copy. If the stored settings moved on before the write, the appliers
// are undone and the callback runs again on the newer settings, so it must
// not have effects of its own. Appliers and subscribers must not call Update
// or SaveSettings from inside the call.
//
//wails:ignore
func (s *Service) Update(mutate func(*Settings) error) (Settings, error) {
	s.profileGate.RLock()
	defer s.profileGate.RUnlock()
	if mutate == nil {
		return Settings{}, errors.New("settings: nil update")
	}
	for {
		s.mu.Lock()
		prev, version := s.current, s.version
		s.mu.Unlock()

		next := prev
		if err := mutate(&next); err != nil {
			return Settings{}, err
		}
		next, err := sanitize(next)
		if err != nil {
			return Settings{}, err
		}
		next = keepNewerConsent(next, prev)

		saved, stale, err := s.publish(prev, next, &version)
		if stale {
			continue
		}
		if err != nil {
			return Settings{}, err
		}
		return saved, nil
	}
}

// publish runs the appliers, writes, and announces the result. With base set
// the write happens only while the stored settings are still at that version;
// otherwise stale is true and no applier is left applied.
func (s *Service) publish(prev, next Settings, base *uint64) (saved Settings, stale bool, err error) {
	s.mu.Lock()
	appliers := make([]func(prev, next Settings) error, 0, len(s.appliers)+len(s.saveOnly))
	appliers = append(appliers, s.appliers...)
	appliers = append(appliers, s.saveOnly...)
	s.mu.Unlock()

	for i, apply := range appliers {
		if err := apply(prev, next); err != nil {
			return Settings{}, false, undoAppliers(fmt.Errorf("apply settings: %w", err), appliers[:i], prev, next)
		}
	}

	saved, subs, stale, err := s.persist(next, base)
	if stale {
		if failed := undoAll(appliers, prev, next); len(failed) > 0 {
			return Settings{}, false, errors.Join(failed...)
		}
		return Settings{}, true, nil
	}
	if err != nil {
		return Settings{}, false, undoAppliers(err, appliers, prev, next)
	}
	platform.Emit(EventUpdated, saved)
	for _, notify := range subs {
		notify(saved)
	}
	return saved, false, nil
}

// An applier compares the pair it is handed and acts on what differs, so
// handing it the pair reversed puts back what the forward call changed. Only
// the appliers that returned nil are undone, newest first: one that failed
// owns whatever it left behind.
func undoAppliers(cause error, applied []func(prev, next Settings) error, prev, next Settings) error {
	failed := undoAll(applied, prev, next)
	if len(failed) == 0 {
		return cause
	}
	return errors.Join(append([]error{cause}, failed...)...)
}

func undoAll(applied []func(prev, next Settings) error, prev, next Settings) []error {
	var failed []error
	for i := len(applied) - 1; i >= 0; i-- {
		if err := applied[i](next, prev); err != nil {
			failed = append(failed, fmt.Errorf("undo settings: %w", err))
		}
	}
	return failed
}

// SaveConsent records the answer to the consent prompt together with the
// version of the prompt that was answered, in a single write. Recording them
// separately would leave a window where the switches are set and nothing
// remembers that anyone was asked; a launcher killed inside that window comes
// back, asks again, and shows the user a question they have already answered.
// Callers get the stored settings back so the prompt closes on what was
// written rather than on what it sent.
func (s *Service) SaveConsent(usageStats, diagnostics bool) (Settings, error) {
	saved, err := s.Update(func(next *Settings) error {
		next.AnonymousUsageStats = usageStats
		next.AnonymousDiagnostics = diagnostics
		next.TelemetryConsentVersion = CurrentTelemetryConsent
		return nil
	})
	if err != nil {
		// The consent screen closes only on a successful answer, so its error
		// text is the one thing the user is left with. Give it a code the
		// frontend can translate instead of a raw Go string.
		return Settings{}, uierr.Wrap(ErrCodeConsentSaveFailed, fmt.Errorf("save telemetry consent: %w", err))
	}
	return saved, nil
}

// SaveLegalAcceptance records the revision of the terms and the privacy policy
// the user agreed to. The revision is a date, so an empty one would record
// nothing while looking like an answer.
func (s *Service) SaveLegalAcceptance(version string) (Settings, error) {
	if version == "" {
		return Settings{}, errors.New("legal acceptance version is empty")
	}
	saved, err := s.Update(func(next *Settings) error {
		next.LegalAcceptedVersion = version
		return nil
	})
	if err != nil {
		return Settings{}, uierr.Wrap(ErrCodeLegalAcceptanceSaveFailed, fmt.Errorf("save legal acceptance: %w", err))
	}
	return saved, nil
}

// The accepted revision, like the consent version, only moves forward: a save
// from a caller that predates the field carries an empty string, and that must
// not make the user accept the same documents again. Revisions are ISO dates,
// so string order is date order.
func keepNewerLegalAcceptance(next, stored Settings) Settings {
	if next.LegalAcceptedVersion < stored.LegalAcceptedVersion {
		next.LegalAcceptedVersion = stored.LegalAcceptedVersion
	}
	return next
}

// The consent version only ever moves forward. Every other field of a save
// comes straight from a caller that may have assembled the struct without
// knowing this field exists, and a zero from such a caller would erase the
// record that the user was asked — after which the prompt reappears and the
// defaults apply again to somebody who already answered. The two switches
// are the answer that version belongs to, so they move with it: a version
// raised over switches the caller never answered with would hand the newer
// consent to whatever preselection that caller happened to hold.
func keepNewerConsent(next, stored Settings) Settings {
	if next.TelemetryConsentVersion < stored.TelemetryConsentVersion {
		next.TelemetryConsentVersion = stored.TelemetryConsentVersion
		next.AnonymousUsageStats = stored.AnonymousUsageStats
		next.AnonymousDiagnostics = stored.AnonymousDiagnostics
	}
	return next
}

func (s *Service) persist(next Settings, base *uint64) (Settings, []func(Settings), bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if base != nil && s.version != *base {
		return next, nil, true, nil
	}
	if s.path == "" {
		return next, nil, false, errors.New("settings path unavailable")
	}
	// SaveSettings read the stored settings before it ran the appliers, and a
	// consent answered while they ran is only visible here, under the lock
	// that also publishes the write.
	next = keepNewerConsent(next, s.current)
	next = keepNewerLegalAcceptance(next, s.current)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return next, nil, false, fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return next, nil, false, err
	}
	if err := storage.WriteAtomic(s.path, data); err != nil {
		return next, nil, false, fmt.Errorf("write settings: %w", err)
	}
	s.current = next
	s.version++

	subs := make([]func(Settings), 0, len(s.subs))
	for _, fn := range s.subs {
		subs = append(subs, fn)
	}
	return next, subs, false, nil
}

func libraryRootFor(parent string) (string, error) {
	parent = strings.TrimSpace(parent)
	if parent == "" {
		return "", ErrLibraryParentEmpty
	}
	if !filepath.IsAbs(parent) {
		return "", fmt.Errorf("%w: %s", ErrLibraryPathRelative, parent)
	}
	parent = filepath.Clean(parent)
	root := parent
	if !strings.EqualFold(filepath.Base(parent), LibraryFolderName) {
		root = filepath.Join(parent, LibraryFolderName)
	}
	return normalizeLibraryPath(root)
}

func (s *Service) ProposeLibraryPath(parent string) (string, error) {
	return libraryRootFor(parent)
}

func (s *Service) SetupLibrary(parent string) (Settings, error) {
	root, err := libraryRootFor(parent)
	if err != nil {
		return Settings{}, err
	}
	if err := createLibrary(root); err != nil {
		return Settings{}, err
	}
	return s.Update(func(next *Settings) error {
		next.LibraryPath = root
		return nil
	})
}

func createLibrary(root string) error {
	dirs := []string{
		root,
		filepath.Join(root, dirGames),
		filepath.Join(root, dirDownloads),
		filepath.Join(root, dirScreenshots),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return uierr.Wrap("settings.library_create_failed", fmt.Errorf("создать папку %s: %w", dir, err))
		}
		if err := checkWritable(dir); err != nil {
			return uierr.Wrap("settings.library_not_writable", err)
		}
	}
	return nil
}

func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".typhon-probe-*")
	if err != nil {
		return fmt.Errorf("нет доступа на запись в %s: %w", dir, err)
	}
	name := f.Name()
	writeErr := writeProbe(f)
	closeErr := f.Close()
	removeErr := os.Remove(name)
	switch {
	case writeErr != nil:
		return fmt.Errorf("нет доступа на запись в %s: %w", dir, writeErr)
	case closeErr != nil:
		return fmt.Errorf("нет доступа на запись в %s: %w", dir, closeErr)
	case removeErr != nil:
		return fmt.Errorf("нет доступа на запись в %s: %w", dir, removeErr)
	}
	return nil
}

func writeProbe(f *os.File) error {
	if _, err := f.Write([]byte("typhon")); err != nil {
		return err
	}
	return f.Sync()
}
