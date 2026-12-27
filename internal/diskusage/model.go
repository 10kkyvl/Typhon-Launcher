package diskusage

import (
	"errors"
	"time"

	"typhon/internal/uierr"
)

const (
	KindInstallPartial  = "install_partial"
	KindDownloadPart    = "download_part"
	KindRelocateStaging = "relocate_staging"
	KindUpdateStaging   = "update_staging"
	KindUpdatePrevious  = "update_previous"
	KindUpdateReplaced  = "update_replaced"
	KindDownloadOrphan  = "download_orphan"
	// The copies a move left (relocate.OrphanedCopies), by which folder of
	// the move each is.
	KindRelocateCopyStaging = "relocate_copy_staging"
	KindRelocateCopyTarget  = "relocate_copy_target"
	KindRelocateCopySource  = "relocate_copy_source"
	// KindRemoval is a game folder a removal renamed to <dir>.removing[-N]
	// before deleting it.
	KindRemoval = "removal"
)

type GameUsage struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	InstallDir  string     `json:"installDir"`
	SizeBytes   int64      `json:"sizeBytes"`
	SizeUnknown bool       `json:"sizeUnknown"`
	Missing     bool       `json:"missing"`
	Linked      bool       `json:"linked"`
	External    bool       `json:"external"`
	LastPlayed  *time.Time `json:"lastPlayed"`
	InstalledAt time.Time  `json:"installedAt"`
	Running     bool       `json:"running"`
	Busy        bool       `json:"busy"`

	counted string
}

type DownloadUsage struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Root        string `json:"root"`
	SizeBytes   int64  `json:"sizeBytes"`
	SizeUnknown bool   `json:"sizeUnknown"`
	Missing     bool   `json:"missing"`
	Seeding     bool   `json:"seeding"`
	Installed   bool   `json:"installed"`
	GameID      string `json:"gameId"`
	Referenced  bool   `json:"referenced"`
	Reason      string `json:"reason"`
	ReasonCode  string `json:"reasonCode"`

	counted string
}

// Leftover is a folder or file the launcher left. GameID and Title name the
// game a move's copy is of; they are empty for the other kinds.
type Leftover struct {
	Path        string `json:"path"`
	Kind        string `json:"kind"`
	GameID      string `json:"gameId,omitempty"`
	Title       string `json:"title,omitempty"`
	SizeBytes   int64  `json:"sizeBytes"`
	SizeUnknown bool   `json:"sizeUnknown"`
	Deletable   bool   `json:"deletable"`
	Reason      string `json:"reason"`
	ReasonCode  string `json:"reasonCode"`

	counted string
}

// GroupUsage is a game's screenshots or save snapshots. Title comes from the
// library card, or from the record the library keeps of a removed game; when
// nothing knows the game, Title is empty and TitleUnknown says so.
type GroupUsage struct {
	Selection    string `json:"selection"`
	GameID       string `json:"gameId"`
	Title        string `json:"title"`
	TitleUnknown bool   `json:"titleUnknown"`
	InLibrary    bool   `json:"inLibrary"`
	Count        int    `json:"count"`
	SizeBytes    int64  `json:"sizeBytes"`
	SizeUnknown  bool   `json:"sizeUnknown"`
}

// GroupDelete is what deleting a whole group did with the items the last scan
// counted in it: deleted, already gone, or still on disk (failed). Code is
// empty when nothing failed and DeletePartial when something did.
type GroupDelete struct {
	Deleted int    `json:"deleted"`
	Gone    int    `json:"gone"`
	Failed  int    `json:"failed"`
	Code    string `json:"code"`
}

// DeletePartial: some items of a group could not be deleted; GroupDelete
// carries how many went and how many did not.
const DeletePartial = "diskusage.delete_partial"

type Totals struct {
	GamesBytes       int64 `json:"gamesBytes"`
	DownloadsBytes   int64 `json:"downloadsBytes"`
	LeftoversBytes   int64 `json:"leftoversBytes"`
	ScreenshotsBytes int64 `json:"screenshotsBytes"`
	SnapshotsBytes   int64 `json:"snapshotsBytes"`
	TotalBytes       int64 `json:"totalBytes"`
	ReclaimableBytes int64 `json:"reclaimableBytes"`
	UnknownSizes     bool  `json:"unknownSizes"`
}

