package install

import (
	"time"

	"typhon/internal/usagestats"
)

//wails:ignore
func (s *Service) SetUsageRecorder(rec func(usagestats.Event)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usage = rec
}

func (s *Service) recordUsage(ev usagestats.Event) {
	s.mu.Lock()
	rec := s.usage
	s.mu.Unlock()
	if rec == nil {
		return
	}
	rec(ev)
}

func usageProps(snap Installation) usagestats.Properties {
	return usagestats.Properties{
		GameID:        snap.Origin.GameID,
		InstallerType: installerType(snap.Type),
	}
}

// installerType переводит внутренний Type в строку, ожидаемую usagestats:
// будущий Type, добавленный в model.go, обязан свестись к "unknown", а не
// молча провалить валидацию всего события в usagestats.
func installerType(t Type) string {
	switch t {
	case TypePortable, TypeArchiveZip, TypeArchive7z, TypeArchiveRar, TypeExeInstaller, TypeMsiInstaller:
		return string(t)
	default:
		return "unknown"
	}
}

func usageDurationSeconds(d time.Duration) int64 {
	if d < 0 {
		return 0
	}
	return int64(d.Seconds())
}
