package recordermod

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// A check-out brings a step's files and the steps it rests on: for every input, the step that produced
// it (its producer, as the union knows it), with that step's own inputs and outputs, and so on up. Each
// file belongs to one step, its group: the step that produced it, or else the step that names it. A
// file here that differs from what its step recorded is a clash, decided per group: --take P brings the
// group's recorded files over the ones here, --keep P leaves the group's files as they are here (P any
// file of the group). An undecided clash refuses the whole check-out, and nothing is written.

type planned struct {
	file  cockpit.FotonFile
	group *cockpit.Foton // the foton the file is fetched from, and its clash group
	from  *cockpit.Foton // the step that produced the file, when not its group (restore); nil: the group
}

type plan struct {
	root   *cockpit.Foton
	fotons map[string]*cockpit.Foton // every foton the plan takes files from, by id
	order  []string                  // fotons in the order they were reached: root first
	files  map[string]*planned       // by repo-relative path
	// doneAs and commitMsg, when set, replace what apply says and commits by its verb (select, restore of a file).
	doneAs, commitMsg string
	// carry: a path the manifest knows keeps what it was before the first check-out, and the check-outs resting
	// on it, with the version it held before replaced by this one (select replaces a version, it is no new check-out).
	carry bool
}

func cmdCheckout(ctx context.Context, args []string) error {
	resetUnread()
	o, pos, err := parse("checkout", args)
	if err != nil {
		return err
	}
	if o.json && !o.dryRun && !o.list {
		return fmt.Errorf("recorder checkout: --json says what a check-out would do; give it with --dry-run (or --list)")
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	switch {
	case o.list:
		return list(ctx, c, o.json)
	case len(o.remove) > 0:
		return remove(ctx, c, append(o.remove, pos...))
	case len(pos) == 0:
		return usage("checkout")
	case len(pos) > 1 || o.dryRun || o.asVersionOf != "":
		return checkoutMany(ctx, c, pos, o) // several steps in one act, a dry run, a version of mine (checkoutmany.go)
	}
	return checkout(ctx, c, pos[0], o)
}

// cmdBaseOn is `cockpit recorder base-on <foton>`: a check-out of the step's inputs only (MH 15.12., F4 of the
// demo test): the person changes them and reruns the step, and the rerun is based on this step (basedon.go,
// rule 2: the version the check-out brought). A clash with a file changed here is decided as in a check-out.
func cmdBaseOn(ctx context.Context, args []string) error {
	resetUnread()
	o, pos, err := parse("base-on", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || o.list || len(o.remove) > 0 {
		return usage("base-on")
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
	p, err := makePlan(ctx, c, pos[0], true)
	if err != nil {
		return err
	}
	for _, u := range notRead() {
		fmt.Printf("%s; a step it holds that this one rests on is not brought\n", notReadLine(u))
	}
	return apply(ctx, c, root, p, o, "base-on")
}

func repoRoot(ctx context.Context, c *cockpit.Cockpit) (string, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return "", err
	}
	return cfg.RepoRoot, nil
}

// unreadSource is a federation source an answer went past because it could not be read (AskResult's
// UnreadSources, kton-cockpit #554): the answer is partial without it.
type unreadSource struct {
	Name   string `json:"name"`
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// unread collects the sources this command's answers could not read; a command is one process.
var unread struct {
	sync.Mutex
	by map[string]unreadSource
}

// resetUnread starts a command with no unread sources: one command is one process, but tests run many.
func resetUnread() {
	unread.Lock()
	unread.by = nil
	unread.Unlock()
}

func noteUnread(res *cockpit.AskResult) {
	if res == nil {
		return
	}
	for _, u := range res.UnreadSources {
		addUnread(u.Name, u.Code, u.Reason)
	}
}

func addUnread(name, code, reason string) {
	unread.Lock()
	defer unread.Unlock()
	if unread.by == nil {
		unread.by = map[string]unreadSource{}
	}
	unread.by[name] = unreadSource{Name: name, Code: code, Reason: reason}
}

// fotonReads counts the records read one by one, for the test that a loop over every step does not.
var fotonReads atomic.Int64

// fotonOf is c.Foton, noting the sources the read went past (Foton.UnreadSources, kton-cockpit #570).
func fotonOf(ctx context.Context, c *cockpit.Cockpit, id string) (*cockpit.Foton, error) {
	fotonReads.Add(1)
	f, err := c.Foton(ctx, id)
	if f != nil {
		for _, u := range f.UnreadSources {
			addUnread(u.Name, u.Code, u.Reason)
		}
	}
	return f, err
}

// fetch is c.FetchFoton, noting the sources the read went past.
func fetch(ctx context.Context, c *cockpit.Cockpit, req cockpit.FetchFotonRequest) (*cockpit.FetchFotonResult, error) {
	res, err := c.FetchFoton(ctx, req)
	if res != nil {
		for _, u := range res.UnreadSources {
			addUnread(u.Name, u.Code, u.Reason)
		}
	}
	return res, err
}

// notRead is every source this command's answers could not read, by name.
func notRead() []unreadSource {
	unread.Lock()
	defer unread.Unlock()
	out := []unreadSource{}
	for _, u := range unread.by {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func notReadLine(u unreadSource) string {
	l := "not read: federation source " + u.Name
	if u.Reason != "" {
		l += " (" + u.Reason + ")"
	}
	return l
}

// producers is the union's answer to "which steps produced these bytes".
func producers(ctx context.Context, c *cockpit.Cockpit, hash string) []string {
	if hash == "" {
		return nil
	}
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "producer", Ref: hash})
	noteUnread(res)
	if err != nil || res == nil {
		return nil
	}
	var ids []string
	for _, f := range res.Fotons {
		ids = append(ids, f.ID)
	}
	return ids
}

// users is the union's answer to "which steps read these bytes"; with ownOnly, only the steps this
// checkout's own key signed (trust tier self): the reads made here.
func users(ctx context.Context, c *cockpit.Cockpit, hash string, ownOnly bool) []string {
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "uses", Ref: hash})
	noteUnread(res)
	if err != nil || res == nil {
		return nil
	}
	own := map[string]bool{}
	for _, r := range res.Records {
		if r.Verified && r.Tier == "self" {
			own[r.ID] = true
		}
	}
	var ids []string
	for _, f := range res.Fotons {
		if !ownOnly || own[f.ID] {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

func makePlan(ctx context.Context, c *cockpit.Cockpit, id string, inputsOnly bool) (*plan, error) {
	return makePlanOf(ctx, c, id, inputsOnly, true)
}

// makePlanOf is makePlan; withStory false plans the step's own files only, not the steps it rests on (a
// working set's item added without --with-story).
func makePlanOf(ctx context.Context, c *cockpit.Cockpit, id string, inputsOnly, withStory bool) (*plan, error) {
	root, err := resolveFoton(ctx, c, id)
	if err != nil {
		return nil, err
	}
	p := &plan{root: root, fotons: map[string]*cockpit.Foton{root.ID: root}, order: []string{root.ID}, files: map[string]*planned{}}
	for _, f := range root.Files {
		if f.Role == cockpit.RoleOut && inputsOnly {
			continue
		}
		p.files[f.Path] = &planned{file: f, group: root}
	}
	// Up the inputs: the step that produced each, breadth first, each foton once.
	queue := []*cockpit.Foton{root}
	if !withStory {
		queue = nil
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, in := range cur.Files {
			if in.Role != cockpit.RoleIn {
				continue
			}
			for _, pid := range producers(ctx, c, in.Hash) {
				if _, seen := p.fotons[pid]; seen {
					continue
				}
				up, err := fotonOf(ctx, c, pid)
				if err != nil {
					continue // a producer this checkout cannot read is not brought; the input itself still is
				}
				p.fotons[pid] = up
				p.order = append(p.order, pid)
				queue = append(queue, up)
				for _, f := range up.Files {
					have, ok := p.files[f.Path]
					switch {
					case !ok:
						p.files[f.Path] = &planned{file: f, group: up}
					case f.Role == cockpit.RoleOut && have.file.Hash == f.Hash && have.file.Role == cockpit.RoleIn:
						// The file an earlier step read is this step's output: it belongs to the step that made it.
						p.files[f.Path] = &planned{file: f, group: up}
					}
				}
				break // one producer per input: the first the union names
			}
		}
	}
	return p, nil
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func sameHash(a, b string) bool {
	return strings.TrimPrefix(a, "sha256:") == strings.TrimPrefix(b, "sha256:")
}

// short is the start of an id as a person sees it (shownID), or of a file's hash.
func short(id string) string { return cut(shownID(id)) }

// cut is the start of an id or hash as it is.
func cut(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func checkout(ctx context.Context, c *cockpit.Cockpit, id string, o *opts) error {
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	p, err := makePlan(ctx, c, id, o.inputsOnly)
	if err != nil {
		return err
	}
	// A source the plan's answers could not read may hold a step this one rests on: it is not brought.
	for _, u := range notRead() {
		fmt.Printf("%s; a step it holds that this one rests on is not brought\n", notReadLine(u))
	}
	return apply(ctx, c, root, p, o, "checkout")
}

// apply writes a plan: the clashes decided per group (--take, --keep), nothing written while one is
// undecided, then bring: every file fetched in one act and checked, the manifest, one commit. verb names the command in
// what it says (checkout, restore).
func apply(ctx context.Context, c *cockpit.Cockpit, root string, p *plan, o *opts, verb string) error {
	// The clashes, per group.
	clash := map[string][]string{} // group id -> clashing paths
	for path, pl := range p.files {
		h, err := fileHash(filepath.Join(root, path))
		if err != nil {
			continue // nothing there (or unreadable as a file): written fresh
		}
		if !sameHash(h, pl.file.Hash) {
			clash[pl.group.ID] = append(clash[pl.group.ID], path)
		}
	}
	groupOf := func(path string) string {
		if pl, ok := p.files[path]; ok {
			return pl.group.ID
		}
		return ""
	}
	keep, take := map[string]bool{}, map[string]bool{}
	for _, k := range o.keep {
		k = filepath.ToSlash(filepath.Clean(k))
		g := groupOf(k)
		if g == "" {
			return fmt.Errorf("recorder "+verb+": --keep %s: no step of this check-out has that file", k)
		}
		keep[g] = true
	}
	for _, t := range o.take {
		t = filepath.ToSlash(filepath.Clean(t))
		g := groupOf(t)
		if g == "" {
			return fmt.Errorf("recorder "+verb+": --take %s: no step of this check-out has that file", t)
		}
		if keep[g] {
			return fmt.Errorf("recorder "+verb+": %s's step is both kept and taken", t)
		}
		take[g] = true
	}
	// Taking over a file here that is not durable as it is would lose work: publish first.
	var undecided, unpublished []string
	for g, paths := range clash {
		switch {
		case keep[g]:
		case take[g]:
			st, err := c.Status(ctx, paths)
			if err != nil {
				return err
			}
			for _, s := range st {
				if s.State != "durable" {
					unpublished = append(unpublished, s.Path+" ("+s.State+")")
				}
			}
		default:
			undecided = append(undecided, paths...)
		}
	}
	if len(unpublished) > 0 {
		sort.Strings(unpublished)
		return fmt.Errorf("recorder "+verb+": these files here have changes nobody has published, and --take would replace them; publish first (cockpit publish), then take:\n  %s",
			strings.Join(unpublished, "\n  "))
	}
	if len(undecided) > 0 {
		sort.Strings(undecided)
		var b strings.Builder
		fmt.Fprintf(&b, "recorder "+verb+": %d file(s) here differ from what the steps of %s recorded; nothing was written. Choose per step:\n", len(undecided), short(p.root.ID))
		for _, path := range undecided {
			pl := p.files[path]
			fmt.Fprintf(&b, "  %s  (step %s, %s)\n      --take %s   bring the step's version\n      --keep %s   keep this one\n",
				path, short(pl.group.ID), pl.group.Cmd, path, path)
		}
		return fmt.Errorf("%s", strings.TrimRight(b.String(), "\n"))
	}
	// What needs no bytes is refused first, for every step, so a refusal comes before anything is written
	// (kton-review F1 on #564): a step signed by no key trusted here, and a file that must be fetched but
	// has no locator. FetchFoton itself refuses an untrusted signer with the trust command; asking it per
	// step before writing gives that refusal first.
	if err := refuseFirst(ctx, c, p, keep, verb, diskHash(root)); err != nil {
		return err
	}
	return bring(ctx, c, root, []*plan{p}, []*opts{o}, verb)
}

// decided is what --take and --keep in o decide for p: the groups kept and the groups taken (a flag naming
// no file of p decides nothing here).
func decided(p *plan, o *opts) (keep, take map[string]bool) {
	keep, take = map[string]bool{}, map[string]bool{}
	for _, k := range o.keep {
		if pl, ok := p.files[filepath.ToSlash(filepath.Clean(k))]; ok {
			keep[pl.group.ID] = true
		}
	}
	for _, t := range o.take {
		if pl, ok := p.files[filepath.ToSlash(filepath.Clean(t))]; ok {
			take[pl.group.ID] = true
		}
	}
	return keep, take
}

// bring writes plans in one act, oo[i] deciding plans[i]'s clashes: every file of every step is fetched by
// one Cockpit.FetchFotons, all or nothing, so a refusal (a clash, a file no locator yields with its recorded
// bytes, an untrusted signer) leaves every file here as it was and the manifest untouched. Then, per plan in
// order, its manifest entries and its own commit. A path a later plan takes (its group --take) gets the later
// plan's bytes, and the earlier plan does not bring it; one two plans bring with other bytes and nobody took
// is asked of both, and FetchFotons refuses it as fetch.clash. A file here with other bytes is replaced only
// when a plan that brings the path took its group; else FetchFotons refuses it (fetch.exists).
func bring(ctx context.Context, c *cockpit.Cockpit, root string, plans []*plan, oo []*opts, verb string) error {
	type want struct{ fid, hash string }
	keeps := make([]map[string]bool, len(plans))
	takes := make([]map[string]bool, len(plans))
	winner := map[string]want{}     // path -> the file it becomes
	clashing := map[string][]want{} // path -> undecided other bytes, asked too so that the fetch refuses them
	takenBy := map[string]bool{}    // paths whose clash with here a plan bringing them took
	for i, p := range plans {
		keeps[i], takes[i] = decided(p, oo[i])
		for path, pl := range p.files {
			g := pl.group.ID
			if keeps[i][g] {
				continue
			}
			if takes[i][g] {
				takenBy[path] = true
			}
			w := want{g, pl.file.Hash}
			prev, ok := winner[path]
			switch {
			case !ok || sameHash(prev.hash, w.hash) || takes[i][g]:
				winner[path] = w
			case prev.fid != g:
				clashing[path] = append(clashing[path], w)
			}
		}
	}
	// One request per foton, in the order the plans reach them.
	var order []string
	paths := map[string][]string{}
	ask := func(fid, path string) {
		if _, ok := paths[fid]; !ok {
			order = append(order, fid)
		}
		if !contains(paths[fid], path) {
			paths[fid] = append(paths[fid], path)
		}
	}
	for _, p := range plans {
		for _, fid := range p.order {
			var mine []string
			for path, w := range winner {
				if w.fid == fid {
					mine = append(mine, path)
				}
			}
			for path, ws := range clashing {
				for _, w := range ws {
					if w.fid == fid {
						mine = append(mine, path)
					}
				}
			}
			sort.Strings(mine)
			for _, path := range mine {
				ask(fid, path)
			}
		}
	}
	// What a file here with other bytes is replaced by: only a clash a plan took, and only work that is published.
	disk := diskHash(root)
	var replace, unpublished []string
	replaceOf := map[string][]string{}
	for path, w := range winner {
		if h, ok := disk(path); ok && !sameHash(h, w.hash) && takenBy[path] {
			replace = append(replace, path)
			replaceOf[w.fid] = append(replaceOf[w.fid], path)
		}
	}
	sort.Strings(replace)
	if len(replace) > 0 {
		st, err := c.Status(ctx, replace)
		if err != nil {
			return err
		}
		for _, s := range st {
			if s.State != "durable" {
				unpublished = append(unpublished, s.Path+" ("+s.State+")")
			}
		}
	}
	if len(unpublished) > 0 {
		return fmt.Errorf("recorder "+verb+": these files here have changes nobody has published, and --take would replace them; publish first (cockpit publish), then take:\n  %s",
			strings.Join(unpublished, "\n  "))
	}
	when := time.Now().UTC().Format(time.RFC3339)
	feedAt := "start" // the newest record here now: what is published after it is newer than this check-out
	if ids := (&fotonsHere{c: c, read: map[string]*cockpit.Foton{}}).all(ctx); len(ids) > 0 {
		feedAt = ids[len(ids)-1]
	}
	// What a replaced file was is kept aside before the fetch: for putting the check-out back (.kton/local/was)
	// and for undoing the act should its manifest not be written.
	if err := os.MkdirAll(filepath.Join(root, ".kton", "local"), 0o755); err != nil {
		return err
	}
	saved, err := os.MkdirTemp(filepath.Join(root, ".kton", "local"), "checkout-undo.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(saved)
	for _, rel := range replace {
		if err := copyFile(filepath.Join(root, rel), filepath.Join(saved, rel)); err != nil {
			return fmt.Errorf("recorder "+verb+": keeping a copy of %s before replacing it: %w; nothing was written", rel, err)
		}
	}
	if len(order) == 0 {
		for _, p := range plans {
			fmt.Printf("%s %s: every file was already here\n", doneWord(p, verb), shownID(p.root.ID))
		}
		return nil
	}
	req := cockpit.FetchFotonsRequest{}
	for _, fid := range order {
		r := cockpit.FetchFotonRequest{ID: fid, Paths: paths[fid]}
		for _, path := range replaceOf[fid] {
			if contains(r.Paths, path) {
				r.Replace = append(r.Replace, path)
			}
		}
		sort.Strings(r.Replace)
		req.Fotons = append(req.Fotons, r)
	}
	res, err := c.FetchFotons(ctx, req)
	if res != nil {
		for _, u := range res.UnreadSources {
			addUnread(u.Name, u.Code, u.Reason)
		}
	}
	if err != nil {
		var r *cockpit.Refusal
		if errors.As(err, &r) && r.Code == "fetch.clash" {
			return fmt.Errorf("recorder %s: a file differs between the steps of this act, and nobody chose; nothing was written. Choose per step (--take <path> brings the later step's version, --keep <path> keeps the other):\n  %s",
				verb, r.Reason)
		}
		return withUndo(err, "recorder "+verb+": nothing was written")
	}
	fetched := map[string]cockpit.FetchedFile{} // the file placed at a path
	for _, f := range res.Fotons {
		for _, w := range f.Files {
			fetched[w.Path] = w
		}
	}
	// Per plan: what it brings, its manifest entries, its commit. A file two plans bring is committed with the
	// first; Was is what the path held before this act.
	was := map[string]string{}
	var pending []string // written, not yet committed: what an undo removes or puts back
	for _, w := range fetched {
		switch w.Action {
		case "unchanged":
			was[w.Path] = "same"
		case "replaced":
			h, err := fileHash(filepath.Join(saved, w.Path))
			if err == nil {
				err = os.MkdirAll(wasDir(root), 0o755)
			}
			if err == nil {
				err = copyFile(filepath.Join(saved, w.Path), wasCopy(root, h))
			}
			if err != nil {
				return undoAct(fmt.Errorf("recorder "+verb+": keeping what %s was: %w", w.Path, err), verb, root, saved, fetched, nil)
			}
			was[w.Path] = h
		}
	}
	committed := map[string]bool{}
	cfg, err := c.Config(ctx)
	if err != nil {
		return err
	}
	act := 1 // one number for the whole act; a manifest that cannot be read is refused below, before it is written
	if es, err := readManifest(root); err == nil {
		act = nextAct(es)
	}
	for i, p := range plans {
		var ps []string
		for path, pl := range p.files {
			if w, ok := winner[path]; ok && !keeps[i][pl.group.ID] && sameHash(w.hash, pl.file.Hash) {
				ps = append(ps, path)
			}
		}
		sort.Strings(ps)
		var written, manifest = []string{}, []entry{}
		for _, path := range ps {
			pl := p.files[path]
			w := fetched[path]
			action := w.Action
			if committed[path] {
				action = "unchanged"
			} else if action != "unchanged" {
				written = append(written, path)
				committed[path] = true
			}
			from := pl.group // the step the file came from: its group, or the step that produced it (restore)
			if pl.from != nil {
				from = pl.from
			}
			step, tree := stepOf(ctx, root, from.ID)
			base, baseAct := "", 0
			if verb == "base-on" {
				base, baseAct = p.root.ID, act
			}
			actOf := p.root.ID
			if len(keeps[i]) > 0 {
				actOf = ""
			}
			manifest = append(manifest, entry{Path: path, Step: step, Version: from.ID, Hash: pl.file.Hash, When: when, Tree: tree, Call: from.Cmd, FeedAt: feedAt, By: []string{p.root.ID}, Was: was[path], Base: base, Act: act, ActOf: actOf, BaseAct: baseAct})
			fmt.Printf("%-9s %s  (%s)\n", action, path, short(pl.group.ID))
		}
		if i == 0 {
			for path := range fetched {
				if w := fetched[path]; w.Action != "unchanged" {
					pending = append(pending, path)
				}
			}
		}
		old, err := readManifest(root)
		if err == nil {
			if p.carry {
				manifest = carryOver(root, old, manifest)
			}
			err = writeManifest(root, append(old, manifest...))
		}
		if err != nil {
			return broughtBefore(undoAct(err, verb, root, saved, fetched, pending), plans[:i])
		}
		if len(written) == 0 {
			fmt.Printf("%s %s: every file was already here\n", doneWord(p, verb), shownID(p.root.ID))
			continue
		}
		msg := fmt.Sprintf("checkout: imported foton %s (%s)", shownID(p.root.ID), p.root.Cmd)
		switch verb {
		case "restore":
			msg = fmt.Sprintf("restore: what foton %s (%s) read", shownID(p.root.ID), p.root.Cmd)
		case "base-on":
			msg = fmt.Sprintf("base-on: the inputs of foton %s (%s), to change and rerun", shownID(p.root.ID), p.root.Cmd)
		}
		if p.commitMsg != "" {
			msg = p.commitMsg
		}
		if len(p.order) > 1 {
			msg += "\n\nwith the steps it rests on:"
			for _, fid := range p.order[1:] {
				msg += fmt.Sprintf("\n  %s (%s)", fid, p.fotons[fid].Cmd)
			}
		}
		rev, err := cockpit.Persist(ctx, cfg, written, msg)
		if err != nil {
			return broughtBefore(fmt.Errorf("recorder "+verb+": the files are written but not committed: %w", err), plans[:i])
		}
		pending = slices.DeleteFunc(pending, func(s string) bool { return contains(written, s) })
		fmt.Printf("%s %s: %d file(s), commit %s\n", doneWord(p, verb), shownID(p.root.ID), len(written), short(rev.ID))
	}
	return nil
}

// doneWord is what bring says it did with p: p.doneAs when set (select, restore of a file), else by the verb.
func doneWord(p *plan, verb string) string {
	if p.doneAs != "" {
		return p.doneAs
	}
	return map[string]string{"checkout": "checked out", "restore": "restored the inputs of", "base-on": "based on"}[verb]
}

// broughtBefore says, after a failure, the steps of the act already brought, each in its own commit.
func broughtBefore(err error, done []*plan) error {
	if len(done) == 0 {
		return err
	}
	var ids []string
	for _, q := range done {
		ids = append(ids, short(q.root.ID))
	}
	return fmt.Errorf("%w\n(brought before it, each in its own commit: %s; checkout --remove puts one back)", err, strings.Join(ids, ", "))
}

// undoAct puts back, after the fetch placed the act's files, the files of it not committed yet (all of them
// when pending is nil): what it wrote is removed, what it replaced comes back from the copy kept aside.
func undoAct(cause error, verb, root, saved string, fetched map[string]cockpit.FetchedFile, pending []string) error {
	if pending == nil {
		for path, w := range fetched {
			if w.Action != "unchanged" {
				pending = append(pending, path)
			}
		}
	}
	sort.Strings(pending)
	var gone, back, lost []string
	for _, path := range pending {
		if fetched[path].Action == "replaced" {
			if err := copyFile(filepath.Join(saved, path), filepath.Join(root, path)); err != nil {
				lost = append(lost, path)
			} else {
				back = append(back, path)
			}
			continue
		}
		os.Remove(filepath.Join(root, path))
		gone = append(gone, path)
	}
	if len(lost) > 0 {
		return withUndo(cause, "recorder "+verb+": undoing it, these replaced files could not be put back: "+strings.Join(lost, ", "))
	}
	var said []string
	if len(gone) > 0 {
		said = append(said, "the files this call had written are gone again: "+strings.Join(gone, ", "))
	}
	if len(back) > 0 {
		said = append(said, "the files it had replaced are back as they were: "+strings.Join(back, ", "))
	}
	if len(said) > 0 {
		return withUndo(cause, "recorder "+verb+": undone; "+strings.Join(said, "; "))
	}
	return cause
}

// listed is one line of checkout --list: a manifest entry and what is here now.
type listed struct {
	entry
	Here string `json:"here"` // same, changed or missing
	// HereVersion is, when the file changed, the step that made the bytes here now (a rerun here, T10).
	HereVersion string `json:"hereVersion,omitempty"`
	// Newer are versions that rest on the one checked out: their signed based-on names it, or the backend says so.
	Newer []string `json:"newer,omitempty"`
	// NewerFromStep are those of Newer the backend names (improve's tree), not a signed based-on here: the
	// step's word. One not readable here is taken to write every path the checked-out step writes.
	NewerFromStep []string `json:"newerFromStep,omitempty"`
	// OtherVersions are steps with the same command that wrote this path, not resting on the one here and
	// not its own based-on: another version, its order unknown (git, until based-on is signed, K3).
	OtherVersions []string `json:"otherVersions,omitempty"`
	// NewerBranch is, for a newer version read from another branch's registry (a federation source with a
	// branch), that branch: never yours, never a guess (ui-design on #645). Kept beside Newer, which stays a
	// list of ids for the readers it has.
	NewerBranch map[string]string `json:"newerBranch,omitempty"`
}

func list(ctx context.Context, c *cockpit.Cockpit, asJSON bool) error {
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	es, err := readManifest(root)
	if err != nil {
		return err
	}
	// what others published since the last pull is only seen after one: pull the federation sources first
	// (a source that can't be pulled is said once at the end, as a source not read)
	if pulls, err := c.PullFederation(ctx, ""); err == nil {
		for _, p := range pulls {
			if p.Error != nil {
				addUnread(p.Source, p.Error.Code, p.Error.Reason)
			}
		}
	}
	inManifest := map[string]bool{}
	for _, e := range es {
		inManifest[e.Version] = true
	}
	versions := map[string]*versionsOf{} // per checked-out step, asked once
	known := &fotonsHere{c: c, read: map[string]*cockpit.Foton{}}
	branchOf := sourceBranches(ctx, c) // federation source name -> its branch
	mine := currentBranch(ctx, c, root)
	out := []listed{}
	for _, e := range es {
		l := listed{entry: e, Here: "missing"}
		if h, err := fileHash(filepath.Join(root, e.Path)); err == nil {
			l.Here = "changed"
			if sameHash(h, e.Hash) {
				l.Here = "same"
			} else if p := producers(ctx, c, h); len(p) > 0 {
				l.HereVersion = p[len(p)-1]
			}
		}
		v := versions[e.Version]
		if v == nil {
			v = findVersions(ctx, c, known, root, e.Version)
			versions[e.Version] = v
		}
		for _, id := range v.newer {
			if id != l.HereVersion && !inManifest[id] && v.writes(id, e.Path) {
				l.Newer = append(l.Newer, id)
				if b := branchOf[known.registry(ctx, id)]; b != "" && b != mine {
					if l.NewerBranch == nil {
						l.NewerBranch = map[string]string{}
					}
					l.NewerBranch[id] = b
				}
				if v.fromStep[id] {
					l.NewerFromStep = append(l.NewerFromStep, id)
				}
			}
		}
		for _, id := range v.other {
			if id != l.HereVersion && !inManifest[id] && v.writes(id, e.Path) {
				l.OtherVersions = append(l.OtherVersions, id)
			}
		}
		out = append(out, l)
	}
	// and what was made here: the files a check-out brought are said above
	brought := map[string]bool{}
	for _, e := range es {
		brought[e.Path] = true
	}
	results := resultsHere(ctx, known, root, brought)
	unreadNow := notRead()
	if asJSON {
		return printJSON(map[string]any{"files": out, "results": results, "notRead": unreadNow})
	}
	if len(out) == 0 {
		fmt.Println("nothing here was checked out")
	}
	// one line per file, the answer first (ui-design's wording, the extension's later): newer versions with
	// their publisher; other versions only counted, and only when none is newer
	for _, l := range out {
		line := fmt.Sprintf("%-8s %s  %s", l.Here, l.Path, short(l.Version))
		if l.Step != "" && l.Step != l.Version { // improve's step (ST-n); in git the step is the version
			line = fmt.Sprintf("%-8s %s  %s %s", l.Here, l.Path, l.Step, short(l.Version))
		}
		if l.HereVersion != "" {
			line += " · here now from " + short(l.HereVersion)
		}
		if len(l.Newer) > 0 {
			var ns []string
			for _, id := range l.Newer {
				n := short(id)
				if by := versions[l.Version].signer[id]; by != "" {
					n += " (" + by + ")"
				}
				if versions[l.Version].fromStep[id] {
					n += " (from the step)"
				}
				if b := l.NewerBranch[id]; b != "" {
					n += " · from branch " + b
				}
				ns = append(ns, n)
			}
			line += " · newer: " + strings.Join(ns, ", ")
		} else if n := len(l.OtherVersions); n > 0 {
			line += fmt.Sprintf(" · other versions: %d (order not known)", n)
		}
		fmt.Println(line)
	}
	for _, r := range results {
		id := short(r.Version)
		if r.Step != r.Version {
			id = r.Step + " " + id
		}
		fmt.Printf("%-8s %s  %s\n", "result", r.Path, id)
	}
	for _, u := range unreadNow {
		fmt.Printf("%s; a newer version may be there\n", notReadLine(u))
	}
	return nil
}

// versionsOf is what list knows of one checked-out step's other versions, and which paths each writes.
type versionsOf struct {
	newer, other []string
	outputs      map[string]map[string]bool // version -> output paths
	signer       map[string]string          // version -> the key that signed it, when known
	fromStep     map[string]bool            // the newer ones the backend named
}

func (v *versionsOf) writes(id, path string) bool { return v.outputs[id][path] }

// VersionLister is a Resolver that knows which records are newer versions of a record (improve: a version of
// its step in the tree). Newer answers their ids, the ones a person names (the publisher's), oldest first.
type VersionLister interface {
	Newer(ctx context.Context, repoRoot, id string) ([]string, error)
}

// fotonsHere is every foton the trust tiers verify (the feed, read once per list) and the fotons read so far.
type fotonsHere struct {
	c    *cockpit.Cockpit
	ids  []string
	done bool
	read map[string]*cockpit.Foton
	reg  map[string]string          // id -> the registry the feed read it from (own, or a federation source's name)
	env  map[string]json.RawMessage // id -> its signed envelope, as the feed handed it out
	fed  map[string]*cockpit.Foton  // id -> the foton in that envelope, nil for none (fromFeed)
}

// registry is the registry the feed read id from; "" when the feed did not list it.
func (k *fotonsHere) registry(ctx context.Context, id string) string {
	k.all(ctx)
	return k.reg[id]
}

// sourceBranches maps each federation source that names a branch to that branch.
func sourceBranches(ctx context.Context, c *cockpit.Cockpit) map[string]string {
	out := map[string]string{}
	cfg, err := c.Config(ctx)
	if err != nil {
		return out
	}
	for _, s := range cfg.Raw.Federation.Sources {
		var b struct {
			Branch string `json:"branch"`
		}
		if json.Unmarshal(s.Block, &b) == nil && b.Branch != "" {
			out[s.Name] = b.Branch
		}
	}
	return out
}

// currentBranch is the branch written on: repo.branch, else the one checked out; "" when neither is known.
func currentBranch(ctx context.Context, c *cockpit.Cockpit, root string) string {
	if cfg, err := c.Config(ctx); err == nil && cfg.Raw.Repo.Branch != "" {
		return cfg.Raw.Repo.Branch
	}
	if !keptInGit(ctx, c) {
		return ""
	}
	out, err := exec.CommandContext(ctx, "git", "-C", root, "branch", "--show-current").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// feedPage is how many records are asked for at once; 0 is the core's own number.
var feedPage = 0

func (k *fotonsHere) all(ctx context.Context) []string {
	if k.done {
		return k.ids
	}
	k.done = true
	cursor := ""
	for i := 0; i < 1000; i++ { // pages; a registry of a million records stops here
		res, err := k.c.Ask(ctx, cockpit.AskRequest{Query: "feed", Cursor: cursor, Limit: feedPage})
		noteUnread(res)
		if err != nil {
			// The versions found so far are listed; that the search stopped is said with the unread sources.
			addUnread("the records here", "feed.unreadable", err.Error())
			break
		}
		if res == nil || res.Feed == nil {
			break
		}
		for _, r := range res.Feed.Records {
			if r.Kind == "foton" {
				k.ids = append(k.ids, r.ID)
				if k.reg == nil {
					k.reg, k.env = map[string]string{}, map[string]json.RawMessage{}
				}
				k.reg[r.ID], k.env[r.ID] = r.Registry, r.Envelope
			}
		}
		if !res.Feed.More || res.Feed.Cursor == cursor {
			break
		}
		cursor = res.Feed.Cursor
	}
	return k.ids
}

func (k *fotonsHere) foton(ctx context.Context, id string) (*cockpit.Foton, error) {
	if f, ok := k.read[id]; ok {
		if f == nil {
			return nil, fmt.Errorf("foton %s not readable", short(id))
		}
		return f, nil
	}
	f, err := fotonOf(ctx, k.c, id)
	k.read[id] = f
	return f, err
}

// findVersions looks for the other versions of a step: the fotons here (the feed) that run the same command
// and write one of its outputs. One that names it as its based-on is newer; the backend may say so too. One
// that it names as its own based-on is older and left out.
func findVersions(ctx context.Context, c *cockpit.Cockpit, known *fotonsHere, root, id string) *versionsOf {
	v := &versionsOf{outputs: map[string]map[string]bool{}, signer: map[string]string{}, fromStep: map[string]bool{}}
	f, err := known.foton(ctx, id)
	if err != nil {
		return v
	}
	mine := map[string]bool{}
	for _, x := range f.Files {
		if x.Role == cockpit.RoleOut {
			mine[x.Path] = true
		}
	}
	older := map[string]bool{id: true}
	for _, b := range f.Corpus {
		older[b] = true
	}
	seen := map[string]bool{}
	consider := func(cand string, newer bool) {
		if seen[cand] || older[cand] || older[publisherID(cand)] {
			return
		}
		if newer {
			v.fromStep[cand] = true // only the backend calls consider with newer
		}
		g, err := known.foton(ctx, cand)
		if err != nil {
			if newer { // the backend names a version not readable here (yet): it writes what this one writes
				seen[cand] = true
				v.outputs[cand] = mine
				v.newer = append(v.newer, cand)
			}
			return
		}
		outs := map[string]bool{}
		for _, x := range g.Files {
			if x.Role == cockpit.RoleOut && mine[x.Path] {
				outs[x.Path] = true
			}
		}
		if len(outs) == 0 || (!newer && g.Cmd != f.Cmd) {
			return
		}
		seen[cand] = true
		v.outputs[cand] = outs
		v.signer[cand] = g.SignerKeyID
		if newer || names(g.Corpus, id) {
			v.newer = append(v.newer, cand)
		} else {
			v.other = append(v.other, cand)
		}
	}
	if vl, ok := currentResolver().(VersionLister); ok {
		if ids, err := vl.Newer(ctx, root, id); err == nil {
			for i := len(ids) - 1; i >= 0; i-- { // the backend answers oldest first; the list says newest first
				consider(resolveID(ctx, c, ids[i]), true)
			}
		}
	}
	for _, cand := range known.all(ctx) {
		consider(cand, false)
	}
	return v
}

func remove(ctx context.Context, c *cockpit.Cockpit, ids []string) error {
	return putBack(ctx, c, ids, false)
}

// putBack is remove; with leaveChanged, a file changed here since the check-out is not a refusal: it stays
// where it is, as somebody's work, and so does its manifest line (switching working sets, sets.go).
func putBack(ctx context.Context, c *cockpit.Cockpit, ids []string, leaveChanged bool) error {
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	es, err := readManifest(root)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
		gone[resolveID(ctx, c, id)] = true // the publisher's foton names the record it is here as
	}
	// A file goes when its step is named, or when every check-out that brought it is named; a file
	// another remaining check-out rests on stays, without the named ones among its calls.
	var drop, stay []entry
	versions := map[string]bool{} // every step the manifest knows: their reads are not news
	for _, e := range es {
		versions[e.Version] = true
		var left []string
		for _, c := range e.By {
			if !gone[c] {
				left = append(left, c)
			}
		}
		switch {
		case gone[e.Version] || len(left) == 0:
			drop = append(drop, e)
		default:
			if len(left) < len(e.By) {
				fmt.Printf("kept      %s  (%s): still rests on %s\n", e.Path, short(e.Version), strings.Join(shorts(left), ", "))
			}
			e.By = left
			if gone[e.Base] {
				e.Base, e.BaseAct = "", 0
			}
			stay = append(stay, e)
		}
	}
	if len(drop) == 0 {
		return fmt.Errorf("recorder checkout --remove: nothing here came from %s", strings.Join(ids, ", "))
	}
	// A file changed here since the check-out is somebody's work: it is not removed.
	var changed []string
	var unchanged []entry
	for _, e := range drop {
		if h, err := fileHash(filepath.Join(root, e.Path)); err == nil && !sameHash(h, e.Hash) {
			changed = append(changed, e.Path)
			if leaveChanged {
				fmt.Printf("stays     %s  (%s): changed here since the check-out\n", e.Path, short(e.Version))
				stay = append(stay, e)
				continue
			}
		}
		unchanged = append(unchanged, e)
	}
	if leaveChanged {
		drop, changed = unchanged, nil
	}
	if len(changed) > 0 {
		sort.Strings(changed)
		return fmt.Errorf("recorder checkout --remove: changed here since the check-out, so not removed (publish it, or restore the checked-out version): %s; nothing was removed",
			strings.Join(changed, ", "))
	}
	// What was run here on these bytes: those steps lose their input in this checkout.
	for _, e := range drop {
		if e.Was == "same" { // it stays: nothing here loses its input (a restored file does: kton-review N1 #691)
			continue
		}
		for _, u := range users(ctx, c, e.Hash, true) {
			if versions[u] || gone[u] {
				continue
			}
			cmd := ""
			if f, err := fotonOf(ctx, c, u); err == nil {
				cmd = f.Cmd
			}
			fmt.Printf("warning: %s was read by %s (%s); it goes with this check-out\n", e.Path, short(u), cmd)
		}
	}
	var removed []string
	putBack := map[string]bool{}
	for _, e := range drop {
		full := filepath.Join(root, e.Path)
		switch {
		case e.Was == "same": // it was here before with these bytes: the check-out wrote nothing, nothing goes
			fmt.Printf("left      %s  (%s): it was here before the check-out\n", e.Path, short(e.Version))
			continue
		case strings.HasPrefix(e.Was, "sha256:"): // --take replaced it: what was here comes back
			if err := copyFile(wasCopy(root, e.Was), full); err != nil {
				return fmt.Errorf("recorder checkout --remove: %s cannot be put back as it was (%s): %w; nothing more was changed", e.Path, short(e.Was), err)
			}
			putBack[e.Was] = true // its copy goes once every file is back and the manifest says so
			removed = append(removed, e.Path)
			fmt.Printf("restored  %s  (as it was before %s)\n", e.Path, short(e.Version))
			continue
		}
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return err
		}
		removed = append(removed, e.Path)
		for d := filepath.Dir(full); d != root && strings.HasPrefix(d, root); d = filepath.Dir(d) {
			if os.Remove(d) != nil {
				break // not empty
			}
		}
		fmt.Printf("removed   %s  (%s)\n", e.Path, short(e.Version))
	}
	if err := writeManifest(root, stay); err != nil {
		return err
	}
	// A copy is shared by every replaced file that held its bytes: it goes when no entry left still needs it
	// (kton-review F1 on #691).
	for _, e := range stay {
		delete(putBack, e.Was)
	}
	for h := range putBack {
		os.Remove(wasCopy(root, h))
	}
	cfg, err := c.Config(ctx)
	if err != nil {
		return err
	}
	// Only what git tracks can be committed as removed: a file the check-out never committed (or that was
	// already gone from the index) just goes.
	if keptInGit(ctx, c) {
		removed = tracked(ctx, root, removed)
	}
	if len(removed) == 0 {
		fmt.Printf("put back %s: nothing to commit\n", strings.Join(ids, ", "))
		return nil
	}
	rev, err := cockpit.Persist(ctx, cfg, removed, "checkout --remove: put back foton "+strings.Join(ids, ", "))
	if err != nil {
		return fmt.Errorf("recorder checkout --remove: the files are removed but not committed: %w", err)
	}
	fmt.Printf("put back %s: %d file(s), commit %s\n", strings.Join(ids, ", "), len(removed), short(rev.ID))
	return nil
}

func shorts(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = short(id)
	}
	return out
}

// keptInGit says whether git keeps this folder's files. A folder of another store (improve) can lie inside a git
// repository that has nothing to do with it: what git says there is about that repository.
func keptInGit(ctx context.Context, c *cockpit.Cockpit) bool {
	cfg, err := c.Config(ctx)
	if err != nil {
		return true // as before: the git call itself says what is wrong
	}
	mode := cfg.Raw.Repo.ModeOrDefault()
	return mode == "git" || mode == "github"
}

// tracked keeps the paths git's index holds.
func tracked(ctx context.Context, root string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", root, "ls-files", "-z", "--"}, paths...)...).Output()
	if err != nil {
		return paths // let the commit say what is wrong
	}
	in := map[string]bool{}
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			in[p] = true
		}
	}
	var keep []string
	for _, p := range paths {
		if in[filepath.ToSlash(p)] {
			keep = append(keep, p)
		}
	}
	return keep
}

// copyFile copies from to to with from's mode, making to's directory.
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, st.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// withUndo adds what an undo did to the error that caused it. A refusal stays a refusal (its code, exit 2)
// with the undo in its reason: the command line prints a refusal's reason only, so a wrapped one would
// lose what was undone.
func withUndo(cause error, said string) error {
	var r *cockpit.Refusal
	if errors.As(cause, &r) {
		c := *r
		c.Reason = r.Reason + "\n" + said
		return &c
	}
	return fmt.Errorf("%w\n%s", cause, said)
}

// diskHash is the file at a repo-relative path here, by its hash; false when nothing is there.
func diskHash(root string) func(string) (string, bool) {
	return func(path string) (string, bool) {
		h, err := fileHash(filepath.Join(root, path))
		return h, err == nil
	}
}

// refuseFirst refuses what needs no bytes, for every step of p not kept, before anything is written: a step
// signed by no key trusted here, and a file that must be fetched but has no locator and is not here (here:
// the hash at a path, as it will be when the step's files are written).
func refuseFirst(ctx context.Context, c *cockpit.Cockpit, p *plan, keep map[string]bool, verb string, here func(string) (string, bool)) error {
	for _, fid := range p.order {
		if keep[fid] {
			continue
		}
		f := p.fotons[fid]
		if f.SignerKeyID == "" {
			_, err := fetch(ctx, c, cockpit.FetchFotonRequest{ID: fid, Paths: []string{"\x00none"}})
			if err == nil {
				err = fmt.Errorf("recorder "+verb+": %s (%s) is signed by no key trusted here; nothing was written", short(fid), f.Cmd)
			}
			return err
		}
		for path, pl := range p.files {
			if pl.group.ID != fid || len(pl.file.Locators) > 0 {
				continue
			}
			if h, ok := here(path); ok && sameHash(h, pl.file.Hash) {
				continue // here already with the recorded bytes: nothing to fetch
			}
			return fmt.Errorf("recorder "+verb+": %s of %s (%s) has no place it can be fetched from (no locator), and is not here; nothing was written%s",
				path, short(fid), f.Cmd, onlyItsInputs(p.root, verb, here))
		}
	}
	return nil
}

// onlyItsInputs is what to run when a check-out stops at a file further back (one kept out with --hash-only), and the
// files its own step read can be had; else "".
func onlyItsInputs(f *cockpit.Foton, verb string, here func(string) (string, bool)) string {
	if verb != "checkout" {
		return ""
	}
	reads := 0
	for _, in := range f.Files {
		if in.Role != cockpit.RoleIn || strings.HasPrefix(in.Path, ".kton/") || isCorpus(f, in.Path) {
			continue
		}
		reads++
		if h, ok := here(in.Path); len(in.Locators) == 0 && !(ok && sameHash(h, in.Hash)) {
			return ""
		}
	}
	if reads == 0 {
		return ""
	}
	return ". A check-out brings a step with the steps it rests on; to bring only what this one read: cockpit recorder restore " + shownID(f.ID)
}
