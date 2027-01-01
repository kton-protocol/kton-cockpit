package recordermod

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// Several steps in one act (COVERAGE T24): `checkout <foton> <foton>…` brings them in the order given, one
// commit each, as if one check-out followed the other; but every clash is decided before anything is written.
// A clash is a file here that differs from what a step recorded, or a file an earlier step of this act brings
// with other bytes (said as a clash with that step). Every step's files are then fetched in one act
// (Cockpit.FetchFotons): a refusal on the way writes nothing of any step. --take P and --keep P decide per step as in one check-out,
// in every step of the act that has P. --dry-run says, for every file, whose it becomes, and writes nothing.
//
// --as-version-of <my foton> (T25) records the one brought step as a version of mine: after the check-out, the
// step is published here again, declared by hand (not run here), signed by this checkout's key, with my step
// signed into its corpus as its based-on. A step that has a based-on already is refused: it is a version of
// that one.

// becomes is one file of a check-out of several steps: whose it becomes, and what happens to it.
type becomes struct {
	Path string `json:"path"`
	Item string `json:"item"`          // the step asked for that brings the file
	Step string `json:"step"`          // the step the file comes from (the item, or a step it rests on)
	Cmd  string `json:"cmd,omitempty"` // that step's command
	By   string `json:"by,omitempty"`  // whose it becomes: the name this repository's trust gives the step's key, else the key
	Hash string `json:"hash"`          // the bytes it becomes
	// Action is new (nothing there), same (these bytes are there), replace (a clash taken), keep (its step kept:
	// what is there stays), not brought (its step kept, nothing there) or undecided (a clash nobody decided).
	Action string `json:"action"`
	// Clash is what the file clashes with: "here" (the file in this folder) or the step asked for earlier in
	// this act that brings other bytes; HereHash those bytes.
	Clash    string `json:"clash,omitempty"`
	HereHash string `json:"hereHash,omitempty"`
}

// manyStep is one step asked for, with the steps it brings along.
type manyStep struct {
	ID      string   `json:"id"`
	Cmd     string   `json:"cmd,omitempty"`
	By      string   `json:"by,omitempty"`
	RestsOn []string `json:"restsOn"`
}

// manyAnswer is what a check-out of several steps does, said before it does it (--dry-run --json).
type manyAnswer struct {
	Steps     []manyStep     `json:"steps"`
	Files     []becomes      `json:"files"`
	Undecided []string       `json:"undecided"`         // the paths a choice is needed for (--take/--keep)
	PutBack   []string       `json:"putBack,omitempty"` // set checkout: the steps of the set checked out before that go
	AsVersion string         `json:"asVersionOf,omitempty"`
	NotRead   []unreadSource `json:"notRead"`
	undecided string         // the refusal that lists them, for the command line
}

// whose is whose a step is, as this repository's trust configuration names the key that verified it (a keyid
// is not a person), else the key: signer's. Of a record rebuilt here it is the backend's word, or "": its key is this
// checkout's, whoever made the step. Asked once per step.
type whose struct {
	c     *cockpit.Cockpit
	names map[string]string
}

func (w *whose) of(ctx context.Context, f *cockpit.Foton) string {
	if n, ok := w.names[f.ID]; ok {
		return n
	}
	n := signer(f)
	if publisherID(f.ID) != f.ID {
		n = ""
		if root, err := repoRoot(ctx, w.c); err == nil {
			if sw, ok := stepWords(ctx, root, f.ID); ok && sw.Owner != nil {
				n = cmp.Or(sw.Owner.Name, sw.Owner.ID)
			}
		}
	} else if res, err := w.c.Ask(ctx, cockpit.AskRequest{Query: "record", Ref: f.ID}); err == nil && res != nil && res.SignerName != "" {
		n = res.SignerName
	}
	w.names[f.ID] = n
	return n
}

// signer is the key of the trust tiers that verified a step, else the first it declares.
func signer(f *cockpit.Foton) string {
	if f.SignerKeyID != "" {
		return f.SignerKeyID
	}
	if len(f.Signers) > 0 {
		return f.Signers[0]
	}
	return ""
}

