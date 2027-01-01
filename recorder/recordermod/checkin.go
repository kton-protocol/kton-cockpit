package recordermod

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// `cockpit recorder check-in <file>` keeps a result with its story on the person's branch (FLOWS.md part 4, VIEWS V1):
// it starts from the result, walks back through the folder's trace to the steps that made it, and lists the
// unpublished ones (new), the published ones it rests on (checked in), and the files that changed here but are
// not part of it. Without --json it publishes the new steps, oldest first, each through the core's own publish
// with its description and rationale as claims: one step, its two commits, on the branch. A step whose files
// changed since it ran is not checked in (MH 15.12.: rerun it first); a field an assistant drafted is not signed
// until the person confirms it (VIEWS V2); an input the repository ignores, or the person names with
// --hash-only, is recorded by its hash and never committed (FLOWS.md part 2).

type checkInOpts struct {
	json, confirm bool
	describe, why []string
	// hashOnly are inputs the person keeps out of the repository, as given
	hashOnly []string
}

func parseCheckIn(args []string) (*checkInOpts, []string, error) {
	o := &checkInOpts{}
	fs := flag.NewFlagSet("recorder check-in", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.confirm, "confirm-drafts", false, "")
	fs.Var(many{&o.describe}, "describe", "")
	fs.Var(many{&o.why}, "rationale", "")
	fs.Var(many{&o.hashOnly}, "hash-only", "")
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, nil, fmt.Errorf("recorder check-in: %w", err)
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	return o, pos, nil
}

// checkInAnswer is what check-in --json says, and what check-in publishes.
type checkInAnswer struct {
	File   string `json:"file"`
	Hash   string `json:"hash"`
	Says   string `json:"says"`
	Person string `json:"person"`
	// Recording is off while the folder's recording is switched off (record off).
	Recording string `json:"recording"`
	// New are the unpublished steps the result rests on, oldest first.
	New []newStep `json:"new"`
	// CheckedIn are the published steps it rests on, by foton id.
	CheckedIn []checkedInStep `json:"checkedIn"`
	// Origins are files no step here made: they came in from outside (delivered data, scripts).
	Origins []stepFile `json:"origins"`
	// NotPart are files changed here that are not part of this result.
	NotPart []string `json:"notPart"`
	// NotPartNote says why NotPart is not known, when it is not: an empty list then does not mean that nothing changed.
	NotPartNote string `json:"notPartNote,omitempty"`
	// WordsOnCheckedIn are the --describe and --rationale that name no new step but a checked-in one: words about
	// a step already published (one published without words, as the nmfe shim's check-in of a data step).
	WordsOnCheckedIn []checkedInWord `json:"wordsOnCheckedIn,omitempty"`
}

type stepFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	// From is the step that made the version used: a new step's id or a foton.
	From string `json:"from,omitempty"`
	// NotCommitted: the repository ignores the file (.gitignore), or the person keeps it out (--hash-only); it is
	// known by its hash, never committed.
	NotCommitted bool `json:"notCommitted,omitempty"`
}

type newStep struct {
	ID string `json:"id"`
	// Key is how --describe and note name the step: the script it ran, else its command; own among the new steps
	// (ownKeys), so --describe KEY selects exactly this step.
	Key         string     `json:"key"`
	Command     string     `json:"command"`
	Cwd         string     `json:"cwd,omitempty"`
	Inputs      []stepFile `json:"inputs"`
	Outputs     []stepFile `json:"outputs"`
	Description string     `json:"description,omitempty"`
	Rationale   string     `json:"rationale,omitempty"`
	// Drafted says who drafted the description or rationale: unsigned until the person confirms it.
	Drafted string `json:"drafted,omitempty"`
	// Agent and Waiting mark a step an assistant's session ran: agent of <person>, waiting for <person>.
	Agent     string `json:"agent,omitempty"`
	AgentName string `json:"agentName,omitempty"` // the agent as its session named itself (KTON_AGENT)
	Waiting   string `json:"waiting,omitempty"`
	// SameAs are published steps that made the same bytes.
	SameAs []string `json:"sameAs,omitempty"`
	// Changed says which of its files differ here from the run: such a step is rerun before it is checked in.
	Changed []string `json:"changed,omitempty"`
	// Notes say what the record of this step does not show; they stop nothing.
	Notes []string `json:"notes,omitempty"`

	step  *traceStep
	draft *watch.Note
	// overwritten are the outputs that hold other bytes here now: a rerun of the step replaces them
	overwritten []string
	// edited are the inputs that were not as a recorded step wrote them, changed by nothing recorded
	edited []string
}

type checkedInStep struct {
	ID      string `json:"id"`
	Command string `json:"command,omitempty"`
	Path    string `json:"path"` // the file of this result it made

	step *traceStep // the recorded run, when it was checked in from here
}

func cmdCheckIn(ctx context.Context, args []string) error {
	o, pos, err := parseCheckIn(args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usage("check-in")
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
	abs, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("recorder check-in: %s is not in this checkout", pos[0])
	}
	a, err := planCheckIn(ctx, c, root, filepath.ToSlash(rel))
	if err != nil {
		return err
	}
	if err := keepOut(ctx, c, root, a, o.hashOnly); err != nil {
		return err
	}
	w, err := checkInWords(ctx, c, root, a, o)
	if err != nil {
		return err
	}
	if o.json {
		return printJSON(a)
	}
	return publishCheckIn(ctx, c, root, a, o, w)
}

