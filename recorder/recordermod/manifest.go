package recordermod

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// entry is one line of the check-out manifest, .kton/local/checkouts.json: one file this checkout took
// from a published step. The manifest is this checkout's own and never shared (.kton/local/).
type entry struct {
	Path    string `json:"path"`    // repo-relative
	Step    string `json:"step"`    // the step's command, as its foton records it
	Version string `json:"version"` // the foton the file came from
	Hash    string `json:"hash"`    // the bytes the foton records, and so the bytes written
	When    string `json:"when"`    // RFC 3339, UTC
	Tree    string `json:"tree"`    // improve: the output folder's tree; git: empty
	Call    string `json:"call"`    // the foton the check-out was asked for (the call that brought the file)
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
		out = append(out, e)
	}
	return out, s.Err()
}

// writeManifest replaces the manifest with these entries, one per path, sorted by path, atomically.
func writeManifest(root string, es []entry) error {
	byPath := map[string]entry{}
	for _, e := range es {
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
