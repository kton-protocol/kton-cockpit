package watch

// Watched (MH 18.11.: "we need more control over what is watched and which sessions to keep"): the
// folders the recorder records, and the sessions kept whatever their age.
//
//   - Folders: a session is stored when the directory its first command ran in (or, for an R
//     console, its project) lies in one of them, or when its log names one of them: a terminal opened
//     at home that went into the project. Without the file, everything is recorded, as before.
//   - The same folders go to HashFile, colon-separated: the shim reads them from there when
//     KTON_TRACE_HASH is "@<HashFile>", so a folder added or removed counts for the next process,
//     without changing any editor setting.
//   - Keep: session ids `ktonwatch prune` and -max-age leave alone (the person pinned them, or
//     published from them).
//
// It lives in <store>/watched/watched.json: not *.json beside the sessions, those are read as sessions.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Watched struct {
	File     string `json:"-"` // <store>/watched/watched.json
	HashFile string `json:"-"` // the shim's prefix file; "" writes none

	mu      sync.Mutex
	set     bool     // the file exists: Folders rule; without it everything is recorded
	seen    fileMark // the file as last read or written: another process's change (record on) is read again
	Folders []string `json:"folders"`
	Keep    []string `json:"keep"`
}

// OpenWatched reads the list; a missing or unreadable file means "everything", as before.
func OpenWatched(store, hashFile string) *Watched {
	w := &Watched{File: filepath.Join(store, "watched", "watched.json"), HashFile: hashFile}
	w.load()
	return w
}

// WatchedIn is the list ktonwatch serve keeps with its default flags, under the user's cache folder (cache:
// os.UserCacheDir): <cache>/kton-cockpit/observations for the store, <cache>/kton-cockpit/watched for the shim's
// file (what `cockpit recorder env` and the editor settings name in KTON_TRACE_HASH=@…). `cockpit recorder record on` adds a
// project to it, whether ktonwatch runs or not: a running one reads the file again (refresh).
func WatchedIn(cache string) *Watched {
	d := filepath.Join(cache, "kton-cockpit")
	return OpenWatched(filepath.Join(d, "observations"), filepath.Join(d, "watched"))
}

// fileMark is what tells a changed file: its modification time and size.
type fileMark struct {
	mod  time.Time
	size int64
	ok   bool
}

func markOf(path string) fileMark {
	fi, err := os.Stat(path)
	if err != nil {
		return fileMark{}
	}
	return fileMark{fi.ModTime(), fi.Size(), true}
}

// load reads the file as it is now (the caller holds mu, or nobody else has w yet).
func (w *Watched) load() {
	w.seen = markOf(w.File)
	w.set, w.Folders, w.Keep = false, nil, nil
	var in struct {
		Folders []string `json:"folders"`
		Keep    []string `json:"keep"`
	}
	if b, err := os.ReadFile(w.File); err == nil && json.Unmarshal(b, &in) == nil {
		w.set, w.Folders, w.Keep = true, in.Folders, in.Keep
		for i, f := range w.Folders {
			w.Folders[i] = filepath.Clean(f)
		}
	}
}

// refresh reads the file again when another process changed it since (record on writes it while ktonwatch
// runs, and ktonwatch decides by the list in memory). The caller holds mu.
func (w *Watched) refresh() {
	if m := markOf(w.File); m != w.seen {
		w.load()
	}
}

// Has: is folder itself in the list (not only under one of its folders).
func (w *Watched) Has(folder string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refresh()
	folder = filepath.Clean(folder)
	for _, f := range w.Folders {
		if f == folder {
			return w.set
		}
	}
	return false
}

// WatchedState is what the API reports.
type WatchedState struct {
	Set     bool     `json:"set"` // false: no list yet, everything is recorded
	Folders []string `json:"folders"`
	Keep    []string `json:"keep"`
}

func (w *Watched) State() WatchedState {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refresh()
	return WatchedState{Set: w.set, Folders: append([]string{}, w.Folders...), Keep: append([]string{}, w.Keep...)}
}

func inFolder(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }

// Covers: is a path in a watched folder (always, without a list)
func (w *Watched) Covers(p string) bool {
	if w == nil {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refresh()
	if !w.set {
		return true
	}
	p = filepath.Clean(p)
	for _, f := range w.Folders {
		if inFolder(p, f) {
			return true
		}
	}
	return false
}

// Kept: did the person keep this session
func (w *Watched) Kept(id string) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refresh()
	for _, k := range w.Keep {
		if k == id {
			return true
		}
	}
	return false
}