// planCheckIn finds what check-in of path would publish; it writes nothing.
func planCheckIn(ctx context.Context, c *cockpit.Cockpit, root, path string) (*checkInAnswer, error) {
	h, err := fileHash(filepath.Join(root, path))
	if err != nil {
		return nil, fmt.Errorf("recorder check-in: %w", err)
	}
	steps, err := readTrace(root)
	if err != nil {
		return nil, fmt.Errorf("recorder check-in: the folder's trace: %w", err)
	}
	local := openCheckInState(root)
	notes := openDrafts(root)
	a := &checkInAnswer{File: path, Hash: h, Person: person(ctx, c), Recording: "on",
		New: []newStep{}, CheckedIn: []checkedInStep{}, Origins: []stepFile{}, NotPart: []string{}}
	if recordingOff(root) {
		a.Recording = "off"
	}
	fresh := map[string]*traceStep{}
	from := map[string]string{} // path\x00hash -> the step or foton that made that version
	seen := map[string]bool{}
	checked := map[string]bool{}
	var origins []stepFile
	var need func(p, hash string)
	need = func(p, hash string) {
		k := p + "\x00" + strings.TrimPrefix(hash, "sha256:")
		if seen[k] {
			return
		}
		seen[k] = true
		// published says the published steps ids, which made these bytes, as checked in; false when there are none
		published := func(ids []string) bool {
			if len(ids) == 0 {
				return false
			}
			from[k] = ids[0]
			for _, id := range ids {
				if checked[id] {
					continue
				}
				checked[id] = true
				cs := checkedInStep{ID: id, Path: p}
				if f, err := fotonOf(ctx, c, id); err == nil && f != nil {
					cs.Command = f.Cmd
				}
				a.CheckedIn = append(a.CheckedIn, cs)
			}
			return true
		}
		if made := madeBy(steps, root, p, hash); made != nil {
			id := local.Steps[made.ID]
			if id == "" {
				// the same step as one checked in from here, run again: the same command on the same files by path
				// and hash (a foton names its files by both), so it signs that record; a run on a renamed copy is
				// another step
				id = sameAsCheckedIn(steps, local, made)
			}
			if id != "" {
				// checked in from here before: greyed in the story, and what it rests on with it
				from[k] = id
				if !checked[id] {
					checked[id] = true
					a.CheckedIn = append(a.CheckedIn, checkedInStep{ID: id, Command: made.Command, Path: p, step: made})
					for _, in := range made.Reads {
						need(in.Path, in.Hash)
					}
				}
				return
			}
			// published already, by another way than a check-in from here (a `cockpit improve` call publishes
			// itself): a published step of another command holds this file, by path, as it is now, so the recorded
			// run is no new step. The same command publishing the same bytes is a rerun (it signs the same record): it
			// stays new, so its description and its agent can still be given. A published step that read another
			// file than the run (the same script on a renamed copy of its input) is another step, not this run. A
			// step that a tool ran elsewhere
			// and logged itself (the improve module's nmfe75: the command it logs is the one it publishes) is
			// that published record, not a rerun of it.
			ids := publishedElsewhere(ctx, c, made, p, hash)
			if len(ids) == 0 && made.Remote != "" {
				ids = producers(ctx, c, hash)
			}
			if published(ids) {
				return
			}
			from[k] = made.ID
			if fresh[made.ID] == nil {
				fresh[made.ID] = made
				for _, in := range made.Reads {
					need(in.Path, in.Hash)
				}
			}
			return
		}
		if published(producers(ctx, c, hash)) {
			return
		}
		origins = append(origins, stepFile{Path: p, Hash: hash})
	}
	need(path, h)
	if len(fresh) == 0 && len(a.CheckedIn) == 0 {
		if by := lastWriter(steps, path); by != nil {
			var mtime int64
			if fi, err := os.Stat(filepath.Join(root, path)); err == nil {
				mtime = fi.ModTime().UnixNano()
			}
			return nil, fmt.Errorf("recorder check-in: %s: no recorded step made it as it is now: %s wrote it, and it was changed after that by nothing recorded here (an edit by hand%s?); "+
				"to keep the change, make it in a script that reads %s as it was written and writes a new file, and check that one in; to drop it, run %s again and check in", path, by.Command, orQuiet(steps, mtime), path, by.Command)
		}
		return nil, fmt.Errorf("recorder check-in: %s: no recorded step made it as it is now (was it run here with recording on?)", path)
	}
	// the files the repository keeps out: known by hash, never committed
	var paths []string
	for _, s := range fresh {
		for _, f := range s.Reads {
			paths = append(paths, f.Path)
		}
	}
	for _, f := range origins {
		paths = append(paths, f.Path)
	}
	ignored := ignoredPaths(ctx, c, paths)
	var order []*traceStep
	for _, s := range fresh {
		order = append(order, s)
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].Start < order[j].Start })
	order = producersFirst(order, from)
	for _, s := range order {
		n := newStep{ID: s.ID, Key: stepKey(s), Command: s.Command, Cwd: s.Cwd, Inputs: []stepFile{}, Outputs: []stepFile{}, step: s}
		for _, p := range s.Mixed {
			n.Changed = append(n.Changed, p+" changed while it ran: it met two versions of it and a record names one")
		}
		for _, p := range s.unseen {
			n.Notes = append(n.Notes, p+" was started with a pipe as its input, and what wrote into the pipe was not recorded; if "+p+" read from it, this record does not name that input")
		}
		for _, f := range s.Reads {
			n.Inputs = append(n.Inputs, stepFile{Path: f.Path, Hash: f.Hash, NotCommitted: ignored[f.Path],
				From: from[f.Path+"\x00"+strings.TrimPrefix(f.Hash, "sha256:")]})
			if by := wroteOtherwise(steps, s, f); by == nil || n.Inputs[len(n.Inputs)-1].From != "" {
				// from outside, or as a step left it
			} else if personal(f.Path) {
				n.Notes = append(n.Notes, f.Path+" was edited after "+by.Command+" wrote it; the record has it as it ran")
			} else if q := quietWriter(steps, f.seen); q != "" {
				n.Notes = append(n.Notes, f.Path+" was not as "+by.Command+" wrote it; "+q+", a program the recorder cannot see into, ran then and may have changed it")
			} else {
				n.Changed = append(n.Changed, f.Path+" was not as "+by.Command+" wrote it, and nothing recorded here changed it (an edit by hand"+orQuiet(steps, f.seen)+"?)")
				n.edited = append(n.edited, f.Path)
			}
			if now, err := fileHash(filepath.Join(root, f.Path)); err != nil {
				n.Changed = append(n.Changed, f.Path+" is gone since this run")
			} else if f.Hash == "" || !sameHash(now, f.Hash) {
				n.Changed = append(n.Changed, f.Path+" changed since this run"+changedBy(steps, s, root, f.Path, now))
			}
		}
		for _, f := range s.Writes {
			n.Outputs = append(n.Outputs, stepFile{Path: f.Path, Hash: f.Hash})
			if now, err := fileHash(filepath.Join(root, f.Path)); err != nil {
				n.Changed = append(n.Changed, f.Path+" is gone since this run")
			} else if f.Hash == "" || !sameHash(now, f.Hash) {
				n.Changed = append(n.Changed, f.Path+" changed since this run"+changedBy(steps, s, root, f.Path, now))
				n.overwritten = append(n.overwritten, f.Path)
			}
			for _, r := range s.Replaced {
				if r.Path != f.Path {
					continue
				}
				if by := madeBefore(steps, s, r); by != nil {
					n.Notes = append(n.Notes, "it read "+r.Path+" before it wrote it; that version, made by "+by.Command+", is not in this record")
				}
			}
			for _, id := range producers(ctx, c, f.Hash) {
				if !contains(n.SameAs, id) {
					n.SameAs = append(n.SameAs, id)
				}
			}
		}
		if s.Agent != "" {
			n.Agent, n.AgentName = "agent of "+a.Person+" ("+s.Agent+")", s.Agent
			n.Waiting = "waiting for " + a.Person
		}
		if d, ok := notes.Get(s.ID); ok {
			n.Description, n.Rationale = d.Description, d.Rationale
			if drafted(d) {
				dd := d
				n.draft = &dd
				n.Drafted = "drafted by " + d.By + " · review before checking in"
				n.Waiting = "waiting for " + a.Person
			}
		}
		a.New = append(a.New, n)
	}
	ownKeys(a.New)
	for _, f := range origins {
		f.NotCommitted = ignored[f.Path]
		a.Origins = append(a.Origins, f)
	}
	a.NotPart, a.NotPartNote = notPart(ctx, c, root, a)
	a.Says = fmt.Sprintf("%s comes from %s: %d new, %d already checked in.", path, plural(len(a.New)+len(a.CheckedIn), "step"), len(a.New), len(a.CheckedIn))
	return a, nil
}

