package download

import (
	"slices"
	"time"
)

type Status string

const (
	StatusQueued      Status = "queued"
	StatusMetadata    Status = "metadata"
	StatusDownloading Status = "downloading"
	StatusPaused      Status = "paused"
	StatusVerifying   Status = "verifying"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
)

type Type string

const TypeTorrent Type = "torrent"

type Purpose string

const (
	PurposeRelease Purpose = ""
	PurposeUpdate  Purpose = "update"
	PurposeRepair  Purpose = "repair"
)

type Origin struct {
	ReleaseID         string     `json:"releaseId,omitempty"`
	SourceID          string     `json:"sourceId,omitempty"`
	DistributionID    string     `json:"distributionId,omitempty"`
	ReleaseUploadedAt *time.Time `json:"releaseUploadedAt,omitempty"`
	GameID            string     `json:"gameId,omitempty"`
	Version           string     `json:"version,omitempty"`
	Purpose           Purpose    `json:"purpose,omitempty"`
	UpdatePlanID      string     `json:"updatePlanId,omitempty"`
	LibraryID         string     `json:"libraryId,omitempty"`

	// AutoInstall is a pointer because it has to outlive the global setting:
	// the download starts now and finishes hours later, and the choice made in
	// the dialog must survive the user flipping the setting in between. Nil
	// means the setting decides.
	AutoInstall *bool `json:"autoInstall,omitempty"`
	// ElevateAhead is consumed the moment the download starts, so it needs no
	// third state.
	ElevateAhead bool `json:"elevateAhead,omitempty"`

	// Platform marks the download as a console image and has to outlive it the
	// same way: the install starts by itself hours later. Title and Cover are
	// what the card gets, and a torrent name is no title.
	Platform string `json:"platform,omitempty"`
	Title    string `json:"title,omitempty"`
	Cover    string `json:"cover,omitempty"`
}

type FileState struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Selected  bool   `json:"selected"`
	BytesDone int64  `json:"bytesDone"`
}

// A legacy record without cached metainfo has no proof of the type
// of its root. Only a known directory may be removed recursively.
type payloadKind string

const (
	payloadFile      payloadKind = "file"
	payloadDirectory payloadKind = "directory"
)

func (k payloadKind) known() bool { return k == payloadFile || k == payloadDirectory }

type Download struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Type          Type        `json:"type"`
	Source        string      `json:"source"`
	InfoHash      string      `json:"infoHash"`
	Destination   string      `json:"destination"`
	Status        Status      `json:"status"`
	Progress      float64     `json:"progress"`
	Downloaded    int64       `json:"downloaded"`
	Total         int64       `json:"total"`
	DownloadSpeed int64       `json:"downloadSpeed"`
	UploadSpeed   int64       `json:"uploadSpeed"`
	ETASeconds    int64       `json:"etaSeconds"`
	Seeders       int         `json:"seeders"`
	Peers         int         `json:"peers"`
	Files         []FileState `json:"files"`
	Seeding       bool        `json:"seeding"`
	Flat          bool        `json:"flat,omitempty"`
	InPlace       bool        `json:"inPlace,omitempty"`
	Origin        Origin      `json:"origin"`
	AddedAt       time.Time   `json:"addedAt"`
	CompletedAt   *time.Time  `json:"completedAt"`
	Error         string      `json:"error"`
	Stalled       bool        `json:"stalled"`
	StalledSince  *time.Time  `json:"stalledSince,omitempty"`

	// IgnoreSchedule lets this download run outside the schedule windows. It
	// ends with the download: completeLocked clears it.
	IgnoreSchedule bool `json:"ignoreSchedule"`

	// ImageAttempted is set once the install of a console image was started or
	// refused. A finished image with no install record then means the launcher
	// died in between, not that the user dismissed the record, and only the
	// first of the two may start the install on the next run.
	ImageAttempted bool `json:"imageAttempted,omitempty"`

	// heldSelection is the selection a stored record named while the torrent's
	// file list is not known (no cached torrent yet). It is written back as it
	// is and applied once the list arrives; nil means the record named none.
	heldSelection []int

	// Metadata and verification temporarily hide a manual pause in the UI.
	// A save or client replacement during that work must keep the pause.
	restorePaused bool

	// deleting is set while DeleteData decides whether the data may go.
	deleting bool

	// root is the folder below Destination that the torrent writes its files
	// into: the name the torrent itself carries. Name is only the title the
	// download is shown under, and AddTask takes it from a feed.
	root string

	// Only a single-file torrent writes a .part next to the root. A
	// directory torrent keeps every partial file inside the directory.
	rootKind payloadKind
}

