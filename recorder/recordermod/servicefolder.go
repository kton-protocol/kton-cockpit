package recordermod

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// A ktonwatch that answers is not yet one that keeps what is recorded here. An older one read the list of recorded
// folders once, at its start: a folder added later is none of its, and it deletes the recordings of it when a session
// ends. So the running one is asked which folders it has (/api/watched).

// serviceFolders is the list of recorded folders the ktonwatch at url holds now; ok false when it does not say.
func serviceFolders(url string) (st watch.WatchedState, ok bool) {
	cl := http.Client{Timeout: time.Second}
	r, err := cl.Get(strings.TrimSuffix(url, "/") + "/api/watched")
	if err != nil {
		return st, false
	}
	defer r.Body.Close()
	var in struct {
		Set     *bool    `json:"set"`
		Folders []string `json:"folders"`
	}
	if r.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil || in.Set == nil {
		return st, false
	}
	return watch.WatchedState{Set: *in.Set, Folders: in.Folders}, true
}

// serviceMisses says what is wrong when this machine's list (here) has the folder and the running ktonwatch does not:
// "" when it has it, records everything, or does not say. A folder not in this machine's list is not recorded anyway.
func serviceMisses(here *watch.Watched, service func(url string) (watch.WatchedState, bool), url, folder string) string {
	if folder == "" || !here.State().Set || !here.Covers(folder) {
		return ""
	}
	st, ok := service(url)
	if !ok || !st.Set || slices.ContainsFunc(st.Folders, func(f string) bool { return folder == f || strings.HasPrefix(folder, strings.TrimSuffix(f, "/")+"/") }) {
		return ""
	}
	return "the ktonwatch that runs at " + url + " does not have this folder in its list, though it is recorded: an older version, or one with a list of its own. It may delete the recordings of work here once a session has ended"
}

const serviceMissesFix = "stop that ktonwatch and start the one of this version: ktonwatch serve"
