package selfupdate

type workerLabels struct {
	baseTitle, versionPrefix, waiting, installing, restarting    string
	failed, parentRunning, restoring, launchFailed, openManually string
	rollbackPrefix, rollingBack, rollbackRestarting              string
	rollbackFailed, rollbackKept                                 string
}

func workerText(language string) workerLabels {
	if language == "pt-BR" {
		return workerLabels{
			baseTitle: "Atualizando o Typhon", versionPrefix: "Atualizando o Typhon para a versão ",
			waiting:    "Aguardando o fechamento do launcher…",
			installing: "Instalando a nova versão. O launcher será reiniciado automaticamente.",
			restarting: "Atualização instalada. Iniciando o Typhon…",
			failed:     "Não foi possível atualizar o Typhon", parentRunning: "O launcher não fechou. A atualização foi cancelada.",
			restoring:    "Restaurando a versão anterior. Veja os detalhes no launcher.",
			launchFailed: "Não foi possível iniciar o Typhon", openManually: "O launcher não reiniciou automaticamente. Abra o Typhon manualmente.",
			rollbackPrefix:     "Restaurando o Typhon para a versão ",
			rollingBack:        "Restaurando a versão anterior e seus dados. O launcher será reiniciado automaticamente.",
			rollbackRestarting: "Versão restaurada. Iniciando o Typhon…",
			rollbackFailed:     "Não foi possível restaurar a versão anterior do Typhon",
			rollbackKept:       "A versão não foi alterada. Veja os detalhes no launcher.",
		}
	}
	// Older persisted specs have no language and were presented in Russian.
	if language == "ru" || language == "" {
		return workerLabels{
			baseTitle: "Обновление Typhon", versionPrefix: "Обновление Typhon до ",
			waiting:    "Ожидание закрытия лаунчера…",
			installing: "Устанавливаем новую версию, лаунчер запустится сам.",
			restarting: "Обновление установлено, запускаем Typhon…",
			failed:     "Не удалось обновить Typhon", parentRunning: "Лаунчер не закрылся, обновление отменено.",
			restoring:    "Возвращаем прежнюю версию. Подробности — в лаунчере.",
			launchFailed: "Не удалось запустить Typhon", openManually: "Лаунчер не запустился автоматически. Откройте Typhon вручную.",
			rollbackPrefix:     "Возврат Typhon на версию ",
			rollingBack:        "Возвращаем прежнюю версию и данные, лаунчер запустится сам.",
			rollbackRestarting: "Версия возвращена, запускаем Typhon…",
			rollbackFailed:     "Не удалось вернуть прежнюю версию Typhon",
			rollbackKept:       "Версия не изменилась. Подробности — в лаунчере.",
		}
	}
	return workerLabels{
		baseTitle: "Updating Typhon", versionPrefix: "Updating Typhon to ",
		waiting:    "Waiting for the launcher to close…",
		installing: "Installing the new version. The launcher will restart automatically.",
		restarting: "Update installed. Starting Typhon…",
		failed:     "Could not update Typhon", parentRunning: "The launcher did not close. The update was cancelled.",
		restoring:    "Restoring the previous version. Details will be available in the launcher.",
		launchFailed: "Could not start Typhon", openManually: "The launcher did not restart automatically. Open Typhon manually.",
		rollbackPrefix:     "Rolling Typhon back to ",
		rollingBack:        "Restoring the previous version and its data. The launcher will restart automatically.",
		rollbackRestarting: "Version restored. Starting Typhon…",
		rollbackFailed:     "Could not roll Typhon back",
		rollbackKept:       "The version was not changed. Details will be available in the launcher.",
	}
}

func (text workerLabels) title(version string) string {
	if version == "" {
		return text.baseTitle
	}
	return text.versionPrefix + version
}

func (text workerLabels) rollbackTitle(version string) string {
	return text.rollbackPrefix + version
}
