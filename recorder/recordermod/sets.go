package recordermod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// Working sets (WORKSETS.md part 2, COVERAGE T34, T35): a short named list of steps, gathered from anywhere this
// checkout can read, kept in .kton/local/sets.json (this checkout's own, never shared). `set add` names steps,
// nothing is copied; `set checkout` brings a set's steps as one check-out of several steps (checkoutmany.go):
// a clash between its steps, or with a file here, is said before anything is written. Switching from the set
// checked out before puts its steps back first (checkout --remove), except a file changed here since: that is
// somebody's work and stays where it is. Nothing else in the folder is touched, so a run made on one set is
// there when the person switches away and back.

type setItem struct {
	Foton string `json:"foton"`
	// WithStory: the item brings the steps it rests on too (--with-story), not only its own files.
	WithStory bool   `json:"withStory,omitempty"`
	Added     string `json:"added,omitempty"` // RFC 3339, UTC
}

type workingSet struct {
	Name  string    `json:"name"`
	Items []setItem `json:"items"`
}

type setsFile struct {
	Current string       `json:"current,omitempty"` // the set checked out last
	Sets    []workingSet `json:"sets"`
}

func setsPath(root string) string { return filepath.Join(root, ".kton", "local", "sets.json") }

func readSets(root string) (*setsFile, error) {
	b, err := os.ReadFile(setsPath(root))
	if os.IsNotExist(err) {
		return &setsFile{Sets: []workingSet{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var s setsFile
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("recorder set: %s: %w", setsPath(root), err)
	}
	if s.Sets == nil {
		s.Sets = []workingSet{}
	}
	return &s, nil
}

func writeSets(root string, s *setsFile) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(setsPath(root))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sets.*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	os.Chmod(tmp.Name(), 0o644)
	if err := os.Rename(tmp.Name(), setsPath(root)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func (s *setsFile) find(name string) *workingSet {
	for i := range s.Sets {
		if s.Sets[i].Name == name {
			return &s.Sets[i]
		}
	}
	return nil
}

func cmdSet(ctx context.Context, args []string) error {
	resetUnread()
	o, pos, err := parse("set", args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usage("set")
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
	switch sub, rest := pos[0], pos[1:]; {
	case sub == "add" && len(rest) >= 2:
		return setAdd(ctx, c, root, rest[0], rest[1:], o.withStory)
	case sub == "checkout" && len(rest) == 1:
		return setCheckout(ctx, c, root, rest[0], o)
	case sub == "list" && len(rest) == 0:
		return setList(root, o.json)
	}
	return usage("set")
}

func setAdd(ctx context.Context, c *cockpit.Cockpit, root, name string, ids []string, withStory bool) error {
	if name == "" || strings.ContainsAny(name, " \t\n/") || strings.HasPrefix(name, "-") {
		return fmt.Errorf("recorder set add: %q is no set name (one word, no slash)", name)
	}
	s, err := readSets(root)
	if err != nil {
		return err
	}
	var add []setItem
	when := time.Now().UTC().Format(time.RFC3339)
	for _, id := range ids {
		f, err := resolveFoton(ctx, c, id) // a step nobody here can read is refused now, not at checkout
		if err != nil {
			return fmt.Errorf("recorder set add: %w; the set is as it was", err)
		}
		add = append(add, setItem{Foton: f.ID, WithStory: withStory, Added: when})
	}
	ws := s.find(name)
	if ws == nil {
		s.Sets = append(s.Sets, workingSet{Name: name})
		ws = &s.Sets[len(s.Sets)-1]
	}
	for _, it := range add {
		found := false
		for i := range ws.Items {
			if ws.Items[i].Foton == it.Foton {
				ws.Items[i].WithStory = ws.Items[i].WithStory || it.WithStory
				found = true
			}
		}
		if !found {
			ws.Items = append(ws.Items, it)
		}
	}
	if err := writeSets(root, s); err != nil {
		return err
	}
	fmt.Printf("set %s: %d step(s); nothing is copied until set checkout %s\n", name, len(ws.Items), name)
	return nil
}

func setList(root string, asJSON bool) error {
	s, err := readSets(root)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(s)
	}
	if len(s.Sets) == 0 {
		fmt.Println("no working set here (cockpit recorder set add <name> <foton>…)")
	}
	for _, ws := range s.Sets {
		mark := " "
		if ws.Name == s.Current {
			mark = "*"
		}
		fmt.Printf("%s %s  %d step(s)\n", mark, ws.Name, len(ws.Items))
		for _, it := range ws.Items {
			story := ""
			if it.WithStory {
				story = "  with its story"
			}
			fmt.Printf("    %s%s\n", short(it.Foton), story)
		}
	}
	return nil
}

func setCheckout(ctx context.Context, c *cockpit.Cockpit, root, name string, o *opts) error {
	s, err := readSets(root)
	if err != nil {
		return err
	}
	ws := s.find(name)
	if ws == nil {
		return fmt.Errorf("recorder set checkout: no working set %q here (cockpit recorder set list)", name)
	}
	if len(ws.Items) == 0 {
		return fmt.Errorf("recorder set checkout: the set %s has no steps", name)
	}
	if o.json && !o.dryRun {
		return fmt.Errorf("recorder set checkout: --json says what it would do; give it with --dry-run")
	}
	var plans []*plan
	inTarget := map[string]bool{}
	for _, it := range ws.Items {
		p, err := makePlanOf(ctx, c, it.Foton, false, it.WithStory)
		if err != nil {
			return err
		}
		plans = append(plans, p)
		inTarget[it.Foton] = true
	}
	// the set checked out before goes first: its steps this set does not have
	var back []string
	if prev := s.find(s.Current); prev != nil && s.Current != name {
		for _, it := range prev.Items {
			if !inTarget[it.Foton] {
				back = append(back, it.Foton)
			}
		}
	}
	es, err := readManifest(root)
	if err != nil {
		return err
	}
	here, goes := afterPutBack(root, es, back)
	ans, err := preflight(ctx, c, plans, o, here)
	if err != nil {
		return err
	}
	ans.PutBack = back
	if o.dryRun {
		return sayMany(ans, o.json)
	}
	if ans.undecided != "" { // said before anything is written, the set checked out before included
		return fmt.Errorf("recorder set checkout %s: %s", name, strings.TrimPrefix(ans.undecided, "recorder checkout: "))
	}
	if goes {
		if err := putBack(ctx, c, back, true); err != nil {
			return err
		}
	}
	if err := bringMany(ctx, c, root, plans, o, ans); err != nil {
		return err
	}
	s.Current = name
	if err := writeSets(root, s); err != nil {
		return err
	}
	fmt.Printf("set %s is checked out: %d step(s)\n", name, len(ws.Items))
	return nil
}

// afterPutBack is the folder as it will be once the steps ids are put back (putBack, leaving changed files):
// a file that goes is not there, one --take replaced is there as it was; and whether anything goes at all.
func afterPutBack(root string, es []entry, ids []string) (func(string) (string, bool), bool) {
	disk := diskHash(root)
	if len(ids) == 0 {
		return disk, false
	}
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	type was struct {
		hash  string
		there bool
	}
	over := map[string]was{}
	goes := false
	for _, e := range es {
		left := 0
		for _, b := range e.By {
			if !gone[b] {
				left++
			}
		}
		if !gone[e.Version] && left > 0 {
			continue
		}
		goes = true
		h, ok := disk(e.Path)
		switch {
		case ok && !sameHash(h, e.Hash): // changed here since: it stays
		case e.Was == "same":
		case strings.HasPrefix(e.Was, "sha256:"):
			over[e.Path] = was{e.Was, true}
		default:
			over[e.Path] = was{}
		}
	}
	return func(path string) (string, bool) {
		if w, ok := over[path]; ok {
			return w.hash, w.there
		}
		return disk(path)
	}, goes
}