// lastWriter is the latest step that wrote path, whatever it wrote; nil when none did.
func lastWriter(steps []*traceStep, path string) *traceStep {
	for _, s := range slices.Backward(steps) {
		if _, ok := s.write(path); ok {
			return s
		}
	}
	return nil
}

// madeBefore is the latest step before s that wrote f as s read it, nil when there is none.
func madeBefore(steps []*traceStep, s *traceStep, f traceFile) *traceStep {
	for _, o := range slices.Backward(steps) {
		if o == s {
			continue
		}
		if w, ok := o.write(f.Path); ok && sameHash(w.Hash, f.Hash) && (o.Start < s.Start || f.seen != 0 && f.seen == w.left.mtime) {
			return o
		}
	}
	return nil
}

// personal says whether p is a script, control stream or model by its name: a file a person writes. A settings file is
// not among them, since a script can write its results into one.
func personal(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".yaml", ".yml", ".toml":
		return false
	case ".stan", ".cpp", ".sas", ".mlxtran", ".m", ".do":
		return true
	}
	return watch.IsCodeFile(p)
}

// quietWriter is the program that logs nothing and can have left a file with this mtime, "" when there is none.
func quietWriter(steps []*traceStep, mtime int64) string {
	if mtime == 0 {
		return ""
	}
	for _, o := range steps {
		if q := o.wroteQuietly(mtime); q != "" {
			return q
		}
	}
	return ""
}

