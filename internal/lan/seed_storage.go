package lan

import (
	"context"
	"io/fs"
	"slices"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/metainfo"
	tstorage "github.com/anacrolix/torrent/storage"
)

// Opening the file backend normally recreates every zero-length file with
// O_TRUNC. A saved share may be older than the game's current files.
type seedStorage struct {
	tstorage.ClientImplCloser
	completion tstorage.PieceCompletion
}

func (s seedStorage) OpenTorrent(ctx context.Context, info *metainfo.Info, hash metainfo.Hash) (tstorage.TorrentImpl, error) {
	// Typhon shares are v1 directory torrents. Empty files occupy no bytes
	// in that layout. Keep them in the published metadata for receivers.
	if info == nil || info.HasV2() {
		return tstorage.TorrentImpl{}, errUnsafeTorrentPaths
	}
	data := *info
	data.Files = slices.DeleteFunc(slices.Clone(info.Files), func(f metainfo.FileInfo) bool { return f.Length == 0 })
	if len(data.Files) == 0 {
		return tstorage.TorrentImpl{}, errUnsafeTorrentPaths
	}
	files, err := tstorage.NewClient(s.ClientImplCloser).OpenTorrent(ctx, &data, hash)
	if err != nil {
		return tstorage.TorrentImpl{}, err
	}
	piece := func(p metainfo.Piece) tstorage.PieceImpl {
		return seedPiece{
			PieceImpl:  files.PieceWithHash(data.Piece(p.Index()), g.None[[]byte]()),
			key:        metainfo.PieceKey{InfoHash: hash, Index: p.Index()},
			completion: s.completion,
		}
	}
	return tstorage.TorrentImpl{Piece: piece, Close: files.Close}, nil
}

// Only expose the bounded ReaderAt for hashing. The file backend's WriterTo
// reads past interior pieces and its completion callbacks try to flush .part
// files. A seed has no staging files and only tracks verification in memory.
type seedPiece struct {
	tstorage.PieceImpl
	key        metainfo.PieceKey
	completion tstorage.PieceCompletion
}

func (p seedPiece) WriteAt([]byte, int64) (int, error) { return 0, fs.ErrPermission }
func (p seedPiece) MarkComplete() error                { return p.completion.Set(p.key, true) }
func (p seedPiece) MarkNotComplete() error             { return p.completion.Set(p.key, false) }
