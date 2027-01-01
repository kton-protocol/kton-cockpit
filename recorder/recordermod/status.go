package recordermod

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// `cockpit recorder status [--json]` says which steps here no longer have their inputs as they read them (VIEWS.md,
// "inputs changed"): per step checked out here (the manifest), per step whose results are here (run in this folder,
// resultshere.go) and per step a select changed and the person kept as is (the marks), each input same, changed or
// missing; for a missing one the step that made the bytes it read and the command that brings them back (C-fail:
// missing: X · made by Y · Restore). It changes nothing.

// statusInput is one input of a step and what is here.
type statusInput struct {
	Path     string `json:"path"`
	Read     string `json:"read"`               // the bytes the step read
	Here     string `json:"here"`               // same, changed or missing
	HereHash string `json:"hereHash,omitempty"` // the bytes here, when changed
	// MadeBy is the step that made the bytes the step read, when one is known; Restore the command that
	// brings them back, for a missing or changed input.
	MadeBy    string `json:"madeBy,omitempty"`
	MadeByCmd string `json:"madeByCmd,omitempty"`
	Restore   string `json:"restore,omitempty"`
}

type statusStep struct {
	Step string `json:"step"`
	Cmd  string `json:"cmd"`
	// State is "inputs as read", "inputs changed" (one differs here, or a select changed it and it was kept as
	// is) or "inputs missing".
	State    string        `json:"state"`
	Inputs   []statusInput `json:"inputs"`
	KeptAsIs []mark        `json:"keptAsIs,omitempty"`
}

// statusMissing is one input missing here, with the steps here that read it.
type statusMissing struct {
	Path      string   `json:"path"`
	ReadBy    []string `json:"readBy"`
	MadeBy    string   `json:"madeBy,omitempty"`
	MadeByCmd string   `json:"madeByCmd,omitempty"`
	Restore   string   `json:"restore,omitempty"`
}

type statusAnswer struct {
	Steps   []statusStep    `json:"steps"`
	Missing []statusMissing `json:"missing"`
	NotRead []unreadSource  `json:"notRead"`
}