// orQuiet names the last program that logs nothing, was started before mtime and ended nobody knows when, for the
// question what changed a file: such a program can have run for longer than quietSlack.
func orQuiet(steps []*traceStep, mtime int64) string {
	var last span
	for _, o := range steps {
		for _, q := range o.quiet {
			if q.program == "cockpit" || q.program == "ktonwatch" {
				continue // kton's own, which Positron's extension starts all the time
			}
			if q.until == 0 && q.from > last.from && q.from < mtime {
				last = q
			}
		}
	}
	if last.program == "" {
		return ""
	}
	return ", or " + last.program + ", which the recorder cannot see into"
}

// wroteOtherwise is the latest step before s that wrote f with other bytes than s read, nil when there is none. For a
// script or control stream that is daily work and no reason to refuse: a person copies one and edits the copy.
func wroteOtherwise(steps []*traceStep, s *traceStep, f traceFile) *traceStep {
	for _, o := range slices.Backward(steps) {
		if o == s {
			continue
		}
		if w, ok := o.write(f.Path); ok && !sameHash(w.Hash, f.Hash) && (o.Start < s.Start || newer(f.seen, w.left.mtime)) {
			return o
		}
	}
	return nil
}

// producersFirst keeps the order of steps, but puts a step after the ones that made what it read, whatever the clock
// says: a clock can step back between two runs, and a console's command can seem to start before it was typed. from
// names the step that made a version (path\x00hash).
func producersFirst(steps []*traceStep, from map[string]string) []*traceStep {
	byID := map[string]*traceStep{}
	for _, s := range steps {
		byID[s.ID] = s
	}
	out := make([]*traceStep, 0, len(steps))
	placed := map[string]bool{}
	var place func(s *traceStep)
	place = func(s *traceStep) {
		if placed[s.ID] {
			return
		}
		placed[s.ID] = true
		for _, in := range s.Reads {
			if by := byID[from[in.Path+"\x00"+strings.TrimPrefix(in.Hash, "sha256:")]]; by != nil {
				place(by)
			}
		}
		out = append(out, s)
	}
	for _, s := range steps {
		place(s)
	}
	return out
}

// newer says whether one version of a file is later than another, by their mtimes; false when one is not known. The start
// of a step alone does not tell which came first: under WSL the clock steps back by seconds, also while a step runs.
func newer(a, b int64) bool { return a != 0 && b != 0 && a > b }

// versionTime is the mtime of path as s left it, else as s read it; 0 when it is not known.
func versionTime(s *traceStep, path string) int64 {
	if w, ok := s.write(path); ok {
		return w.left.mtime
	}
	for _, r := range s.Reads {
		if r.Path == path {
			return r.seen
		}
	}
	return 0
}

// changedBy says what left path as it is here now (hash), after step s read or wrote it otherwise: the recorded command, or
// that none here did. One that ran before s did not: its bytes were put back.
func changedBy(steps []*traceStep, s *traceStep, root, path, hash string) string {
	mine := versionTime(s, path)
	var after []*traceStep
	for _, o := range steps {
		if o == s {
			continue
		}
		if w, ok := o.write(path); ok && (o.Start > s.Start || newer(w.left.mtime, mine)) {
			after = append(after, o)
		}
	}
	if by := madeBy(after, root, path, hash); by != nil {
		return ", by " + by.Command
	}
	return ", by nothing recorded here (an edit by hand?)"
}

// rerunAdvice is what to do about a step whose files changed. A rerun writes its outputs again, over a correction made
// to one since: that is said first, with the way that keeps the correction.
func rerunAdvice(n newStep) string {
	if n.step != nil && len(n.step.Mixed) > 0 {
		return "run what comes after that change as a command of its own, then check in"
	}
	if len(n.edited) > 0 && len(n.overwritten) == 0 {
		f := andList(n.edited)
		return "to keep the change, make it in a script that reads " + f + " as it was written and writes a new file, or give a file from outside a name of its own; then run this step on that file, and check in"
	}
	if len(n.overwritten) == 0 {
		return "rerun it, then check in"
	}
	f := andList(n.overwritten)
	return "a rerun overwrites that change to " + f + ". To keep the change, make it in a script that reads " + f +
		" and writes a new file, and use that file from there on; then rerun this step and the ones after it, and check in"
}

// publishedElsewhere are the published steps whose command is not the recorded step's, whose inputs the recorded step
// read by path and hash, and which made path with these bytes (hash). The same bytes in another folder are another file.
func publishedElsewhere(ctx context.Context, c *cockpit.Cockpit, s *traceStep, path, hash string) []string {
	var ids []string
	for _, id := range producers(ctx, c, hash) {
		f, err := fotonOf(ctx, c, id)
		if err != nil || f == nil || strings.TrimSpace(f.Cmd) == strings.TrimSpace(s.Command) {
			continue
		}
		// it names all its files from one folder: the project's, or the one s ran in
		if slices.ContainsFunc([]string{"", s.Cwd}, func(from string) bool {
			return readAll(s, f.Files, from) && slices.ContainsFunc(f.Files, func(file cockpit.FotonFile) bool {
				return file.Role != cockpit.RoleIn && sameHash(file.Hash, hash) && namesPath(from, file.Path, path)
			})
		}) {
			ids = append(ids, id)
		}
	}
	return ids
}

