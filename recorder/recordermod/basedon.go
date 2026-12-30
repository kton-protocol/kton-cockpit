package recordermod

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// What a new step is based on, in git, where no backend keeps it (K3, decided 09.12.: signed into the new
// foton's corpus, like `; based_on:`). Two rules, nothing else:
//
//  1. A control stream an input of the step names a run it is based on (`; based_on: run1`): the version of
//     that run here, the one the check-out brought if run1's results came that way and are unchanged, else
//     the step that made run1's results as they are here.
//  2. A rerun of the same call that writes the same outputs rests on the version of those outputs it
//     replaces: the one the check-out brought (a rerun of an imported run2), else the newest earlier step of
//     that call that wrote them with other bytes than the rerun's (EDA v2 on EDA v1). A run after base-on
//     that reads, unchanged, what base-on brought is based on that step whatever its arguments and outputs
//     (BaseOf: the step changed and run again, like a child step in improve): a new step whose corpus names
//     that step, not a claim that it reproduces it.

// corpusHook answers the core's ask before a publish signs (ADR-032): the entries the rules find, or a
// refusal naming the candidates when a rule finds two.
func corpusHook(ctx context.Context, ask module.CorpusAsk) ([]module.CorpusEntry, error) {
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: ask.Root})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	loadPublished(ctx, c) // a publish asks here first: no command of the recorder has read them
	bs, err := basedOnFor(ctx, c, ask.Root, ask.Cmd, ask.Inputs, ask.Outputs)
	if err != nil {
		return nil, err
	}
	var out []module.CorpusEntry
	for _, b := range bs {
		out = append(out, module.CorpusEntry{ID: signedBase(b.ID), Rule: b.Rule, Says: b.Says})
	}
	return out, nil
}

// basedOn is one entry for the new foton's corpus: the rule that gave it and what publish says about it.
type basedOn struct {
	ID   string `json:"id"`
	Rule string `json:"rule"` // based_on (a control stream's line) or rerun (the same call over the same outputs, or a run on what base-on brought)
	Says string `json:"says"` // one line, shown before signing
}

// basedOnFor gives the corpus entries for a step about to be published in root: its command, its inputs and
// outputs (repo-relative), the outputs already written here. A rule that finds two candidates for one
// based-on picks neither: a refusal names them, to be given by hand (--corpus).
func basedOnFor(ctx context.Context, c *cockpit.Cockpit, root, cmd string, inputs, outputs []string) ([]basedOn, error) {
	man, _ := readManifest(root)
	var out []basedOn
	seen := map[string]bool{}
	add := func(id, rule, says string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, basedOn{ID: id, Rule: rule, Says: says})
		}
	}
	// 1. `; based_on:` in a control stream the step read
	for _, in := range inputs {
		if ext := path.Ext(in); ext != ".mod" && ext != ".ctl" {
			continue // only a control stream says it; a listing echoes one and is not it (kton-review F3 #638)
		}
		for _, run := range watch.BasedOnNames(filepath.Join(root, in)) {
			ids, how := versionsOfRun(ctx, c, root, man, path.Dir(filepath.ToSlash(in)), run)
			switch len(ids) {
			case 0:
			case 1:
				add(ids[0], "based_on", "based on "+run+" ("+short(ids[0])+", "+how+")")
			default:
				return nil, ambiguous(run+" ("+in+" says ; based_on: "+run+")", ids)
			}
		}
	}
	// 2. a rerun of the same call rests on the version it replaces: the newer of the check-out's (by its
	// outputs, else by its inputs after --inputs-only) and the newest earlier step of the call published here
	var checked *entry
	for _, o := range outputs {
		if e := lastCheckedOut(man, o, cmd); e != nil {
			checked = e
			break
		}
	}
	for _, in := range inputs {
		if checked != nil {
			break
		}
		checked = lastCheckedOut(man, in, cmd)
	}
	if checked != nil {
		checked = newerCheckOut(ctx, c, man, checked, cmd, append(slices.Clone(inputs), outputs...))
	}
	// else the step a base-on brought these inputs of, the run's command and outputs its own (a change of
	// arguments, another output file): a new step based on that step
	// Also when a check-out or a select brought another version of the run before the base-on: the base the person
	// gave last counts, for a run of the base's own command or one that writes what the base wrote. Another step
	// that only shares an input with the base stays a rerun of its own version.
	var based, rebased *entry
	if checked == nil {
		if b, ok := BaseOf(root, inputs); ok {
			based = &entry{Version: b, FeedAt: baseFeedAt(man, b)}
		}
	} else if b := lastBase(man, inputs, broughtAt(man, checked.Version), func(b string) bool { return sameRun(ctx, c, b, cmd, outputs) }); b != "" && b != checked.Version {
		checked, rebased = nil, &entry{Version: b, FeedAt: baseFeedAt(man, b)}
	}
	at := checked
	if at == nil {
		at = based
	}
	if at == nil {
		at = rebased
	}
	local, after := earlierRun(ctx, c, root, cmd, outputs, checkedAt(at))
	switch {
	case local != "" && (at == nil || after):
		add(local, "rerun", "based on "+short(local)+" (the version these outputs replace)")
	case checked != nil:
		add(checked.Version, "rerun", "based on "+short(checked.Version)+" (the checked-out version this reruns)")
	case rebased != nil:
		add(rebased.Version, "rerun", "based on "+short(rebased.Version)+" (the step base-on named, after the version checked out here before)")
	case based != nil:
		add(based.Version, "rerun", "based on "+short(based.Version)+" (it read, unchanged, inputs that base-on brought from that step; every such run is based on it until checkout --remove "+shownID(based.Version)+")")
	}
	return out, nil
}

