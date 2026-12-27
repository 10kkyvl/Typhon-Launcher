package main

import (
	"errors"
	"log/slog"

	"typhon/internal/install"
	"typhon/internal/selfupdate"
)

func runHelperMode(args []string) (code int, handled bool) {
	if len(args) > 1 && args[1] == "--install-worker" {
		if len(args) < 3 {
			slog.Error("install worker failed", "error", errNoWorkerSpec)
			return 1, true
		}
		specPath, specSHA256 := install.ParseWorkerArgs(args[2:])
		if err := install.RunWorker(specPath, specSHA256); err != nil {
			slog.Error("install worker failed", "error", err)
			if errors.Is(err, install.ErrWorkerSpecRejected) {
				return install.WorkerSpecRejectedExit, true
			}
			return 1, true
		}
		return 0, true
	}

	if len(args) > 1 && args[1] == "--install-broker" {
		if len(args) < 4 {
			slog.Error("install broker failed", "error", errNoBrokerDir)
			return 1, true
		}
		outcome, err := install.RunBroker(args[2], args[3])
		if err != nil {
			slog.Error("install broker failed", "outcome", string(outcome), "error", err)
			return 1, true
		}
		slog.Info("install broker finished", "outcome", string(outcome))
		return 0, true
	}

	if len(args) > 1 && args[1] == "--selfupdate-worker" {
		if len(args) < 3 {
			slog.Error("selfupdate worker failed", "error", errNoSelfupdateWorkerSpec)
			return 1, true
		}
		if err := selfupdate.RunWorker(args[2]); err != nil {
			slog.Error("selfupdate worker failed", "error", err)
			return 1, true
		}
		return 0, true
	}
	return 0, false
}