// namesPath says whether named, a file of a published step that names its files from the folder from, is path.
func namesPath(from, named, path string) bool {
	return filepath.ToSlash(filepath.Join(from, named)) == path
}

// readAll says whether the recorded step read every input of a published step that names its files from the folder from,
// by path and hash: a foton names its files by both, so a step on another input path (a renamed copy, the same bytes) is
// another step.
func readAll(s *traceStep, files []cockpit.FotonFile, from string) bool {
	for _, file := range files {
		if file.Role != cockpit.RoleIn {
			continue
		}
		read := false
		for _, in := range s.Reads {
			if namesPath(from, file.Path, in.Path) && sameHash(in.Hash, file.Hash) {
				read = true
				break
			}
		}
		if !read {
			return false
		}
	}
	return true
}

// sameAsCheckedIn is the foton of a step checked in from here that s is the same step as: the same command, run
// where it ran, reading and writing the same files by path and hash. "" when there is none.
func sameAsCheckedIn(steps []*traceStep, local *checkInState, s *traceStep) string {
	for _, o := range steps {
		id := local.Steps[o.ID]
		if id == "" || o == s || strings.TrimSpace(o.Command) != strings.TrimSpace(s.Command) || o.Cwd != s.Cwd ||
			!sameFiles(o.Reads, s.Reads) || !sameFiles(o.Writes, s.Writes) {
			continue
		}
		return id
	}
	return ""
}

// sameFiles says whether a and b are the same files by path and hash, in any order.
func sameFiles(a, b []traceFile) bool {
	if len(a) != len(b) {
		return false
	}
	at := map[string]string{}
	for _, f := range a {
		at[f.Path] = strings.TrimPrefix(f.Hash, "sha256:")
	}
	for _, f := range b {
		if h, ok := at[f.Path]; !ok || f.Hash == "" || h != strings.TrimPrefix(f.Hash, "sha256:") {
			return false
		}
	}
	return true
}

// missingTemplates are the templates the steps' descriptions and rationales, and the words to say about checked-in
// steps, need that the project does not allow.
func missingTemplates(ctx context.Context, c *cockpit.Cockpit, steps []newStep, desc, why map[string]string, words []checkedInWord) []string {
	need := map[string]bool{}
	for _, w := range words {
		if w.Status == wordToSay {
			need[w.Template] = true
		}
	}
	for _, n := range steps {
		d, ok := desc[n.ID]
		if !ok {
			d = n.Description
		}
		r, ok := why[n.ID]
		if !ok {
			r = n.Rationale
		}
		if strings.TrimSpace(d) != "" {
			need["describes"] = true
		}
		if strings.TrimSpace(r) != "" {
			need["rationale"] = true
		}
	}
	if len(need) == 0 {
		return nil
	}
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil // the publish says what is wrong
	}
	var out []string
	for _, t := range []string{"describes", "rationale"} {
		if need[t] && !slices.Contains(cfg.Raw.Claims.AllowedTemplates, t) {
			out = append(out, t)
		}
	}
	return out
}