type TorrentInfo struct {
	InfoHash   string      `json:"infoHash"`
	Name       string      `json:"name"`
	TotalBytes int64       `json:"totalBytes"`
	Files      []FileState `json:"files"`
}

type RemovedEvent struct {
	ID string `json:"id"`
}

// ReorderedEvent lists every download in the manager's order after the queue
// was rearranged, so the window can sort the list it holds without asking for
// it again.
type ReorderedEvent struct {
	IDs []string `json:"ids"`
}

func occupiesSlot(s Status) bool {
	return s == StatusDownloading || s == StatusVerifying || s == StatusMetadata
}

// ProgressUpdate carries only the fields a running download changes on every
// tick — never Files, which stays fixed from the moment a download starts
// until it is re-added or its selection changes. sample() emits this instead
// of a full snapshot on every ordinary tick so that a torrent with tens of
// thousands of files does not re-serialize its whole file list four times a
// second; the full snapshot (with Files) still goes out on add, on file-list
// changes and on completion through the existing EventUpdated/EventAdded/
// EventCompleted events.
type ProgressUpdate struct {
	ID            string     `json:"id"`
	Status        Status     `json:"status"`
	Progress      float64    `json:"progress"`
	Downloaded    int64      `json:"downloaded"`
	DownloadSpeed int64      `json:"downloadSpeed"`
	UploadSpeed   int64      `json:"uploadSpeed"`
	ETASeconds    int64      `json:"etaSeconds"`
	Seeders       int        `json:"seeders"`
	Peers         int        `json:"peers"`
	Stalled       bool       `json:"stalled"`
	StalledSince  *time.Time `json:"stalledSince,omitempty"`
}

func progressOf(d *Download) ProgressUpdate {
	p := ProgressUpdate{
		ID:            d.ID,
		Status:        d.Status,
		Progress:      d.Progress,
		Downloaded:    d.Downloaded,
		DownloadSpeed: d.DownloadSpeed,
		UploadSpeed:   d.UploadSpeed,
		ETASeconds:    d.ETASeconds,
		Seeders:       d.Seeders,
		Peers:         d.Peers,
		Stalled:       d.Stalled,
	}
	if d.StalledSince != nil {
		at := *d.StalledSince
		p.StalledSince = &at
	}
	return p
}

func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func snapshotOrigin(origin Origin) Origin {
	origin.ReleaseUploadedAt = copyPointer(origin.ReleaseUploadedAt)
	origin.AutoInstall = copyPointer(origin.AutoInstall)
	return origin
}

func snapshot(d *Download) Download {
	out := *d
	out.Files = make([]FileState, len(d.Files))
	copy(out.Files, d.Files)
	out.heldSelection = slices.Clone(d.heldSelection)
	out.Origin = snapshotOrigin(d.Origin)
	out.CompletedAt = copyPointer(d.CompletedAt)
	out.StalledSince = copyPointer(d.StalledSince)
	return out
}

func selectionOf(d *Download) []bool {
	selected := make([]bool, len(d.Files))
	for i := range d.Files {
		selected[i] = d.Files[i].Selected
	}
	return selected
}

func selectedIndices(d *Download) []int {
	indices := make([]int, 0, len(d.Files))
	for i := range d.Files {
		if d.Files[i].Selected {
			indices = append(indices, i)
		}
	}
	return indices
}

// selectionRecord is what a save writes as the selection. With the file list
// unknown the list cannot be derived, and writing it empty would turn a chosen
// subset into "nothing" on the next load, so the held one is written back.
func selectionRecord(d *Download) []int {
	if len(d.Files) == 0 {
		return slices.Clone(d.heldSelection)
	}
	return selectedIndices(d)
}

func selectedTotal(files []FileState) int64 {
	var total int64
	for _, f := range files {
		if f.Selected {
			total += f.Size
		}
	}
	return total
}

func ratio(done, total int64) float64 {
	if total <= 0 {
		return 0
	}
	if done >= total {
		return 1
	}
	return float64(done) / float64(total)
}