// signedBase is the id a new step's corpus names a record here by: the one it was published as, which everybody can
// follow. Where two records here stand for one foton it is the record's own: the store could not tell which of the two
// steps the new one belongs under.
func signedBase(id string) string { return shownID(id) }

// ambiguous refuses a based-on with more than one candidate, naming them.
func ambiguous(what string, ids []string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "recorder: %d versions of %s are here; the recorder picks none. Name the one this step is based on:", len(ids), what)
	for _, id := range ids {
		signed := signedBase(id)
		fmt.Fprintf(&b, "\n  --corpus %s", signed)
		if p := publisherID(id); p != signed {
			fmt.Fprintf(&b, "   published as %s", p)
		}
	}
	return &cockpit.Refusal{Code: "recorder.based-on.ambiguous", Reason: b.String()}
}

// versionsOfRun are the versions here of run, and how they were found. run is looked for next to the control
// stream that names it (dir) and in every folder above (a model in models/iiv/run3/ based on models/run2); a
// run of that name at two levels is two candidates, and the recorder picks none (kton-review F2 #638).
func versionsOfRun(ctx context.Context, c *cockpit.Cockpit, root string, man []entry, dir, run string) ([]string, string) {
	var ids, hows []string
	for d := dir; ; d = path.Dir(d) {
		// the run beside the model (models/run2.lst), or in a folder of its own beside it, the layout New run
		// and PsN make (model/pk/run3/run3.lst for model/pk/run5/run5.ctl; the THEO-101 demo, 15.12.)
		for _, lst := range []string{path.Clean(path.Join(d, run+".lst")), path.Clean(path.Join(d, run, run+".lst"))} {
			if strings.HasPrefix(lst, "../") || lst == ".." {
				continue
			}
			if h, err := fileHash(filepath.Join(root, filepath.FromSlash(lst))); err == nil {
				got, how := versionsAt(ctx, c, man, lst, h)
				for _, id := range got {
					if !slices.Contains(ids, id) {
						ids = append(ids, id)
					}
				}
				hows = append(hows, how)
			}
		}
		if d == "." || d == "/" || d == "" {
			break
		}
	}
	return ids, strings.Join(hows, "; ")
}

// versionsAt are the versions of the results lst with hash h: the check-out's while unchanged, else its
// producers.
func versionsAt(ctx context.Context, c *cockpit.Cockpit, man []entry, lst, h string) ([]string, string) {
	for i := len(man) - 1; i >= 0; i-- {
		if e := man[i]; e.Path == lst && sameHash(e.Hash, h) {
			return []string{e.Version}, "as checked out"
		}
	}
	return producers(ctx, c, h), "the step that made " + lst + " as it is here"
}

// lastCheckedOut is the manifest's entry for path brought by a step of cmd, nil when none.
func lastCheckedOut(man []entry, p, cmd string) *entry {
	for i := len(man) - 1; i >= 0; i-- {
		if man[i].Path == p && man[i].Call == cmd {
			return &man[i]
		}
	}
	return nil
}