// Warning is a part of the scan that failed. The rest of the report is still
// true; the part named here is missing from it rather than shown as empty.
// Code is the warning code; Message is the cause as Go wrote it, for logs.
type Warning struct {
	Area    string `json:"area"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Report struct {
	Games       []GameUsage     `json:"games"`
	Downloads   []DownloadUsage `json:"downloads"`
	Leftovers   []Leftover      `json:"leftovers"`
	Screenshots []GroupUsage    `json:"screenshots"`
	Snapshots   []GroupUsage    `json:"snapshots"`
	Warnings    []Warning       `json:"warnings"`
	Totals      Totals          `json:"totals"`
	ScannedAt   time.Time       `json:"scannedAt"`
}

var (
	errNotStarted    = uierr.New("diskusage.not_started", "служба учёта места не запущена")
	errReportChanged = uierr.New("diskusage.report_changed", "состав группы изменился, проверьте новый отчёт")
	errNotScanned    = uierr.New("diskusage.not_scanned", "этого объекта нет в последнем отчёте, обновите его")
	errNotDeletable  = uierr.New("diskusage.not_deletable", "этот объект удалять нельзя")
	errUnsafePath    = uierr.New("diskusage.unsafe_path", "путь ведёт за пределы папок лаунчера или является ссылкой")
	errEmptyGameID   = uierr.New("diskusage.no_game", "не указана игра")
	errScanCancelled = uierr.New("diskusage.scan_cancelled", "подсчёт места отменён")
	errMissingPort   = errors.New("diskusage: every dependency is required")
	errNoSettingsSrc = errors.New("diskusage: settings source is required")
)

func (r Report) clone() Report {
	out := r
	out.Games = append([]GameUsage(nil), r.Games...)
	out.Downloads = append([]DownloadUsage(nil), r.Downloads...)
	out.Leftovers = append([]Leftover(nil), r.Leftovers...)
	out.Screenshots = append([]GroupUsage(nil), r.Screenshots...)
	out.Snapshots = append([]GroupUsage(nil), r.Snapshots...)
	out.Warnings = append([]Warning(nil), r.Warnings...)
	return out
}

// recount sums the sections. Each byte is counted once, in the innermost row
// that holds it (ownBytes); the rows keep the sizes of their own folders.
func (r *Report) recount() {
	rows := make([]countedRow, 0, len(r.Games)+len(r.Leftovers)+len(r.Downloads))
	for _, g := range r.Games {
		rows = append(rows, countedRow{path: g.counted, rank: rankGame, size: g.SizeBytes})
	}
	for _, l := range r.Leftovers {
		rows = append(rows, countedRow{path: l.counted, rank: rankLeftover, size: l.SizeBytes})
	}
	for _, d := range r.Downloads {
		rows = append(rows, countedRow{path: d.counted, rank: rankDownload, size: d.SizeBytes})
	}
	own := ownBytes(rows)
	var t Totals
	next := 0
	for _, g := range r.Games {
		t.GamesBytes += own[next]
		next++
		t.UnknownSizes = t.UnknownSizes || g.SizeUnknown
	}
	for _, l := range r.Leftovers {
		t.LeftoversBytes += own[next]
		t.UnknownSizes = t.UnknownSizes || l.SizeUnknown
		if l.Deletable {
			t.ReclaimableBytes += own[next]
		}
		next++
	}
	for _, d := range r.Downloads {
		t.DownloadsBytes += own[next]
		t.UnknownSizes = t.UnknownSizes || d.SizeUnknown
		if !d.Referenced {
			t.ReclaimableBytes += own[next]
		}
		next++
	}
	for _, g := range r.Screenshots {
		t.ScreenshotsBytes += g.SizeBytes
		t.UnknownSizes = t.UnknownSizes || g.SizeUnknown
	}
	for _, g := range r.Snapshots {
		t.SnapshotsBytes += g.SizeBytes
		t.UnknownSizes = t.UnknownSizes || g.SizeUnknown
	}
	t.TotalBytes = t.GamesBytes + t.DownloadsBytes + t.LeftoversBytes + t.ScreenshotsBytes + t.SnapshotsBytes
	r.Totals = t
}