func cmdStatus(ctx context.Context, args []string) error {
	resetUnread()
	o, pos, err := parse("status", args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usage("status")
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	ans, err := status(ctx, c, root)
	if err != nil {
		return err
	}
	if o.json {
		return printJSON(ans)
	}
	printStatus(ans)
	return nil
}

func restoreCmd(path string) string { return "cockpit recorder restore " + path }

func status(ctx context.Context, c *cockpit.Cockpit, root string) (*statusAnswer, error) {
	es, err := readManifest(root)
	if err != nil {
		return nil, err
	}
	ms, err := readMarks(root)
	if err != nil {
		return nil, err
	}
	ms = standing(ctx, c, root, ms)
	marked := map[string][]mark{}
	var ids []string
	seen := map[string]bool{}
	for _, e := range es {
		if !seen[e.Version] {
			seen[e.Version] = true
			ids = append(ids, e.Version)
		}
	}
	for _, m := range ms {
		marked[m.Step] = append(marked[m.Step], m)
		if !seen[m.Step] {
			seen[m.Step] = true
			ids = append(ids, m.Step)
		}
	}
	brought := map[string]bool{} // paths a check-out brought and that are as it brought them
	for _, e := range es {
		if h, err := fileHash(filepath.Join(root, e.Path)); err == nil && sameHash(h, e.Hash) {
			brought[e.Path] = true
		}
	}
	var fotons []*cockpit.Foton
	for _, id := range ids {
		if f, err := fotonOf(ctx, c, id); err == nil { // else not readable here: said with the unread sources
			fotons = append(fotons, f)
		}
	}
	// A step that ran in a folder below is looked at there, in each one: the same work in two folders is one record.
	below := map[*cockpit.Foton]bool{}
	taken := map[*cockpit.Foton]bool{}
	known := &fotonsHere{c: c, read: map[string]*cockpit.Foton{}}
	for _, r := range resultsHere(ctx, known, root, brought) {
		own := r.foton == known.fromFeed(r.Version)
		if taken[r.foton] || own && seen[r.Version] {
			continue
		}
		taken[r.foton], below[r.foton] = true, !own
		fotons = append(fotons, r.foton)
	}
	sort.SliceStable(fotons, func(i, j int) bool { return fotons[i].ID < fotons[j].ID })
	ans := &statusAnswer{Steps: []statusStep{}, Missing: []statusMissing{}}
	missing := map[string]*statusMissing{}
	var makers map[string]*cockpit.Foton // from the feed: asked for one by one, many missing files take seconds
	maker := func(hash string) *cockpit.Foton {
		if makers == nil {
			makers = known.makers(ctx)
		}
		return makers[strings.TrimPrefix(hash, "sha256:")]
	}
	for _, f := range fotons {
		var kept []mark
		if !below[f] { // a mark names a file where the record says, not in a folder below
			kept = marked[f.ID]
		}
		if len(kept) == 0 && !ranHere(root, f) {
			continue // another version's files are here (a select): this one is not
		}
		st := statusStep{Step: f.ID, Cmd: f.Cmd, State: "inputs as read", Inputs: []statusInput{}, KeptAsIs: kept}
		changed, gone := len(st.KeptAsIs) > 0, false
		for _, in := range f.Files {
			if in.Role != cockpit.RoleIn || strings.HasPrefix(in.Path, ".kton/") || isCorpus(f, in.Path) {
				continue
			}
			si := statusInput{Path: in.Path, Read: in.Hash, Here: "missing"}
			if h, err := fileHash(filepath.Join(root, in.Path)); err == nil {
				si.Here = "same"
				if !sameHash(h, in.Hash) {
					si.Here, si.HereHash, changed = "changed", h, true
				}
			} else {
				gone = true
			}
			if si.Here != "same" {
				if up := maker(in.Hash); up != nil {
					si.MadeBy, si.MadeByCmd = up.ID, up.Cmd
					// restore puts a file where its record says: for work that ran in a folder below, not here
					if !below[f] || writes(up, in.Path) {
						si.Restore = restoreCmd(in.Path)
					}
				}
			}
			if si.Here == "missing" {
				m := missing[in.Path]
				if m == nil {
					m = &statusMissing{Path: in.Path, MadeBy: si.MadeBy, MadeByCmd: si.MadeByCmd, Restore: si.Restore}
					missing[in.Path] = m
				}
				m.ReadBy = append(m.ReadBy, f.ID)
			}
			st.Inputs = append(st.Inputs, si)
		}
		switch {
		case gone:
			st.State = "inputs missing"
		case changed:
			st.State = "inputs changed"
		}
		ans.Steps = append(ans.Steps, st)
	}
	for _, m := range missing {
		ans.Missing = append(ans.Missing, *m)
	}
	sort.Slice(ans.Missing, func(i, j int) bool { return ans.Missing[i].Path < ans.Missing[j].Path })
	ans.NotRead = notRead()
	return ans, nil
}

func writes(f *cockpit.Foton, path string) bool {
	return slices.ContainsFunc(f.Files, func(x cockpit.FotonFile) bool { return x.Role == cockpit.RoleOut && x.Path == path })
}

func printStatus(ans *statusAnswer) {
	n := 0
	for _, s := range ans.Steps {
		if s.State == "inputs as read" {
			continue
		}
		n++
		fmt.Printf("%s  %s (%s)\n", s.State, short(s.Step), s.Cmd)
		for _, in := range s.Inputs {
			switch in.Here {
			case "missing":
				l := "  missing: " + in.Path
				if in.MadeBy != "" {
					l += " · made by " + short(in.MadeBy) + " (" + in.MadeByCmd + ")"
					if in.Restore != "" {
						l += " · " + in.Restore
					}
				}
				fmt.Println(l)
			case "changed":
				fmt.Printf("  changed: %s · it read %s, here %s\n", in.Path, short(in.Read), short(in.HereHash))
			}
		}
		for _, m := range s.KeptAsIs {
			fmt.Printf("  %s: select of %s changed it (%s to %s); kept as is by %s\n", m.Path, short(m.Cause), short(m.Here), short(m.Brings), m.keptBy())
		}
	}
	if n == 0 {
		fmt.Printf("every step here has its inputs as it read them (%d step(s))\n", len(ans.Steps))
	}
	for _, u := range ans.NotRead {
		fmt.Printf("%s; a step that made an input may be there\n", notReadLine(u))
	}
}
