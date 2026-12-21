package main

import (
	"errors"
	"log/slog"
	"os"

	"typhon/internal/install"
	"typhon/internal/selfupdate"
)

func runHelperMode() bool {
	if len(os.Args) > 1 && os.Args[1] == "--install-worker" {
		if len(os.Args) < 3 {
			slog.Error("install worker failed", "error", errNoWorkerSpec)
			os.Exit(1)
		}
		specPath, specSHA256 := install.ParseWorkerArgs(os.Args[2:])
		if err := install.RunWorker(specPath, specSHA256); err != nil {
			slog.Error("install worker failed", "error", err)
			if errors.Is(err, install.ErrWorkerSpecRejected) {
				os.Exit(install.WorkerSpecRejectedExit)
			}
			os.Exit(1)
		}
		return true
	}

	if len(os.Args) > 1 && os.Args[1] == "--install-broker" {
		if len(os.Args) < 4 {
			slog.Error("install broker failed", "error", errNoBrokerDir)
			os.Exit(1)
		}
		outcome, err := install.RunBroker(os.Args[2], os.Args[3])
		if err != nil {
			slog.Error("install broker failed", "outcome", string(outcome), "error", err)
			os.Exit(1)
		}
		slog.Info("install broker finished", "outcome", string(outcome))
		return true
	}

	if len(os.Args) > 1 && os.Args[1] == "--selfupdate-worker" {
		if len(os.Args) < 3 {
			slog.Error("selfupdate worker failed", "error", errNoSelfupdateWorkerSpec)
			os.Exit(1)
		}
		if err := selfupdate.RunWorker(os.Args[2]); err != nil {
			slog.Error("selfupdate worker failed", "error", err)
			os.Exit(1)
		}
		return true
	}
	return false
}