// publishCheckIn publishes the plan's new steps, oldest first, with what was described, and says the words given
// about checked-in steps (checkInWords).
func publishCheckIn(ctx context.Context, c *cockpit.Cockpit, root string, a *checkInAnswer, o *checkInOpts, w *givenWords) error {
	desc, why := w.desc, w.why
	// refuse before anything is written: a run whose files changed, a drafted field nobody reviewed
	var problems []string
	for _, n := range a.New {
		if len(n.Changed) > 0 {
			problems = append(problems, fmt.Sprintf("%s (%s): %s; %s", n.Key, n.Command, strings.Join(n.Changed, ", "), rerunAdvice(n)))
		}
		if n.draft != nil && !o.confirm {
			var fields []string
			if _, given := desc[n.ID]; !given && n.draft.Description != "" {
				fields = append(fields, "description")
			}
			if _, given := why[n.ID]; !given && n.draft.Rationale != "" {
				fields = append(fields, "rationale")
			}
			if len(fields) > 0 {
				problems = append(problems, fmt.Sprintf("%s (%s): the %s drafted by %s is unreviewed; read it with --json, then --confirm-drafts, or give your own with --describe '%s=…'",
					n.Key, n.Command, strings.Join(fields, " and "), n.draft.By, n.Key))
			}
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("recorder check-in: %s is not checked in, nothing was written:\n  %s", a.File, strings.Join(problems, "\n  "))
	}
	// the descriptions and rationales are signed with the describes and rationale templates: a project that does
	// not allow them is told how before anything is written
	if missing := missingTemplates(ctx, c, a.New, desc, why, a.WordsOnCheckedIn); len(missing) > 0 {
		return fmt.Errorf("recorder check-in: %s is not checked in, nothing was written: this project does not allow the %s template%s; run `cockpit recorder record on` (it adds them), then check in again",
			a.File, andList(missing), map[bool]string{true: "s", false: ""}[len(missing) > 1])
	}
	if err := sayOnCheckedIn(ctx, c, a); err != nil {
		return err
	}
	if len(a.New) == 0 {
		fmt.Printf("%s: nothing new to check in; it comes from %s already checked in\n", a.File, plural(len(a.CheckedIn), "step"))
		return nil
	}
	for _, n := range a.New {
		for _, note := range n.Notes {
			fmt.Printf("note: %s: %s\n", n.Command, note)
		}
	}
	if out := notCommitted(a.New); len(out) > 0 {
		fmt.Printf("known by hash only, not stored: %s\n", strings.Join(out, ", "))
	}
	local := openCheckInState(root)
	notes := openDrafts(root)
	var last string
	for _, n := range a.New {
		d, ok := desc[n.ID]
		if !ok {
			d = n.Description
		}
		r, ok := why[n.ID]
		if !ok {
			r = n.Rationale
		}
		req, err := publishRequest(n, d, r, a.Person)
		if err != nil {
			return err
		}
		res, err := c.Publish(ctx, req)
		if err != nil {
			if strings.Contains(err.Error(), "allowed claim templates") {
				return fmt.Errorf("recorder check-in: %s (%s): %w; run `cockpit recorder record on` (it adds the recorder's templates), then check in again", n.Key, n.Command, err)
			}
			return fmt.Errorf("recorder check-in: %s (%s): %w", n.Key, n.Command, err)
		}
		local.Steps[n.ID] = res.FotonID
		local.ranIn(res.FotonID, n.Cwd)
		if err := local.save(); err != nil {
			return err
		}
		if n.draft != nil {
			notes.Put(n.ID, watch.Note{}) // signed now: the draft is gone
		}
		last = res.Revision
		fmt.Printf("checked in %s as %s\n", n.Command, res.FotonID)
	}
	at := ""
	if last != "" {
		at = " · commit " + short(last)
	}
	fmt.Printf("Checked in %s with %s%s on your branch\n", a.File, plural(len(a.New), "new step"), at)
	return nil
}

// publishRequest is the core's publish of one new step: its files relative to where it ran, its command, its
// words as claims, the person who checks it in on its commits.
func publishRequest(n newStep, desc, why, who string) (cockpit.PublishRequest, error) {
	req := cockpit.PublishRequest{Cmd: n.Command, Base: n.Cwd}
	at := func(p string) (string, error) {
		if n.Cwd == "" {
			return p, nil
		}
		r, err := filepath.Rel(n.Cwd, p)
		if err != nil || !filepath.IsLocal(r) {
			return "", fmt.Errorf("recorder check-in: %s (%s) ran in %s but touched %s above it: not checked in", n.Key, n.Command, n.Cwd, p)
		}
		return filepath.ToSlash(r), nil
	}
	for _, f := range n.Inputs {
		p, err := at(f.Path)
		if err != nil {
			return req, err
		}
		req.Inputs = append(req.Inputs, p)
		if f.NotCommitted {
			req.HashOnly = append(req.HashOnly, p)
		}
	}
	for _, f := range n.Outputs {
		p, err := at(f.Path)
		if err != nil {
			return req, err
		}
		req.Outputs = append(req.Outputs, p)
	}
	if strings.TrimSpace(desc) != "" {
		req.Claims = append(req.Claims, cockpit.PublishClaim{Template: "describes", Fields: map[string]string{"value": strings.TrimSpace(desc)}})
	}
	if strings.TrimSpace(why) != "" {
		req.Claims = append(req.Claims, cockpit.PublishClaim{Template: "rationale", Fields: map[string]string{"value": strings.TrimSpace(why)}})
	}
	req.Heading = heading(n, desc, who)
	return req, nil
}

// heading heads the step's commits: its description (else its command), then who checked it in, and the agent
// that ran it, so `git log` says whose word it is. Cut to the core's 72 characters at the words, never the names.
func heading(n newStep, desc, who string) string {
	words := strings.TrimSpace(strings.SplitN(strings.TrimSpace(desc), "\n", 2)[0])
	if words == "" {
		words = n.Command
	}
	tail := " · checked in by " + who
	if n.AgentName != "" {
		tail = " · run by " + n.AgentName + " for " + who + ", checked in by " + who
	}
	if r := []rune(words); len(r)+len([]rune(tail)) > 72 {
		keep := 72 - len([]rune(tail)) - 1
		if keep < 8 {
			keep = 8
		}
		if keep < len(r) {
			words = strings.TrimSpace(string(r[:keep])) + "…"
		}
	}
	return words + tail
}

// byStep reads KEY=TEXT arguments into texts per new step; the arguments whose key no new step answers to are
// given back in rest (checkInWords tries them on the checked-in steps). A key that is a new step's own (its id,
// the key check-in --json prints for it, or its command) names that step; any other key is a file and names the
// new step that wrote it, never one that only read it. Two new steps that wrote the file are refused, named.
func byStep(steps []newStep, args []string, flagName string) (out map[string]string, rest []string, err error) {
	out = map[string]string{}
	for _, arg := range args {
		key, text, ok := strings.Cut(arg, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, nil, fmt.Errorf("recorder check-in: %s wants <script>=<text>, got %q", flagName, arg)
		}
		hit, how := stepsNamed(steps, key), "are named so"
		if len(hit) == 0 {
			hit, how = stepsWriting(steps, key), "wrote it"
		}
		switch len(hit) {
		case 0:
			rest = append(rest, arg)
		case 1:
			out[hit[0].ID] = text
		default:
			var named []string
			for _, n := range hit {
				named = append(named, n.Command+" [key "+n.Key+"]")
			}
			return nil, nil, fmt.Errorf("recorder check-in: %s %s: several new steps %s (%s); name one of them by its key", flagName, key, how, strings.Join(named, "; "))
		}
	}
	return out, rest, nil
}

// stepsNamed are the new steps key is the own name of: their id, their key or their command.
func stepsNamed(steps []newStep, key string) []newStep {
	var hit []newStep
	for _, n := range steps {
		if key == n.ID || key == n.Key || key == n.Command {
			hit = append(hit, n)
		}
	}
	return hit
}

// stepsWriting are the new steps that wrote the file key.
func stepsWriting(steps []newStep, key string) []newStep {
	clean := filepath.ToSlash(filepath.Clean(key))
	var hit []newStep
	for _, n := range steps {
		for _, f := range n.Outputs {
			if f.Path == clean {
				hit = append(hit, n)
				break
			}
		}
	}
	return hit
}

// ownKeys makes each new step's key its own, so the key check-in --json prints is the one --describe takes: a key
// several new steps share (one script run twice) becomes each one's command, and where those are shared too, its id.
func ownKeys(steps []newStep) {
	for _, next := range []func(n newStep) string{
		func(n newStep) string { return n.Command },
		func(n newStep) string { return n.ID },
	} {
		count := map[string]int{}
		for _, n := range steps {
			count[n.Key]++
		}
		for i, n := range steps {
			if count[n.Key] > 1 {
				steps[i].Key = next(n)
			}
		}
	}
}

// stepKey is the script the step ran (the first file of the checkout its command names and it read), else its
// command.
func stepKey(s *traceStep) string {
	for _, r := range s.Reads {
		if s.names(r.Path) {
			return r.Path
		}
	}
	return s.Command
}

// person is the name this checkout signs as: its identity's session_id (what cockpit identity names, read from
// the configuration so a repository that turns the identity verb off still says who signs).
func person(ctx context.Context, c *cockpit.Cockpit) string {
	if cfg, err := c.Config(ctx); err == nil && cfg.Identity.SessionID != "" {
		return cfg.Identity.SessionID
	}
	return "you"
}

// ignoredPaths are the paths the repository keeps out (git: .gitignore), asked of the backend.
func ignoredPaths(ctx context.Context, c *cockpit.Cockpit, paths []string) map[string]bool {
	out := map[string]bool{}
	if len(paths) == 0 {
		return out
	}
	cfg, err := c.Config(ctx)
	if err != nil {
		return out
	}
	ig, ok := cfg.Backend.(backend.Ignorer)
	if !ok {
		return out
	}
	got, err := ig.Ignored(ctx, cfg.Repo, paths)
	if err != nil {
		return out
	}
	for _, p := range got {
		out[p] = true
	}
	return out
}

// keepOut marks the inputs the person keeps out of the repository (--hash-only, relative to where they are). It refuses
// a file that would be stored all the same: one no new step read, one a new step writes, one the repository holds. It
// refuses every file where the store cannot leave one out (leavesOut).
func keepOut(ctx context.Context, c *cockpit.Cockpit, root string, a *checkInAnswer, files []string) error {
	if len(files) == 0 {
		return nil
	}
	cfg, err := c.Config(ctx)
	if err != nil {
		return err
	}
	if !leavesOut(cfg.Backend) {
		return fmt.Errorf("recorder check-in: --hash-only %s: nothing was written: this folder's store (%s) cannot leave out a file that a step read; checked in, the file would be stored there",
			strings.Join(files, ", "), cfg.Raw.Repo.ModeOrDefault())
	}
	for _, file := range files {
		abs, err := filepath.Abs(file)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("recorder check-in: --hash-only %s is not in this checkout", file)
		}
		p := filepath.ToSlash(rel)
		read := false
		for i := range a.New {
			n := &a.New[i]
			for _, f := range n.Outputs {
				if f.Path == p {
					return fmt.Errorf("recorder check-in: --hash-only %s: nothing was written: %s made it, and what a step made is stored with it; only a file the steps read can be kept out", file, n.Command)
				}
			}
			for j := range n.Inputs {
				if n.Inputs[j].Path == p {
					n.Inputs[j].NotCommitted, read = true, true
				}
			}
		}
		if !read {
			return fmt.Errorf("recorder check-in: --hash-only %s: nothing was written: no new step of %s read it (--json lists what they read)", file, a.File)
		}
		// a store that cannot say what it holds is no reason to refuse: the file is left out of this check-in either way
		if st, err := c.Status(ctx, []string{p}); err == nil && len(st) == 1 && st[0].State == "durable" {
			return fmt.Errorf("recorder check-in: --hash-only %s: nothing was written: the repository holds this file already, so it cannot be kept out", file)
		}
		for i := range a.Origins {
			if a.Origins[i].Path == p {
				a.Origins[i].NotCommitted = true
			}
		}
	}
	return nil
}

