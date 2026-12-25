package recordermod

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// entry is one line of the check-out manifest, .kton/local/checkouts.json: one file this checkout took
// from a published step. The manifest is this checkout's own and never shared (.kton/local/).
type entry struct {
	Path    string `json:"path"`    // repo-relative
	Step    string `json:"step"`    // the step the file came from: the backend's (an improve step), in git the foton
	Version string `json:"version"` // the foton (the record) the file came from
	Hash    string `json:"hash"`    // the bytes the foton records, and so the bytes written
	When    string `json:"when"`    // RFC 3339, UTC
	Tree    string `json:"tree"`    // improve: the step's tree; git: empty
	Call    string `json:"call"`    // the command the step ran, as its foton records it
	// FeedAt is the newest record in this repository's feed when the check-out wrote the file ("start": the
	// feed was empty): a step published here after it is newer than the check-out (K3, kton-review F1 #638).
	// Empty in lines written before 14.12.
	FeedAt string `json:"feedAt,omitempty"`
	// By are every check-out (by the foton it was asked for) that brought this version of the file and
	// rests on it: putting one back keeps the file while another remains (kton-review F2 on #564).
	By []string `json:"by,omitempty"`
	// Calls is where lines written before 10.12. kept By, with Call naming the latest check-out; read only.
	Calls []string `json:"calls,omitempty"`
	// Was is what the path held before this check-out wrote it, so that putting it back restores it (MH's demo
	// test, 15.12.): "" nothing (the check-out wrote it fresh), "same" these bytes already (it wrote nothing),
	// or the hash of what --take replaced, a copy of it kept in .kton/local/was/ by that hash.
	Was string `json:"was,omitempty"`
	// Base is the foton a base-on asked for when base-on wrote this line: the file is an input of that step,
	// brought to change and rerun, so a call that reads it unchanged is based on that step (BaseOf). A
	// check-out that brings the same version keeps the mark; putting the base-on back drops it.
	Base string `json:"base,omitempty"`
	// Act numbers the acts (check-out, base-on, select, restore) that wrote lines here, 1 for the first: which of
	// two came later, where When has only seconds and the feed may not have moved. ActOf is the foton that act was
	// asked for, when it kept none of its files as they were here (--keep). BaseAct is the act of the base-on Base
	// names, kept with it. 0 and "" in lines written before 25.12.
	Act     int    `json:"act,omitempty"`
	ActOf   string `json:"actOf,omitempty"`
	BaseAct int    `json:"baseAct,omitempty"`
}

// nextAct is the number of the act about to write lines beside es.
func nextAct(es []entry) int {
	n := 0
	for _, e := range es {
		n = max(n, e.Act) // BaseAct is never above its own line's Act
	}
	return n + 1
}

// wasDir is where the files a check-out replaced are kept, by hash, until it is put back.
func wasDir(root string) string { return filepath.Join(root, ".kton", "local", "was") }

func wasCopy(root, hash string) string {
	return filepath.Join(wasDir(root), strings.TrimPrefix(hash, "sha256:"))
}

// upgrade turns a line written before 10.12. into today's: then step held the command, call the latest
// check-out and calls every check-out the file rests on.
func (e entry) upgrade() entry {
	if !strings.HasPrefix(e.Call, "sha256:") && len(e.Calls) == 0 {
		return e
	}
	by := append([]string{}, e.Calls...)
	if strings.HasPrefix(e.Call, "sha256:") && !contains(by, e.Call) {
		by = append(by, e.Call)
	}
	for _, c := range e.By {
		if !contains(by, c) {
			by = append(by, c)
		}
	}
	e.By, e.Calls = by, nil
	e.Call = e.Step
	e.Step = e.Version
	return e
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func manifestPath(root string) string {
	return filepath.Join(root, ".kton", "local", "checkouts.json")
}

func readManifest(root string) ([]entry, error) {
	f, err := os.Open(manifestPath(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []entry
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 1<<20), 1<<20)
	for s.Scan() {
		if len(s.Bytes()) == 0 {
			continue
		}
		var e entry
		if err := json.Unmarshal(s.Bytes(), &e); err != nil {
			return nil, err
		}
		out = append(out, e.upgrade())
	}
	return out, s.Err()
}

// writeManifest replaces the manifest with these entries, one per path, sorted by path, atomically. A later
// entry for a path replaces an earlier one; when both are the same version, the check-outs resting on it are
// joined.
func writeManifest(root string, es []entry) error {
	byPath := map[string]entry{}
	for _, e := range es {
		e = e.upgrade()
		if old, ok := byPath[e.Path]; ok && old.Version == e.Version {
			for _, c := range old.By {
				if !contains(e.By, c) {
					e.By = append(e.By, c)
				}
			}
			if e.Base == "" {
				e.Base, e.BaseAct = old.Base, old.BaseAct
			}
		}
		byPath[e.Path] = e
	}
	paths := make([]string, 0, len(byPath))
	for p := range byPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	dir := filepath.Dir(manifestPath(root))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".checkouts.*")
	if err != nil {
		return err
	}
	w := bufio.NewWriter(tmp)
	for _, p := range paths {
		b, _ := json.Marshal(byPath[p])
		w.Write(append(b, '\n'))
	}
	if err := w.Flush(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	os.Chmod(tmp.Name(), 0o644)
	if err := os.Rename(tmp.Name(), manifestPath(root)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
