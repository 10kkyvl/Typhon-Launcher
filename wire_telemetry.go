package main

import (
	"context"
	"log/slog"

	"typhon/internal/account"
	"typhon/internal/clientid"
	"typhon/internal/devmock"
	"typhon/internal/diagnostics"
	"typhon/internal/heartbeat"
	"typhon/internal/settings"
	"typhon/internal/support"
	"typhon/internal/usagestats"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (d *launcherDeps) wireTelemetry() {
	var uploadLogs func(ctx context.Context) (string, error)

	// Битый или недоступный installation.json — не повод не пускать пользователя
	// играть: presence и телеметрия в этом запуске просто не поднимаются, лаунчер
	// работает дальше без них.
	identity, err := clientid.Load()
	if err != nil {
		slog.Error("load client identity", "error", err)
	} else {
		heartbeatService, err := heartbeat.NewService(identity, d.resolveGameID)
		if err != nil {
			fatal("start presence", err)
		}
		// The heartbeat identifies the installation and the game only under the
		// current consent: an answer to an older prompt did not cover them.
		mockOnProduction := devmock.Enabled && account.UsesProductionAPI()
		if mockOnProduction {
			slog.Info("presence heartbeat off: devmock build talks to the production API")
		}
		d.settingsService.Subscribe(func(s settings.Settings) {
			heartbeatService.SetPolicy(heartbeatPolicy(s, mockOnProduction))
		})
		heartbeatService.SetPolicy(heartbeatPolicy(d.settingsService.GetSettings(), mockOnProduction))

		// Both services ask *Allowed, never the switch itself: a switch read
		// before the consent prompt is answered holds a preselection, and
		// sending on the strength of that would be collecting from someone
		// who has not been asked yet.
		usageService, err := usagestats.NewService(identity,
			func() bool { return d.settingsService.GetSettings().UsageStatsAllowed() }, d.resolveGameID)
		if err != nil {
			fatal("start usage stats", err)
		}
		usageService.SetEnabled(d.settingsService.GetSettings().UsageStatsAllowed())
		d.settingsService.Subscribe(func(s settings.Settings) { usageService.SetEnabled(s.UsageStatsAllowed()) })

		diagnosticsService, err := diagnostics.NewService(identity,
			func() bool { return d.settingsService.GetSettings().DiagnosticsAllowed() })
		if err != nil {
			fatal("start diagnostics", err)
		}
		diagnosticsService.SetEnabled(d.settingsService.GetSettings().DiagnosticsAllowed())
		d.settingsService.Subscribe(func(s settings.Settings) { diagnosticsService.SetEnabled(s.DiagnosticsAllowed()) })
		d.diagService = diagnosticsService
		uploadLogs = func(ctx context.Context) (string, error) {
			sent, err := diagnosticsService.SendLogsContext(ctx)
			return sent.ID, err
		}
		slog.SetDefault(slog.New(diagnostics.NewLogHandler(slog.Default().Handler(), diagnosticsService)))

		d.libraryService.AddSessionWatcher(heartbeatService)
		d.libraryService.SetUsageRecorder(usageService.Record)
		d.downloadManager.SetUsageRecorder(usageService.Record)
		d.installService.SetUsageRecorder(usageService.Record)
		d.updateService.SetUsageRecorder(usageService.Record)

		d.extraServices = append(d.extraServices,
			application.NewService(heartbeatService),
			application.NewService(usageService),
			application.NewService(diagnosticsService),
		)
	}

	d.supportService, err = support.NewService(account.BaseURL(), d.accountService.SessionAccess(),
		support.Deps{Language: d.appService.ServerLanguage, UploadLogs: uploadLogs})
	if err != nil {
		fatal("start support service", err)
	}
}
