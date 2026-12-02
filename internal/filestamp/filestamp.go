// Package filestamp fingerprints files and directory trees from their metadata alone: what a cache
// keys on to tell, without reading the bytes, that nothing it computed from them can have changed.
//
// A stamp covers the name, type, size, modification time and, where the system keeps one, the change
// time of every file. The change time is set by the system on every write and cannot be set back by
// the writer, so bytes rewritten to the same size with the modification time restored still change
// the stamp. Where no change time is available, such a rewrite is not seen.
//
// File systems keep these times at a coarse tick (a few milliseconds on Linux, two seconds on FAT), so a
// file written, stamped and written again within one tick keeps its stamp. A stamp is therefore only
// fit for a cache once the file has settled: Settled is false while its modification or change time is
// within Settle of now (git's "racily clean" rule), and a cache stores nothing under an unsettled stamp.
package filestamp

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// File is the stamp of one file, following a symbolic link to what it names.
type File struct {
	Size    int64
	ModTime int64 // nanoseconds
	Change  int64 // nanoseconds; 0 where the system keeps no change time
	Mode    fs.FileMode
}

// changeTime is the system's change time of a file, 0 where it keeps none. A variable so a test can take
// it away, as on Windows.
var changeTime = sysChangeTime

// Sound reports whether f can show every rewrite: it has a change time. Without one (Windows), bytes
// rewritten to the same size with the modification time set back keep the stamp, so a cache must not
// trust it and checks every time, as without a cache (kton-review F1 on #323).
func (f File) Sound() bool { return f.Change != 0 }

// Settle is how long after its last write a file's stamp is not trusted to change on the next write.
// Tests that count cache hits on files they have just written set it to 0 and restore it.
var Settle = 2 * time.Second

// Settled reports whether f was last written more than Settle ago.
func (f File) Settled() bool {
	last := max(f.ModTime, f.Change)
	return last < time.Now().Add(-Settle).UnixNano()
}

// Stat stamps the file at path.
func Stat(path string) (File, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	return Of(fi), nil
}

// Of stamps a file from what os.Stat or os.Lstat returned for it.
func Of(fi fs.FileInfo) File {
	return File{Size: fi.Size(), ModTime: fi.ModTime().UnixNano(), Change: changeTime(fi), Mode: fi.Mode()}
}

// String is the stamp as text, for a key made of several.
func (f File) String() string {
	return fmt.Sprintf("%d/%d/%d/%o", f.Size, f.ModTime, f.Change, uint32(f.Mode))
}

func (f File) write(h hash.Hash) {
	var b [32]byte
	binary.LittleEndian.PutUint64(b[0:], uint64(f.Size))
	binary.LittleEndian.PutUint64(b[8:], uint64(f.ModTime))
	binary.LittleEndian.PutUint64(b[16:], uint64(f.Change))
	binary.LittleEndian.PutUint64(b[24:], uint64(f.Mode))
	h.Write(b[:])
}

// Tree stamps every entry under root, root included: its relative path and its stamp. ok is false when
// the tree cannot be stamped soundly — an entry cannot be read, one is a symbolic link, whose target can
// change without anything under root changing, one has no change time (File.Sound), or one has not
// settled — and then the stamp must not be
// used as a cache key.
func Tree(root string) (stamp string, ok bool) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return errUnsound
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		st := Of(fi)
		if !st.Sound() || !st.Settled() {
			return errUnsound
		}
		rel, _ := filepath.Rel(root, path)
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(rel)))
		h.Write(n[:])
		h.Write([]byte(rel))
		st.write(h)
		return nil
	})
	if err != nil {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

type unsound struct{}

func (unsound) Error() string {
	return "a symbolic link, a file without a change time, or one not yet settled"
}

var errUnsound error = unsound{}