func checkoutMany(ctx context.Context, c *cockpit.Cockpit, ids []string, o *opts) error {
	if o.asVersionOf != "" && (len(ids) != 1 || o.inputsOnly) {
		return fmt.Errorf("recorder checkout: --as-version-of records one brought step, with its outputs, as a version of yours: give one step, without --inputs-only")
	}
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	var plans []*plan
	for _, id := range ids {
		p, err := makePlanOf(ctx, c, id, o.inputsOnly, true)
		if err != nil {
			return err
		}
		plans = append(plans, p)
	}
	var mine *cockpit.Foton
	if o.asVersionOf != "" {
		if mine, err = versionOfMine(ctx, c, plans[0].root, o.asVersionOf); err != nil {
			return err
		}
	}
	ans, err := preflight(ctx, c, plans, o, diskHash(root))
	if err != nil {
		return err
	}
	if mine != nil {
		ans.AsVersion = mine.ID
	}
	if o.dryRun {
		return sayMany(ans, o.json)
	}
	if err := bringMany(ctx, c, root, plans, o, ans); err != nil {
		return err
	}
	if mine != nil {
		return recordVersion(ctx, c, root, plans[0].root, mine)
	}
	return nil
}

// bringMany writes what preflight said: refused while a clash is undecided, else every step's files in one
// fetch (bring: all or nothing), then each step's manifest entries and its own commit, in the order given.
func bringMany(ctx context.Context, c *cockpit.Cockpit, root string, plans []*plan, o *opts, ans *manyAnswer) error {
	for _, u := range ans.NotRead {
		fmt.Printf("%s; a step it holds that these rest on is not brought\n", notReadLine(u))
	}
	if ans.undecided != "" {
		return fmt.Errorf("%s", ans.undecided)
	}
	each := make([]*opts, len(plans))
	for i, p := range plans {
		each[i] = only(o, p)
	}
	return bring(ctx, c, root, plans, each, "checkout")
}

// only is o with the --take and --keep that name a file of p: what decides p's clashes.
func only(o *opts, p *plan) *opts {
	q := *o
	q.take, q.keep = nil, nil
	for _, t := range o.take {
		if _, ok := p.files[filepath.ToSlash(filepath.Clean(t))]; ok {
			q.take = append(q.take, t)
		}
	}
	for _, k := range o.keep {
		if _, ok := p.files[filepath.ToSlash(filepath.Clean(k))]; ok {
			q.keep = append(q.keep, k)
		}
	}
	return &q
}

