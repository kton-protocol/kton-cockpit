package binaries

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kton.dev/plankton/core"
)

// Stat tells whether a registry moved without opening one record: its numbering (.seq: Epoch and MaxSeq)
// and Files, a digest over every object file's relative path, size, modification time and status-change
// time (ctime), each read by one stat. It is what a reader compares to skip a registry that did not move.
//
// It is not the kernel's position (core.Position, kton#233) and never stands in for one. The position's
// Held is a digest of the record keys the files hold, so computing it reads and parses every record, on
// every question, whether anything changed or not; and a Held counted by any rule but the registry's own
// kernel is unsound for what Held is for, detecting loss (kton-review 30.11.). A Stat carries no Held, is
// compared only with another Stat, and the index stores it beside the full position, never as one.
//
// Why a Stat moves whenever the records do: every record or material file lives under objects/. A record
// added is a new path (plankton) or a longer file (nekton appends a line); a file removed drops a path; a
// renumbering or a new epoch moves .seq; and any write to a file moves its ctime, which, unlike the
// modification time, no unprivileged call can set back (utimes itself moves it). So a line overwritten
// with junk of the same length and its modification time reset (touch -d) still moves the Stat, where the
// kernel's Objects (path, size, mtime) does not (kton-review F1 on #322): the registry then goes to the full
// read, whose Held through the kernel finds the loss. Where the platform gives no ctime (ctimeOf reports
// none), ReadStat is the full position instead, Held included, which is what a reader compared before.
//
// A ctime is only as fine as the clock the file system stamps it with (on Linux the coarse kernel clock,
// milliseconds apart), so a second write in the same tick as the first keeps it: git's "racily clean"
// entry. As git does, a Stat read while any file's ctime is within RacyWindow of the time it was read is
// Racy; ReadStat then waits the window out and reads again. Once it has passed, a later write can only get
// a later ctime, so a Stat read then is safe to keep. One still Racy (a registry written all the while) is
// never taken as "unmoved" nor kept to compare with later. The ctime is compared with this machine's
// clock: a file system stamped by another machine whose clock lags by more than the window is outside it.
type Stat struct {
	Epoch  string `json:"epoch"`
	MaxSeq int    `json:"maxSeq"`
	Files  string `json:"files"`
	Racy   bool   `json:"racy,omitempty"`
}

// RacyWindow is how recent a file's ctime makes a Stat Racy: above the tick of the clocks file systems stamp
// ctime with (Linux's coarse clock, at most 10 ms; Windows' system time, at most 15.6 ms), and short enough
// that waiting it out costs a reader of a registry written just now no more than that.
var RacyWindow = 50 * time.Millisecond

// String is the Stat as the index stores it.
func (s Stat) String() string { b, _ := json.Marshal(s); return string(b) }

// ReadStat reads dir's Stat. A directory without objects/ or .seq is an empty registry, not an error.
//
// A Stat that comes out Racy is read again once the window after its newest ctime has passed (at most
// RacyWindow later, and only for a registry written that recently); a registry written all the while is
// returned Racy after a few tries, and its reader reads it in full.
func ReadStat(dir string) (Stat, error) {
	if !haveCtime {
		return fullStat(dir)
	}
	for try := 0; ; try++ {
		s, newest, err := readStat(dir)
		if err != nil || !s.Racy || try == 3 {
			return s, err
		}
		// Never longer than the window: a ctime ahead of this clock (another machine's) is waited for no longer.
		time.Sleep(min(time.Until(time.Unix(0, newest).Add(RacyWindow)), RacyWindow) + time.Millisecond)
	}
}

// readStat reads dir's Stat once, and the newest ctime among its files.
func readStat(dir string) (Stat, int64, error) {
	var s Stat
	if b, err := os.ReadFile(filepath.Join(dir, ".seq")); err == nil {
		// The two fields the kernel's position reads (core.ReadPositionWith): the numbering's epoch, and
		// next-1 as the highest position handed out. Read directly, as the kernel does: ReadSeqMap would
		// invent an epoch for a file without one.
		var m struct {
			Epoch string `json:"epoch"`
			Next  int    `json:"next"`
		}
		if json.Unmarshal(b, &m) == nil {
			s.Epoch = m.Epoch
			if m.Next > 1 {
				s.MaxSeq = m.Next - 1
			}
		} else {
			// Not readable as a numbering: its bytes are the stat, so any change to it moves it.
			s.Epoch = "unparsed:" + core.HashBytes(b)
		}
	} else if !os.IsNotExist(err) {
		return Stat{}, 0, err
	}
	objects := filepath.Join(dir, "objects")
	var lines []string
	var newest int64 // the latest ctime seen
	err := filepath.WalkDir(objects, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == objects {
				return fs.SkipAll
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(objects, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".format" {
			return nil
		}
		// Every other file counts, as in the kernel's position: Open reads a record whatever its name, and a
		// symlink by its target (os.Stat follows it); a dangling one is still a fact about the tree.
		info, err := os.Stat(path)
		if err != nil {
			lines = append(lines, rel+"\x00dangling")
			return nil
		}
		ctime, _ := ctimeOf(info)
		newest = max(newest, ctime)
		lines = append(lines, fmt.Sprintf("%s\x00%d\x00%d\x00%d", rel, info.Size(), info.ModTime().UnixNano(), ctime))
		return nil
	})
	if err != nil {
		return Stat{}, 0, err
	}
	if newest > time.Now().Add(-RacyWindow).UnixNano() {
		s.Racy = true
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	s.Files = "sha256:" + hex.EncodeToString(sum[:])
	return s, newest, nil
}

// fullStat is the Stat where no ctime is to be had: the kernel's full position, its Held (which reads the
// records) included, so a reader compares there what it compared before there was a Stat.
func fullStat(dir string) (Stat, error) {
	p, err := core.ReadPosition(dir)
	if err != nil {
		return Stat{}, err
	}
	return Stat{Epoch: p.Epoch, MaxSeq: p.MaxSeq, Files: core.HashBytes([]byte(p.Objects + "\x00" + p.Held))}, nil
}
