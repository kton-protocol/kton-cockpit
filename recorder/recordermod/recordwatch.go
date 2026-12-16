package recordermod

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// The shim hashes the files a process reads and writes only under the folders it is given: KTON_TRACE_HASH, which
// the recorder's shell (recorder.sh from `cockpit recorder install`), the editor settings and kton-R set to
// "@<cache>/kton-cockpit/watched", a file ktonwatch writes from its recorded folders. Without a hash a step's files
// cannot be told apart from other versions, and check-in finds no step that made a result "as it is now". The
// extension adds a folder there ("kton: Record this folder"); record on does it for a person in a terminal
// (found by a person's run by hand, 16.12.: record on, Rscript, check-in → "no recorded step made it").

// watchHashFile is the file the shim reads its folders from here, or "" with the reason when there is none to
// write: KTON_TRACE_HASH="@<file>" names it; a KTON_TRACE_HASH of folders is the shim's list itself; unset, the
// file recorder.sh and the editor settings name, in the user's cache.
func watchHashFile() (string, string) {
	if h := os.Getenv("KTON_TRACE_HASH"); h != "" {
		if f, ok := strings.CutPrefix(h, "@"); ok {
			return f, ""
		}
		return "", "KTON_TRACE_HASH names the folders the shim hashes under (" + h + ")"
	}
	cache, err := traceCache()
	if err != nil {
		return "", "no cache folder: " + err.Error()
	}
	return filepath.Join(cache, "kton-cockpit", "watched"), ""
}

// watchStore is ktonwatch's store, where its list of recorded folders lives (watched/watched.json).
func watchStore() (string, error) {
	cache, err := traceCache()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "kton-cockpit", "observations"), nil
}

// watchFolder puts root among the recorded folders: through the ktonwatch that answers (the list is its own and it
// writes the shim's file), else in ktonwatch's files directly (it reads them when it starts). It says what it did,
// and whether the list was new (before, ktonwatch kept every folder's sessions; now only the listed ones).
func watchFolder(root string) (says string, err error) {
	hashFile, why := watchHashFile()
	if hashFile == "" {
		return "the shim hashes as set: " + why, nil
	}
	folders := []string{root}
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		folders = append(folders, real)
	}
	if inHashFile(hashFile, folders) {
		return "", nil // recorded here already
	}
	url, _ := watchURL(realDoctorEnv())
	via := ""
	if watchAnswers(url) {
		for _, f := range folders {
			b, _ := json.Marshal(map[string]any{"folder": f, "on": true})
			cl := http.Client{Timeout: 5 * time.Second}
			resp, err := cl.Post(strings.TrimSuffix(url, "/")+"/api/watched", "application/json", bytes.NewReader(b))
			if err != nil {
				return "", fmt.Errorf("ktonwatch at %s did not take the folder: %v", url, err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return "", fmt.Errorf("ktonwatch at %s did not take the folder: %s", url, resp.Status)
			}
		}
		via = "through ktonwatch at " + url
		if !inHashFile(hashFile, folders) {
			// a ktonwatch with another -hash-file: write the shim's file too
			via += "; it writes another file than " + hashFile + ", so that one too"
			if err := addToHashFile(hashFile, folders); err != nil {
				return "", err
			}
		}
	} else {
		store, err := watchStore()
		if err != nil {
			return "", err
		}
		w := watch.OpenWatched(store, hashFile)
		for _, f := range folders {
			if err := w.SetFolder(f, true); err != nil {
				return "", fmt.Errorf("the recorded folders were not written: %v", err)
			}
		}
		via = "in " + hashFile + " (ktonwatch reads it when it starts)"
	}
	return "this folder is among the recorded folders, so the shim hashes the files read and written here (" + via + ")", nil
}

// inHashFile: every folder is in the shim's file already.
func inHashFile(hashFile string, folders []string) bool {
	b, err := os.ReadFile(hashFile)
	if err != nil {
		return false
	}
	have := strings.Split(strings.TrimSpace(string(b)), ":")
	for _, f := range folders {
		if !slices.Contains(have, filepath.Clean(f)) {
			return false
		}
	}
	return true
}

func addToHashFile(hashFile string, folders []string) error {
	var have []string
	if b, err := os.ReadFile(hashFile); err == nil && strings.TrimSpace(string(b)) != "" {
		have = strings.Split(strings.TrimSpace(string(b)), ":")
	}
	for _, f := range folders {
		if !slices.Contains(have, filepath.Clean(f)) {
			have = append(have, filepath.Clean(f))
		}
	}
	slices.Sort(have)
	if err := os.MkdirAll(filepath.Dir(hashFile), 0o755); err != nil {
		return err
	}
	tmp := hashFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(have, ":")+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, hashFile)
}

// watchAnswers: a ktonwatch answers at url (its /api/config is a JSON object with "web").
func watchAnswers(url string) bool {
	cl := http.Client{Timeout: time.Second}
	r, err := cl.Get(strings.TrimSuffix(url, "/") + "/api/config")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	var cfg map[string]any
	if r.StatusCode != http.StatusOK || json.NewDecoder(r.Body).Decode(&cfg) != nil {
		return false
	}
	_, ok := cfg["web"]
	return ok
}