// Wanted: should a session be stored, by where it ran (s.Where, else its project) or because it is kept.
// A session not yet placed is wanted until it is.
func (w *Watched) Wanted(s *Session) bool {
	if w == nil || !w.State().Set || w.Kept(s.ID) {
		return true
	}
	where := s.Where
	if where == "" {
		where = s.Project
	}
	if where == "" {
		return !s.Closed
	}
	return w.Covers(where)
}

// Names says whether the log at path names a watched folder or something in one, or one that was watched when the log
// began: its header lists those (hash=), and record off since then takes nothing back. It decides whether the log of an
// ended session is deleted, so one that cannot be read counts as naming one.
func (w *Watched) Names(path string) bool {
	if w == nil {
		return true
	}
	var folders [][]byte
	add := func(f string) {
		folders = append(folders, []byte(Escape(f)))
		if real, err := filepath.EvalSymlinks(f); err == nil && real != f {
			folders = append(folders, []byte(Escape(real)))
		}
	}
	for _, f := range w.State().Folders {
		add(f)
	}
	fh, err := os.Open(path)
	if err != nil {
		return !os.IsNotExist(err)
	}
	defer fh.Close()
	r := bufio.NewReaderSize(fh, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.HasPrefix(line, []byte("#")) {
			_, then, _ := strings.Cut(strings.TrimRight(string(line), "\r\n"), "\thash=")
			for _, f := range strings.Split(then, ":") {
				if filepath.IsAbs(f) {
					add(filepath.Clean(f))
				}
			}
		} else if slices.ContainsFunc(folders, func(f []byte) bool { return namesFolder(line, f) }) {
			return true
		}
		if err != nil {
			return err != io.EOF
		}
	}
}

// namesFolder says whether line names folder, not only one whose name begins the same (trial-2, trial).
func namesFolder(line, folder []byte) bool {
	for {
		_, after, ok := bytes.Cut(line, folder)
		if !ok {
			return false
		}
		if len(after) == 0 {
			return true
		}
		c := after[0]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c >= 0x80) {
			return true
		}
		line = after
	}
}

// MaxFolderList is how long the list for the shim may be, in bytes: it reads no more (HASH_LIST in ktontrace.c).
const MaxFolderList = 65535

// SetFolder adds (on) or removes a folder, makes the list rule from now on, and writes the files. A list the shim would
// not read to its end is refused: a folder past it would not be recorded, without a word.
func (w *Watched) SetFolder(folder string, on bool) error {
	folder = filepath.Clean(folder)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refresh()
	out := []string{}
	for _, f := range w.Folders {
		if f != folder {
			out = append(out, f)
		}
	}
	if on {
		out = append(out, folder)
	}
	sort.Strings(out)
	if n := len(strings.Join(out, ":")) + 1; on && n > MaxFolderList {
		return fmt.Errorf("the list of recorded folders is full (%d folders, %d of %d bytes): take finished projects off it with `cockpit recorder record off` there", len(out), n, MaxFolderList)
	}
	w.Folders, w.set = out, true
	return w.save()
}

// SetKeep keeps a session (on) or lets it go.
func (w *Watched) SetKeep(id string, on bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refresh()
	out := []string{}
	for _, k := range w.Keep {
		if k != id {
			out = append(out, k)
		}
	}
	if on {
		out = append(out, id)
	}
	sort.Strings(out)
	w.Keep = out
	return w.save()
}

func (w *Watched) save() error {
	if err := os.MkdirAll(filepath.Dir(w.File), 0o755); err != nil {
		return err
	}
	if w.Folders == nil {
		w.Folders = []string{}
	}
	if w.Keep == nil {
		w.Keep = []string{}
	}
	b, _ := json.MarshalIndent(w, "", " ")
	if err := writeAtomic(w.File, append(b, '\n')); err != nil {
		return err
	}
	w.seen = markOf(w.File)
	if w.set && w.HashFile != "" {
		return writeAtomic(w.HashFile, []byte(strings.Join(w.Folders, ":")+"\n"))
	}
	return nil
}

// writeAtomic writes through a temporary file of its own beside path, so two processes writing at once
// (ktonwatch and record on) never interleave in one file.
func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
