package sessionmod

// openrequest.go is how a window on one machine opens the conversation of a session on another (MH 22.12.): the
// person's window cannot take the session there nor write its opening marker, so it leaves a request on that
// machine (`session open-request <name> --machine M`, over ssh like start), opens a window there on the session's
// folder, and that window claims the request when it starts (`session open-request --claim --dir D --json`) and
// opens the conversation as a window there always does (take --conversation, session open, …).
//
// A request is state/open-requests/<name>.json in the session home, valid for openRequestTTL; one claim takes it
// (a rename: of two windows claiming at once only one gets it). Expired ones are removed when requests are read.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// openRequestTTL is how long a request waits for the window it was made for.
const openRequestTTL = 120 * time.Second

// OpenRequest is a request to open a session's conversation in the window that opens its folder.
type OpenRequest struct {
	Session string `json:"session"`
	Dir     string `json:"dir"`
	At      string `json:"at"` // RFC 3339, UTC
}

func (h *Host) openRequestDir() string { return filepath.Join(h.Home, "state", "open-requests") }

// RequestOpen records a request to open name's conversation, replacing an earlier one for it.
func (h *Host) RequestOpen(name string) (OpenRequest, error) {
	s, err := h.session(name)
	if err != nil {
		return OpenRequest{}, err
	}
	r := OpenRequest{Session: name, Dir: s.Dir, At: h.now().UTC().Format(time.RFC3339)}
	return r, writeJSON(filepath.Join(h.openRequestDir(), name+".json"), r)
}

// ClaimOpen takes the fresh request for the session whose folder is dir, removing it (nil: none). Expired requests
// are removed on the way.
func (h *Host) ClaimOpen(dir string) (*OpenRequest, error) {
	want := filepath.Clean(dir)
	files, err := filepath.Glob(filepath.Join(h.openRequestDir(), "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	for _, f := range files {
		var r OpenRequest
		b, err := os.ReadFile(f)
		if err != nil {
			continue // claimed meanwhile
		}
		if json.Unmarshal(b, &r) != nil {
			os.Remove(f)
			continue
		}
		if at, terr := time.Parse(time.RFC3339, r.At); terr != nil || h.now().Sub(at) > openRequestTTL {
			os.Remove(f)
			continue
		}
		if filepath.Clean(r.Dir) != want {
			continue
		}
		// the claim: only the one rename that succeeds takes it
		taken := f + ".claimed-" + newID()
		if err := os.Rename(f, taken); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		os.Remove(taken)
		return &r, nil
	}
	return nil, nil
}

func cmdOpenRequest(_ context.Context, args []string) error { return runOpenRequest(os.Stdout, args) }

func runOpenRequest(w io.Writer, args []string) error {
	var home, dir string
	var claim bool
	fs := flag.NewFlagSet("session open-request", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&home, "home", DefaultHome(), "")
	fs.StringVar(&dir, "dir", "", "")
	fs.BoolVar(&claim, "claim", false, "")
	fs.Bool("json", true, "") // the answer is JSON either way
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return fmt.Errorf("session open-request: %w", err)
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	h, err := Open(home, ClaudeAdapter{})
	if err != nil {
		return err
	}
	switch {
	case claim && dir != "" && len(pos) == 0:
		r, err := h.ClaimOpen(dir)
		if err != nil {
			return err
		}
		if r == nil {
			return encodeJSON(w, struct{}{}) // none: {}
		}
		return encodeJSON(w, r)
	case !claim && dir == "" && len(pos) == 1:
		r, err := h.RequestOpen(pos[0])
		if err != nil {
			return err
		}
		return encodeJSON(w, r)
	}
	return errors.New("usage: cockpit session open-request <name> [--machine M] | open-request --claim --dir D [--json]")
}
