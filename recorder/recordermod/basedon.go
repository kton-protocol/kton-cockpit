package recordermod

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// What a new step is based on, in git, where no backend keeps it (K3, decided 09.12.: signed into the new
// foton's corpus, like `; based_on:`). Two rules, nothing else:
//
//  1. A control stream an input of the step names a run it is based on (`; based_on: run1`): the version of
//     that run here, the one the check-out brought if run1's results came that way and are unchanged, else
//     the step that made run1's results as they are here.
//  2. A rerun of the same call that writes the same outputs rests on the version of those outputs it
//     replaces: the one the check-out brought (a rerun of an imported run2), else the newest earlier step of
//     that call that wrote them with other bytes than the rerun's (EDA v2 on EDA v1).

// corpusHook answers the core's ask before a publish signs (ADR-032): the entries the rules find, or a
// refusal naming the candidates when a rule finds two.
func corpusHook(ctx context.Context, ask module.CorpusAsk) ([]module.CorpusEntry, error) {
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: ask.Root})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	bs, err := basedOnFor(ctx, c, ask.Root, ask.Cmd, ask.Inputs, ask.Outputs)
	if err != nil {
		return nil, err
	}
	var out []module.CorpusEntry
	for _, b := range bs {
		out = append(out, module.CorpusEntry{ID: b.ID, Rule: b.Rule, Says: b.Says})
	}
	return out, nil
}

// basedOn is one entry for the new foton's corpus: the rule that gave it and what publish says about it.
type basedOn struct {
	ID   string `json:"id"`
	Rule string `json:"rule"` // based_on (a control stream's line) or rerun (the same call over the same outputs)
	Says string `json:"says"` // one line, shown before signing
}

var basedOnLine = regexp.MustCompile(`^\s*;\s*based_on\s*:\s*(\S+)`)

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
		for _, run := range basedOnNames(filepath.Join(root, in)) {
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
	// 2. a rerun of the same call over the same outputs: the check-out's version it replaces, else the newest
	// earlier step of the call
	rerun := false
	for _, o := range outputs {
		for i := len(man) - 1; i >= 0; i-- {
			if e := man[i]; e.Path == o && e.Call == cmd {
				add(e.Version, "rerun", "based on "+short(e.Version)+" (the checked-out version these outputs replace)")
				rerun = true
				break
			}
		}
	}
	if !rerun { // inputs only were checked out (--inputs-only): a checked-out input of the same call is that step
		for _, in := range inputs {
			for i := len(man) - 1; i >= 0 && !rerun; i-- {
				if e := man[i]; e.Path == in && e.Call == cmd {
					add(e.Version, "rerun", "based on "+short(e.Version)+" (the checked-out step this reruns)")
					rerun = true
				}
			}
		}
	}
	if !rerun {
		if id := earlierRun(ctx, c, root, cmd, outputs); id != "" {
			add(id, "rerun", "based on "+short(id)+" (the version these outputs replace)")
		}
	}
	return out, nil
}

// ambiguous refuses a based-on with more than one candidate, naming them.
func ambiguous(what string, ids []string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "recorder: %d versions of %s are here; the recorder picks none. Name the one this step is based on:", len(ids), what)
	for _, id := range ids {
		fmt.Fprintf(&b, "\n  --corpus %s", id)
	}
	return &cockpit.Refusal{Code: "recorder.based-on.ambiguous", Reason: b.String()}
}

// basedOnNames are the runs a control stream names in `; based_on:` lines; none for a file that is not one.
func basedOnNames(file string) []string {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	var names []string
	sc := bufio.NewScanner(f)
	for n := 0; sc.Scan() && n < 200; n++ { // the header of a control stream; a data file never says it
		if m := basedOnLine.FindStringSubmatch(sc.Text()); m != nil {
			names = append(names, strings.TrimSuffix(strings.TrimSuffix(m[1], ".mod"), ".ctl"))
		}
	}
	return names
}

// versionsOfRun are the versions here of run, and how they were found: the check-out's, while run's results
// are as it brought them; else the steps that made its .lst as it is (more than one: ambiguous). run is found
// next to the control stream that names it (dir), else in the nearest folder above that has it (a model in
// models/iiv/run3/ based on models/run2).
func versionsOfRun(ctx context.Context, c *cockpit.Cockpit, root string, man []entry, dir, run string) ([]string, string) {
	lst, h := "", ""
	for d := dir; ; d = path.Dir(d) {
		p := path.Clean(path.Join(d, run+".lst"))
		if !strings.HasPrefix(p, "../") && p != ".." {
			if got, err := fileHash(filepath.Join(root, filepath.FromSlash(p))); err == nil {
				lst, h = p, got
				break
			}
		}
		if d == "." || d == "/" || d == "" {
			return nil, ""
		}
	}
	for i := len(man) - 1; i >= 0; i-- {
		if e := man[i]; e.Path == lst && sameHash(e.Hash, h) {
			return []string{e.Version}, "as checked out"
		}
	}
	return producers(ctx, c, h), "the step that made " + lst + " as it is here"
}

// earlierRun is the newest trusted step of cmd that wrote one of outputs with other bytes than are here now.
func earlierRun(ctx context.Context, c *cockpit.Cockpit, root, cmd string, outputs []string) string {
	here := map[string]string{}
	for _, o := range outputs {
		if h, err := fileHash(filepath.Join(root, o)); err == nil {
			here[o] = h
		}
	}
	known := &fotonsHere{c: c, read: map[string]*cockpit.Foton{}}
	ids := known.all(ctx)
	for i := len(ids) - 1; i >= 0; i-- { // the feed is in arrival order: newest last
		f, err := known.foton(ctx, ids[i])
		if err != nil || f.Cmd != cmd {
			continue
		}
		for _, x := range f.Files {
			if h, ok := here[x.Path]; ok && x.Role == cockpit.RoleOut && !sameHash(h, x.Hash) {
				return f.ID
			}
		}
	}
	return ""
}