// baseFeedAt is where the base-on of foton stands in the feed: the FeedAt of the lines it marked.
func baseFeedAt(man []entry, foton string) string {
	at := ""
	for _, e := range man {
		if e.Base == foton && e.FeedAt != "" {
			at = e.FeedAt
		}
	}
	return at
}

// lastBase is the step the newest base-on after the act since named, of those that brought one of inputs and whose
// step is this run (same); "" when none. An input changed since counts too: changing it is what base-on is for.
func lastBase(man []entry, inputs []string, since int, same func(foton string) bool) string {
	foton, act := "", since
	for _, e := range man {
		if e.Base != "" && e.BaseAct > act && slices.Contains(inputs, e.Path) && same(e.Base) {
			foton, act = e.Base, e.BaseAct
		}
	}
	return foton
}

// broughtAt is the newest act that brought version, or a file for it: a restore or a check-out --inputs-only brings
// only inputs, some of them made by other steps, and leaves the line of the version's output as it was.
func broughtAt(man []entry, version string) int {
	act := 0
	for _, e := range man {
		if e.Version == version || e.ActOf == version {
			act = max(act, e.Act)
		}
	}
	return act
}

// newerCheckOut is the version of cmd a check-out or a restore brought after checked, else checked: one that brings
// only inputs leaves the output's line, and with it checked, as it was. A base-on's lines are lastBase's.
func newerCheckOut(ctx context.Context, c *cockpit.Cockpit, man []entry, checked *entry, cmd string, paths []string) *entry {
	since := broughtAt(man, checked.Version)
	for _, e := range man {
		if e.Act <= since || e.BaseAct == e.Act || !slices.Contains(paths, e.Path) {
			continue
		}
		v := ""
		if e.Call == cmd {
			v = e.Version
		} else if e.ActOf != "" {
			if f, err := fotonOf(ctx, c, e.ActOf); err == nil && f.Cmd == cmd {
				v = e.ActOf
			}
		}
		if v != "" {
			checked, since = &entry{Version: v, FeedAt: e.FeedAt, Act: e.Act}, e.Act
		}
	}
	return checked
}

// sameRun: a run of cmd writing outputs is the step foton run again, changed: foton ran the same command or wrote
// one of the outputs. A foton that cannot be read here is not judged: no.
func sameRun(ctx context.Context, c *cockpit.Cockpit, foton, cmd string, outputs []string) bool {
	f, err := fotonOf(ctx, c, foton)
	if err != nil {
		return false
	}
	if f.Cmd == cmd {
		return true
	}
	files := filesOf(f)
	for _, o := range outputs {
		if x, ok := files[filepath.ToSlash(o)]; ok && x.Role == cockpit.RoleOut {
			return true
		}
	}
	return false
}

// checkedAt is where a check-out stands in the feed: its FeedAt; "" for none or a line from before FeedAt.
func checkedAt(e *entry) string {
	if e == nil {
		return ""
	}
	return e.FeedAt
}

// earlierRun is the newest trusted step of cmd that wrote one of outputs with other bytes than are here now,
// and whether it came after the record feedAt in the feed ("start": after anything; "": not known, so not).
func earlierRun(ctx context.Context, c *cockpit.Cockpit, root, cmd string, outputs []string, feedAt string) (string, bool) {
	here := map[string]string{}
	for _, o := range outputs {
		if h, err := fileHash(filepath.Join(root, o)); err == nil {
			here[o] = h
		}
	}
	known := &fotonsHere{c: c, read: map[string]*cockpit.Foton{}}
	ids := known.all(ctx)
	at := -1 // the index of feedAt
	for i, id := range ids {
		if id == feedAt {
			at = i
		}
	}
	for i := len(ids) - 1; i >= 0; i-- { // the feed is in arrival order: newest last
		f, err := known.foton(ctx, ids[i])
		if err != nil || f.Cmd != cmd {
			continue
		}
		for _, x := range f.Files {
			if h, ok := here[x.Path]; ok && x.Role == cockpit.RoleOut && !sameHash(h, x.Hash) {
				return f.ID, feedAt == "start" || (at >= 0 && i > at)
			}
		}
	}
	return "", false
}
