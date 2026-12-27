// Package dialogtext supplies app-owned native dialog labels. The resolved UI
// language is passed with each request, including when settings follow the OS.
package dialogtext

type Labels struct {
	AllFiles, Executables                  string
	OpenTyphon, Quit                       string
	RecentGames, Playing, StopGame         string
	LibraryTask, DownloadsTask             string
	TorrentTitle, Torrents                 string
	FeedTitle, Feeds                       string
	TargetFolder                           string
	ThemeTitle, Themes, ExportTheme, Theme string
	SkillFolder                            string
	AvatarTitle, AvatarImages              string
	CoverTitle, CoverImages                string
	ChatImageTitle, ChatImages             string
	RollbackTitle                          string
	// RollbackAsk takes the version to go back to, RollbackFailed the reason.
	RollbackAsk, RollbackFailed string
}

func For(language string) Labels {
	if language == "es" {
		return Labels{
			OpenTyphon: "Abrir Typhon", Quit: "Salir",
			RecentGames: "Juegos recientes", Playing: "jugando", StopGame: "Detener",
			LibraryTask: "Biblioteca", DownloadsTask: "Descargas",
			AllFiles: "Todos los archivos", Executables: "Archivos ejecutables (*.exe)",
			TorrentTitle: "Selecciona un archivo torrent", Torrents: "Archivos torrent (*.torrent)",
			FeedTitle: "Selecciona un archivo de fuentes", Feeds: "Archivo de fuentes (*.json)",
			TargetFolder: "Selecciona la carpeta de destino",
			ThemeTitle:   "Selecciona un tema", Themes: "Archivo de tema (*.typhontheme, *.json)",
			ExportTheme: "Guardar tema", Theme: "Archivo de tema (*.typhontheme)",
			SkillFolder: "Selecciona la carpeta de habilidades",
			AvatarTitle: "Elige un avatar", AvatarImages: "Imágenes (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			CoverTitle: "Elige una portada de perfil", CoverImages: "Imágenes (*.png, *.jpg, *.jpeg, *.webp)",
			ChatImageTitle: "Elige una imagen para el chat", ChatImages: "Imágenes (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			RollbackTitle:  "Typhon",
			RollbackAsk:    "Typhon no pudo iniciarse dos veces seguidas.\n\n¿Volver a la versión %s? Los datos modificados tras la actualización volverán a su estado anterior.",
			RollbackFailed: "No se pudo restaurar la versión anterior: %v",
		}
	}
	if language == "de" {
		return Labels{
			OpenTyphon: "Typhon öffnen", Quit: "Beenden",
			RecentGames: "Zuletzt gespielt", Playing: "läuft", StopGame: "Beenden",
			LibraryTask: "Bibliothek", DownloadsTask: "Downloads",
			AllFiles: "Alle Dateien", Executables: "Ausführbare Dateien (*.exe)",
			TorrentTitle: "Torrent-Datei auswählen", Torrents: "Torrent-Dateien (*.torrent)",
			FeedTitle: "Quelldatei auswählen", Feeds: "Quelldatei (*.json)",
			TargetFolder: "Zielordner auswählen",
			ThemeTitle:   "Design auswählen", Themes: "Designdatei (*.typhontheme, *.json)",
			ExportTheme: "Design speichern", Theme: "Designdatei (*.typhontheme)",
			SkillFolder: "Ordner mit Fähigkeiten auswählen",
			AvatarTitle: "Avatar auswählen", AvatarImages: "Bilder (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			CoverTitle: "Profilbanner auswählen", CoverImages: "Bilder (*.png, *.jpg, *.jpeg, *.webp)",
			ChatImageTitle: "Chatbild auswählen", ChatImages: "Bilder (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			RollbackTitle:  "Typhon",
			RollbackAsk:    "Typhon konnte zweimal in Folge nicht gestartet werden.\n\nZurück zu Version %s? Seit dem Update geänderte Daten werden auf den vorherigen Stand zurückgesetzt.",
			RollbackFailed: "Vorherige Version konnte nicht wiederhergestellt werden: %v",
		}
	}
	if language == "pt-BR" {
		return Labels{
			OpenTyphon: "Abrir o Typhon", Quit: "Sair",
			RecentGames: "Jogos recentes", Playing: "jogando", StopGame: "Parar",
			LibraryTask: "Biblioteca", DownloadsTask: "Downloads",
			AllFiles: "Todos os arquivos", Executables: "Arquivos executáveis (*.exe)",
			TorrentTitle: "Selecione um arquivo torrent", Torrents: "Arquivos torrent (*.torrent)",
			FeedTitle: "Selecione um arquivo de fonte", Feeds: "Arquivo de fonte (*.json)",
			TargetFolder: "Selecione a pasta de destino",
			ThemeTitle:   "Selecione um arquivo de tema", Themes: "Arquivo de tema (*.typhontheme, *.json)",
			ExportTheme: "Salvar tema", Theme: "Arquivo de tema (*.typhontheme)",
			SkillFolder: "Selecione a pasta de habilidades da IA",
			AvatarTitle: "Escolha um avatar", AvatarImages: "Imagens (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			CoverTitle: "Escolha uma capa para o perfil", CoverImages: "Imagens (*.png, *.jpg, *.jpeg, *.webp)",
			ChatImageTitle: "Escolha uma imagem para o chat", ChatImages: "Imagens (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			RollbackTitle:  "Typhon",
			RollbackAsk:    "O Typhon não iniciou em duas tentativas seguidas.\n\nVoltar para a versão %s? Os dados alterados após a atualização voltarão ao estado anterior.",
			RollbackFailed: "Não foi possível restaurar a versão anterior: %v",
		}
	}
	if language == "ru" {
		return Labels{
			OpenTyphon: "Открыть Typhon", Quit: "Выход",
			RecentGames: "Недавние игры", Playing: "играет", StopGame: "Остановить",
			LibraryTask: "Библиотека", DownloadsTask: "Загрузки",
			AllFiles: "Все файлы", Executables: "Исполняемые файлы (*.exe)",
			TorrentTitle: "Выберите торрент-файл", Torrents: "Торрент-файлы (*.torrent)",
			FeedTitle: "Выберите файл источника", Feeds: "Файл источника (*.json)",
			TargetFolder: "Выберите папку назначения",
			ThemeTitle:   "Выберите файл темы", Themes: "Файл темы (*.typhontheme, *.json)",
			ExportTheme: "Сохранить тему", Theme: "Файл темы (*.typhontheme)",
			SkillFolder: "Выберите папку скиллов ИИ",
			AvatarTitle: "Выберите аватар", AvatarImages: "Изображения (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			CoverTitle: "Выберите обложку профиля", CoverImages: "Изображения (*.png, *.jpg, *.jpeg, *.webp)",
			ChatImageTitle: "Выберите изображение для чата", ChatImages: "Изображения (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
			RollbackTitle:  "Typhon",
			RollbackAsk:    "Typhon не смог запуститься два раза подряд.\n\nВернуться на версию %s? Данные, изменённые после обновления, будут возвращены к состоянию до него.",
			RollbackFailed: "Не удалось вернуться на прежнюю версию: %v",
		}
	}
	return Labels{
		OpenTyphon: "Open Typhon", Quit: "Quit",
		RecentGames: "Recent games", Playing: "playing", StopGame: "Stop",
		LibraryTask: "Library", DownloadsTask: "Downloads",
		AllFiles: "All files", Executables: "Executable files (*.exe)",
		TorrentTitle: "Choose a torrent file", Torrents: "Torrent files (*.torrent)",
		FeedTitle: "Choose a source file", Feeds: "Source file (*.json)",
		TargetFolder: "Choose the destination folder",
		ThemeTitle:   "Choose a theme file", Themes: "Theme file (*.typhontheme, *.json)",
		ExportTheme: "Save theme", Theme: "Theme file (*.typhontheme)",
		SkillFolder: "Choose the AI skills folder",
		AvatarTitle: "Choose an avatar", AvatarImages: "Images (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
		CoverTitle: "Choose a profile cover", CoverImages: "Images (*.png, *.jpg, *.jpeg, *.webp)",
		ChatImageTitle: "Choose an image for the chat", ChatImages: "Images (*.png, *.jpg, *.jpeg, *.webp, *.gif)",
		RollbackTitle:  "Typhon",
		RollbackAsk:    "Typhon failed to start twice in a row.\n\nGo back to version %s? Data changed after the update will be returned to how it was before it.",
		RollbackFailed: "Could not go back to the previous version: %v",
	}
}