// leavesOut says whether a store keeps only the files it is given, so that one left out of the list stays out. One with
// an ignore list does (git). A store that builds a step from its record (improve) takes every input of it from the disk,
// whatever the list says, and the record says nothing of what was kept out: only a store known to leave files out is
// trusted with the person's word.
func leavesOut(b backend.Backend) bool {
	_, ok := b.(backend.Ignorer)
	return ok
}

// notCommitted are the inputs of the steps that are known by their hash only, each once.
func notCommitted(steps []newStep) []string {
	var out []string
	for _, n := range steps {
		for _, f := range n.Inputs {
			if f.NotCommitted && !slices.Contains(out, f.Path) {
				out = append(out, f.Path)
			}
		}
	}
	return out
}

// notPartWait is how long a store that is asked file by file may take: check-in's own answer does not wait for it.
const notPartWait = 20 * time.Second

// notPart are the files changed here that are none of the result's steps' files, and why they are not known when they
// are not. The store of this folder says what changed: another repository around the folder has no say.
func notPart(ctx context.Context, c *cockpit.Cockpit, root string, a *checkInAnswer) ([]string, string) {
	part := map[string]bool{a.File: true}
	for _, n := range a.New {
		for _, f := range append(append([]stepFile{}, n.Inputs...), n.Outputs...) {
			part[f.Path] = true
		}
	}
	changed, err := changedHere(ctx, c, root)
	if err != nil {
		return []string{}, "which other files changed here is not known: " + err.Error()
	}
	list := []string{}
	for _, p := range changed {
		if !part[p] && p != ".kton" && !strings.HasPrefix(p, ".kton/") {
			list = append(list, p)
		}
	}
	return list, ""
}