// preflight decides every clash of the act before anything is written, step after step: here is the folder as
// the act starts (a hash per path), and what an earlier step brings stands in it for the next. It refuses what
// a check-out refuses before writing (a --take or --keep naming no file of the act, a step kept and taken,
// --take over unpublished work, an untrusted signer, a file with nowhere to be fetched from); an undecided
// clash is listed in the answer, and refused only when the act is to write.
func preflight(ctx context.Context, c *cockpit.Cockpit, plans []*plan, o *opts, here func(string) (string, bool)) (*manyAnswer, error) {
	ans := &manyAnswer{Steps: []manyStep{}, Files: []becomes{}, Undecided: []string{}}
	brought := map[string]string{} // path -> the hash an earlier step of the act leaves there
	broughtBy := map[string]string{}
	now := func(path string) (h, from string, ok bool) {
		if h, ok := brought[path]; ok {
			return h, broughtBy[path], true
		}
		h, ok = here(path)
		return h, "here", ok
	}
	for _, flags := range [][]string{o.take, o.keep} {
		for _, f := range flags {
			f = filepath.ToSlash(filepath.Clean(f))
			found := false
			for _, p := range plans {
				_, ok := p.files[f]
				found = found || ok
			}
			if !found {
				return nil, fmt.Errorf("recorder checkout: %s: no step of this check-out has that file", f)
			}
		}
	}
	var undecided strings.Builder
	nUndecided := 0
	who := &whose{c: c, names: map[string]string{}}
	for _, p := range plans {
		ms := manyStep{ID: p.root.ID, Cmd: p.root.Cmd, By: who.of(ctx, p.root), RestsOn: append([]string{}, p.order[1:]...)}
		ans.Steps = append(ans.Steps, ms)
		keep, take := map[string]bool{}, map[string]bool{}
		for _, k := range only(o, p).keep {
			keep[p.files[filepath.ToSlash(filepath.Clean(k))].group.ID] = true
		}
		for _, t := range only(o, p).take {
			g := p.files[filepath.ToSlash(filepath.Clean(t))].group.ID
			if keep[g] {
				return nil, fmt.Errorf("recorder checkout: %s's step is both kept and taken", t)
			}
			take[g] = true
		}
		paths := make([]string, 0, len(p.files))
		for path := range p.files {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		var unpublished []string
		for _, path := range paths {
			pl := p.files[path]
			g := pl.group
			from := g
			if pl.from != nil {
				from = pl.from
			}
			b := &becomes{Path: path, Item: p.root.ID, Step: from.ID, Cmd: from.Cmd, By: who.of(ctx, from), Hash: pl.file.Hash}
			h, src, ok := now(path)
			switch {
			case !ok && keep[g.ID]:
				b.Action = "not brought"
			case !ok:
				b.Action = "new"
			case sameHash(h, pl.file.Hash):
				b.Action = "same"
			default:
				b.Clash, b.HereHash = src, h
				switch {
				case keep[g.ID]:
					b.Action = "keep"
				case take[g.ID]:
					b.Action = "replace"
					if src == "here" {
						unpublished = append(unpublished, path)
					}
				default:
					b.Action = "undecided"
					if !contains(ans.Undecided, path) {
						ans.Undecided = append(ans.Undecided, path)
					}
					nUndecided++
					with := "here"
					if src != "here" {
						with = "brought by " + short(src) + " earlier in this act"
					}
					fmt.Fprintf(&undecided, "  %s  (step %s, %s; differs from the file %s)\n      --take %s   bring the step's version\n      --keep %s   keep the other\n",
						path, short(g.ID), g.Cmd, with, path, path)
				}
			}
			if keep[g.ID] && b.Action == "same" {
				b.Action = "keep"
			}
			ans.Files = append(ans.Files, *b)
		}
		if len(unpublished) > 0 {
			st, err := c.Status(ctx, unpublished)
			if err != nil {
				return nil, err
			}
			var bad []string
			for _, s := range st {
				if s.State != "durable" {
					bad = append(bad, s.Path+" ("+s.State+")")
				}
			}
			if len(bad) > 0 {
				return nil, fmt.Errorf("recorder checkout: these files here have changes nobody has published, and --take would replace them; publish first (cockpit publish), then take:\n  %s",
					strings.Join(bad, "\n  "))
			}
		}
		hereNow := func(path string) (string, bool) { h, _, ok := now(path); return h, ok }
		if err := refuseFirst(ctx, c, p, keep, "checkout", hereNow); err != nil {
			return nil, err
		}
		// what this step leaves for the next: its files, but for a kept step's
		for _, path := range paths {
			if pl := p.files[path]; !keep[pl.group.ID] {
				brought[path], broughtBy[path] = pl.file.Hash, p.root.ID
			}
		}
	}
	if nUndecided > 0 {
		var ids []string
		for _, s := range ans.Steps {
			ids = append(ids, short(s.ID))
		}
		ans.undecided = fmt.Sprintf("recorder checkout: %d file(s) differ from what the steps of %s recorded, here or between them; nothing was written. Choose per step:\n%s",
			nUndecided, strings.Join(ids, ", "), strings.TrimRight(undecided.String(), "\n"))
	}
	ans.NotRead = notRead()
	return ans, nil
}

// sayMany prints what a check-out of several steps would do.
func sayMany(ans *manyAnswer, asJSON bool) error {
	if asJSON {
		return printJSON(ans)
	}
	for _, u := range ans.NotRead {
		fmt.Printf("%s; a step it holds that these rest on is not brought\n", notReadLine(u))
	}
	for _, id := range ans.PutBack {
		fmt.Printf("put back  %s\n", short(id))
	}
	for _, f := range ans.Files {
		line := fmt.Sprintf("%-11s %s  from %s (%s)", f.Action, f.Path, short(f.Step), f.Cmd)
		if f.By != "" {
			line += ", " + f.By
		}
		if f.Clash != "" && f.Clash != "here" {
			line += " · other bytes from " + short(f.Clash)
		}
		fmt.Println(line)
	}
	if ans.AsVersion != "" {
		fmt.Printf("recorded as a version of %s\n", short(ans.AsVersion))
	}
	if ans.undecided != "" {
		fmt.Println(ans.undecided)
	}
	fmt.Println("dry run: nothing was written")
	return nil
}

// versionOfMine is the step a brought step is to be recorded as a version of: refused for a step that has a
// based-on already (it is a version of that one), and for the step itself.
func versionOfMine(ctx context.Context, c *cockpit.Cockpit, brought *cockpit.Foton, id string) (*cockpit.Foton, error) {
	mine, err := resolveFoton(ctx, c, id)
	if err != nil {
		return nil, fmt.Errorf("recorder checkout --as-version-of: %w", err)
	}
	if mine.ID == brought.ID {
		return nil, fmt.Errorf("recorder checkout --as-version-of: %s is the step brought; name your step it is a version of", short(id))
	}
	if len(brought.Corpus) > 0 {
		return nil, fmt.Errorf("recorder checkout --as-version-of: %s (%s) is based on %s already, so it is a version of that step; --as-version-of is not needed, nothing was written",
			short(brought.ID), brought.Cmd, strings.Join(shorts(brought.Corpus), ", "))
	}
	return mine, nil
}

// recordVersion publishes the brought step again, here, as a version of mine: its command and its files as
// it recorded them (they are here now), declared by hand (this checkout did not run it), my step as its
// based-on in its corpus. The manifest then says the brought files are here as that record.
func recordVersion(ctx context.Context, c *cockpit.Cockpit, root string, brought, mine *cockpit.Foton) error {
	var ins, outs []string
	for _, f := range brought.Files {
		if strings.HasPrefix(f.Path, ".kton/") || isCorpus(brought, f.Path) {
			continue
		}
		if h, ok := diskHash(root)(f.Path); !ok || !sameHash(h, f.Hash) {
			return fmt.Errorf("recorder checkout --as-version-of: %s is not here as %s recorded it (kept?); the step is checked out, but not recorded as a version of %s",
				f.Path, short(brought.ID), short(mine.ID))
		}
		if f.Role == cockpit.RoleIn {
			ins = append(ins, f.Path)
		} else {
			outs = append(outs, f.Path)
		}
	}
	res, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: brought.Cmd, Inputs: ins, Outputs: outs, Corpus: []string{signedBase(mine.ID)},
		Declared: "hand", Environment: brought.Environment, EnvRef: brought.EnvRef,
		Heading: fmt.Sprintf("%s, as a version of %s", brought.Cmd, short(mine.ID))})
	if err != nil {
		return fmt.Errorf("recorder checkout --as-version-of: the step is checked out, but not recorded as a version of %s: %w", short(mine.ID), err)
	}
	es, err := readManifest(root)
	if err != nil {
		return err
	}
	step, tree := stepOf(ctx, root, res.FotonID)
	for i, e := range es {
		if e.Version == brought.ID {
			es[i].Version, es[i].Step, es[i].Tree = res.FotonID, step, tree
		}
	}
	if err := writeManifest(root, es); err != nil {
		return err
	}
	fmt.Printf("recorded %s as a version of %s: %s (signed here, based on %s)\n", short(brought.ID), short(mine.ID), res.FotonID, short(mine.ID))
	return nil
}