// changedHere are the files of the folder its store does not hold as they are on disk, new ones included: git status
// where the folder is a git repository of its own, else what the store says of each file (improve).
func changedHere(ctx context.Context, c *cockpit.Cockpit, root string) ([]string, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	mode := cfg.Raw.Repo.ModeOrDefault()
	if _, ok := cfg.Backend.(backend.Inspector); ok && mode != "git" {
		return changedByStatus(ctx, c, root)
	}
	if up, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--show-prefix").Output(); err != nil || strings.TrimSpace(string(up)) != "" {
		return nil, fmt.Errorf("the folder is no git repository of its own, and its store (%s) cannot say", mode)
	}
	out, err := exec.CommandContext(ctx, "git", "-C", root, "status", "--porcelain", "-z", "-uall").Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	var list []string
	recs := bytes.Split(out, []byte{0})
	for i := 0; i < len(recs); i++ {
		r := string(recs[i])
		if len(r) < 4 {
			continue
		}
		if r[0] == 'R' || r[0] == 'C' {
			i++ // the path it came from
		}
		list = append(list, r[3:])
	}
	return list, nil
}

// changedByStatus asks the store about every file of the folder. Folders of tools (skipDir) are left out: there is no
// .gitignore to say so. A file that was deleted is not on disk and so not listed.
func changedByStatus(ctx context.Context, c *cockpit.Cockpit, root string) ([]string, error) {
	const most = 50000
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil // a folder that cannot be read has no file to name
		}
		if d.IsDir() {
			if p != root && skipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() && d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		if len(files) == most {
			return fmt.Errorf("the folder has more than %d files", most)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil || len(files) == 0 {
		return nil, err
	}
	ctx, stop := context.WithTimeout(ctx, notPartWait)
	defer stop()
	st, err := c.Status(ctx, files)
	if err != nil {
		return nil, err
	}
	var list []string
	for _, s := range st {
		if s.State != backend.Durable.String() {
			list = append(list, s.Path)
		}
	}
	return list, nil
}

// checkInState is what this checkout checked in from its trace: step id -> foton. Folders holds, for a foton whose
// work ran in folders below the checkout, those folders: its paths are relative to them, and the record does not say
// where that was.
type checkInState struct {
	path    string
	Steps   map[string]string   `json:"steps"`
	Folders map[string][]string `json:"folders,omitempty"`
}

// ranIn notes the folder a foton's work ran in, relative to the checkout; "" (the checkout itself) needs no note.
func (s *checkInState) ranIn(foton, folder string) {
	if folder = filepath.ToSlash(folder); folder == "" || folder == "." || slices.Contains(s.Folders[foton], folder) {
		return
	}
	if s.Folders == nil {
		s.Folders = map[string][]string{}
	}
	s.Folders[foton] = append(s.Folders[foton], folder)
}

func openCheckInState(root string) *checkInState {
	s := &checkInState{path: filepath.Join(traceDir(root), "recorder", "checked-in.json"), Steps: map[string]string{}}
	if b, err := os.ReadFile(s.path); err == nil {
		json.Unmarshal(b, s)
		if s.Steps == nil {
			s.Steps = map[string]string{}
		}
	}
	return s
}

func (s *checkInState) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// openDrafts is the drafts store of this checkout's traced steps: kton_note's store (watch.Notes), kept in the
// checkout's local state.
func openDrafts(root string) *watch.Notes {
	return watch.OpenNotes(filepath.Join(traceDir(root), "recorder", "notes"))
}

// drafted: a note somebody other than the person wrote (an assistant through kton_note or note --draft).
func drafted(n watch.Note) bool { return n.By != "" && n.By != "you" }

// recordingOff says whether the folder's recording is switched off (record off: PAUSED beside the trace).
func recordingOff(root string) bool {
	_, err := os.Stat(filepath.Join(traceDir(root), "PAUSED"))
	return err == nil
}
