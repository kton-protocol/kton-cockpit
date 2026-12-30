package recordermod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// `cockpit recorder select <foton>` brings back exactly one version of a step: the files it read and wrote, at
// the bytes its record names, checked against their hashes, and nothing else (VIEWS.md O2: no lineage, unlike a
// check-out). A version is a foton: a step based on an earlier one is its next version (based-on), so selecting
// the earlier foton goes back and selecting the later one comes forward again.
//
// What it replaces must be durable (the store holds it as it is): a change nobody committed or published is
// somebody's work, so select says publish first and writes nothing. A durable file is replaced without asking:
// it is one select (or --remove) away, and what the first check-out found there is kept as before.
//
// Before writing, it looks for later steps here whose inputs it changes: a step checked out here (the manifest)
// that read a path the select replaces, or a step signed here that read the bytes it replaces. Then it stops,
// names each, and the person chooses:
//
//	--keep-as-is    write anyway; each such step is marked "inputs changed" (a local, unsigned mark with who
//	                chose it, in .kton/local/inputs-changed.json) until it is rerun or put back
//	--with-matching also bring back each such step's version made from the bytes the select brings: one that
//	                read them already needs nothing; one that ran the same command or is based on it is
//	                selected too; when none is known, select refuses
//	--rerun         not built yet: refused
func cmdSelect(ctx context.Context, args []string) error {
	resetUnread()
	o, pos, err := parse("select", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || o.list || len(o.remove) > 0 || len(o.keep) > 0 || len(o.take) > 0 {
		return usage("select")
	}
	n := 0
	for _, b := range []bool{o.keepAsIs, o.withMatching, o.rerun} {
		if b {
			n++
		}
	}
	if n > 1 {
		return fmt.Errorf("recorder select: choose one of --rerun, --with-matching, --keep-as-is")
	}
	if o.rerun {
		return fmt.Errorf("recorder select --rerun: not built yet; select with --keep-as-is, then rerun the step yourself (or cockpit recorder reproduce <foton> to rerun it in a folder of its own); nothing was written")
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
	return selectStep(ctx, c, root, pos[0], o, map[string]bool{})
}

// affected is a later step here whose input the select changes.
type affected struct {
	Step   string `json:"step"`
	Cmd    string `json:"cmd"`
	Path   string `json:"path"`
	Read   string `json:"read"`   // the bytes the step read at the path
	Here   string `json:"here"`   // the bytes here before the select
	Brings string `json:"brings"` // the bytes the select brings
}

// selectStep selects one foton; done holds the fotons selected in this call (--with-matching), each once.
func selectStep(ctx context.Context, c *cockpit.Cockpit, root, id string, o *opts, done map[string]bool) error {
	f, err := resolveFoton(ctx, c, id)
	if err != nil {
		return err
	}
	if done[f.ID] {
		return nil
	}
	done[f.ID] = true
	p := &plan{root: f, fotons: map[string]*cockpit.Foton{f.ID: f}, order: []string{f.ID}, files: map[string]*planned{}, carry: true,
		doneAs:    "selected",
		commitMsg: fmt.Sprintf("select: foton %s (%s), its inputs and outputs as it recorded them", shownID(f.ID), f.Cmd)}
	for _, x := range f.Files {
		if strings.HasPrefix(x.Path, ".kton/") || isCorpus(f, x.Path) {
			continue
		}
		p.files[x.Path] = &planned{file: x, group: f}
	}
	// What differs here: replaced, once it is durable.
	var differ []string
	here := map[string]string{}
	for path, pl := range p.files {
		h, err := fileHash(filepath.Join(root, path))
		if err != nil {
			continue // not here: written fresh
		}
		if !sameHash(h, pl.file.Hash) {
			differ = append(differ, path)
			here[path] = h
		}
	}
	sort.Strings(differ)
	if len(differ) > 0 {
		st, err := c.Status(ctx, differ)
		if err != nil {
			return err
		}
		var unpublished []string
		for _, s := range st {
			if s.State != "durable" {
				unpublished = append(unpublished, s.Path+" ("+s.State+")")
			}
		}
		if len(unpublished) > 0 {
			return fmt.Errorf("recorder select: these files here have changes nobody has published, and the select would replace them; publish first (cockpit publish), then select; nothing was written:\n  %s",
				strings.Join(unpublished, "\n  "))
		}
	}
	es, err := readManifest(root)
	if err != nil {
		return err
	}
	hit := laterSteps(ctx, c, root, f, differ, here, es)
	var matches []string
	if len(hit) > 0 {
		switch {
		case o.keepAsIs:
		case o.withMatching:
			var none []string
			matches, none = matching(ctx, c, hit)
			if len(none) > 0 {
				return fmt.Errorf("recorder select --with-matching: no version made from the bytes %s brings is known here of: %s; choose --keep-as-is, or rerun them; nothing was written",
					short(f.ID), strings.Join(none, ", "))
			}
		default:
			return refuseLater(f, hit)
		}
	}
	o2 := *o
	o2.take, o2.keep = differ, nil
	if err := apply(ctx, c, root, p, &o2, "select"); err != nil {
		return err
	}
	if o.keepAsIs && len(hit) > 0 {
		if err := markKept(ctx, c, root, f.ID, hit); err != nil {
			return fmt.Errorf("recorder select: selected, but the inputs-changed mark was not kept: %w", err)
		}
		for _, a := range hit {
			fmt.Printf("inputs changed: %s (%s) read %s; kept as is (cockpit recorder status)\n", short(a.Step), a.Cmd, a.Path)
		}
	}
	for _, m := range matches {
		if err := selectStep(ctx, c, root, m, o, done); err != nil {
			return fmt.Errorf("recorder select --with-matching: %s is selected, its matching version %s is not: %w", short(f.ID), short(m), err)
		}
	}
	return nil
}

// laterSteps are the steps here whose inputs the select of f changes: a step the manifest holds (other than the
// version f replaces) that read one of the paths that differ, and a step signed here that read the bytes there now;
// either only while its outputs are here as it wrote them (ranHere).
func laterSteps(ctx context.Context, c *cockpit.Cockpit, root string, f *cockpit.Foton, differ []string, here map[string]string, es []entry) []affected {
	if len(differ) == 0 {
		return nil
	}
	brings := map[string]string{}
	for path, x := range filesOf(f) {
		brings[path] = x.Hash
	}
	changing := map[string]bool{}
	replaced := map[string]bool{f.ID: true} // the versions whose files the select replaces: not later steps
	for _, p := range differ {
		changing[p] = true
	}
	for _, e := range es {
		if changing[e.Path] {
			replaced[e.Version] = true
		}
	}
	var out []affected
	seen := map[string]bool{}
	add := func(g *cockpit.Foton) {
		if !ranHere(root, g) {
			return // its outputs are not here (another version's are, or none): not a step of this folder
		}
		for _, in := range g.Files {
			if in.Role != cockpit.RoleIn || !changing[in.Path] || seen[g.ID+"\x00"+in.Path] {
				continue
			}
			seen[g.ID+"\x00"+in.Path] = true
			out = append(out, affected{Step: g.ID, Cmd: g.Cmd, Path: in.Path, Read: in.Hash, Here: here[in.Path], Brings: brings[in.Path]})
		}
	}
	versions := map[string]bool{}
	for _, e := range es {
		if !replaced[e.Version] && !versions[e.Version] {
			versions[e.Version] = true
			if g, err := fotonOf(ctx, c, e.Version); err == nil {
				add(g)
			}
		}
	}
	for _, p := range differ {
		for _, u := range users(ctx, c, here[p], true) {
			if replaced[u] || versions[u] {
				continue
			}
			if g, err := fotonOf(ctx, c, u); err == nil {
				add(g)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Step != out[j].Step {
			return out[i].Step < out[j].Step
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func filesOf(f *cockpit.Foton) map[string]cockpit.FotonFile {
	m := map[string]cockpit.FotonFile{}
	for _, x := range f.Files {
		m[x.Path] = x
	}
	return m
}

// refuseLater is select's refusal when later steps' inputs would change: each step and file, and the choices.
func refuseLater(f *cockpit.Foton, hit []affected) error {
	steps := map[string]bool{}
	for _, a := range hit {
		steps[a.Step] = true
	}
	var b strings.Builder
	fmt.Fprintf(&b, "recorder select: this changes the inputs of %d later step(s) here; nothing was written.\n", len(steps))
	for _, a := range hit {
		fmt.Fprintf(&b, "  %s (%s) read %s (%s); here now %s, select %s brings %s",
			shownID(a.Step), a.Cmd, a.Path, short(a.Read), short(a.Here), short(f.ID), short(a.Brings))
		if sameHash(a.Read, a.Brings) {
			b.WriteString(" (the bytes it read)")
		}
		b.WriteString("\n")
	}
	b.WriteString("Choose:\n")
	b.WriteString("  --rerun          rerun them after the select (not built yet)\n")
	b.WriteString("  --with-matching  also bring back their versions made from what the select brings\n")
	b.WriteString("  --keep-as-is     keep them as they are; cockpit recorder status marks them inputs changed")
	return fmt.Errorf("%s", b.String())
}

// matching is, per later step, its version made from the bytes the select brings: none needed when it read those
// bytes; else a foton that read them at that path and ran the same command or is based on the step (or it on that
// foton). none names the steps without one.
func matching(ctx context.Context, c *cockpit.Cockpit, hit []affected) (matches, none []string) {
	ok := map[string]bool{}
	var order []string
	for _, a := range hit {
		if sameHash(a.Read, a.Brings) {
			continue
		}
		g, err := fotonOf(ctx, c, a.Step)
		if err != nil {
			none = append(none, short(a.Step))
			continue
		}
		found := ""
		for _, u := range users(ctx, c, a.Brings, false) {
			m, err := fotonOf(ctx, c, u)
			if err != nil || filesOf(m)[a.Path].Hash == "" || filesOf(m)[a.Path].Role != cockpit.RoleIn {
				continue
			}
			if m.Cmd == g.Cmd || names(m.Corpus, g.ID) || names(g.Corpus, m.ID) {
				found = m.ID // the last the union names: the newest it knows
			}
		}
		if found == "" {
			none = append(none, short(a.Step)+" ("+a.Cmd+")")
			continue
		}
		if !ok[found] {
			ok[found] = true
			order = append(order, found)
		}
	}
	return order, none
}

// carryOver gives each entry a select writes what the path's line said before: what the first check-out found
// there (Was), unless it found these very bytes and the select replaced them (then the copy of them is what was
// there), and the check-outs resting on it, the version it replaces swapped for the one selected. A copy of a
// replaced file no line needs any more goes.
func carryOver(root string, old, add []entry) []entry {
	byPath := map[string]entry{}
	for _, e := range old {
		byPath[e.Path] = e
	}
	made := map[string]bool{}
	for i, e := range add {
		prev, ok := byPath[e.Path]
		if !ok {
			continue
		}
		if strings.HasPrefix(e.Was, "sha256:") {
			made[e.Was] = true
		}
		if !(prev.Was == "same" && strings.HasPrefix(e.Was, "sha256:")) {
			e.Was = prev.Was
		}
		var by []string
		for _, b := range prev.By {
			if b == prev.Version {
				b = e.Version
			}
			if !contains(by, b) {
				by = append(by, b)
			}
		}
		if len(by) > 0 {
			e.By = by
		}
		add[i] = e
	}
	needed, now := map[string]bool{}, map[string]bool{}
	for _, e := range add {
		needed[e.Was], now[e.Path] = true, true
	}
	for _, e := range old {
		if !now[e.Path] {
			needed[e.Was] = true
		}
	}
	for h := range made {
		if !needed[h] {
			os.Remove(wasCopy(root, h))
		}
	}
	return add
}

// mark is one "inputs changed" a person chose to keep as is: local, unsigned, this checkout's own.
type mark struct {
	affected
	Cause  string `json:"cause"`  // the foton whose select changed the input
	Choice string `json:"choice"` // keep-as-is
	By     string `json:"by"`     // who chose it: Key, else git's author name (a mark from before Key: either)
	// Key is the key this checkout signs with, named as check-in names it (the identity's session_id, the key's
	// label; MH: one git account, the key says who signs); "" for a mark from before it or with no identity.
	Key  string `json:"key,omitempty"`
	When string `json:"when"`
}

// keptBy names who kept the input as is: the key, as check-in names it, else what an older mark stored.
func (m mark) keptBy() string {
	if m.Key != "" {
		return m.Key
	}
	return m.By
}

func marksPath(root string) string {
	return filepath.Join(root, ".kton", "local", "inputs-changed.json")
}

func readMarks(root string) ([]mark, error) {
	b, err := os.ReadFile(marksPath(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ms []mark
	if err := json.Unmarshal(b, &ms); err != nil {
		return nil, fmt.Errorf("%s: %w", marksPath(root), err)
	}
	return ms, nil
}

func writeMarks(root string, ms []mark) error {
	if ms == nil {
		ms = []mark{}
	}
	b, err := json.MarshalIndent(ms, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(marksPath(root)), 0o755); err != nil {
		return err
	}
	tmp := marksPath(root) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, marksPath(root))
}

// standing keeps the marks whose step is still here as it ran (ranHere). A rerun replaces its outputs, and a
// put-back removes them: the mark goes with that.
func standing(ctx context.Context, c *cockpit.Cockpit, root string, ms []mark) []mark {
	var out []mark
	for _, m := range ms {
		g, err := fotonOf(ctx, c, m.Step)
		if err != nil || ranHere(root, g) {
			out = append(out, m) // one not readable now is kept, not judged
		}
	}
	return out
}

// ranHere: at least one of the step's outputs is here with the bytes it recorded, or it recorded none.
func ranHere(root string, g *cockpit.Foton) bool {
	outs := 0
	for _, x := range g.Files {
		if x.Role != cockpit.RoleOut || isCorpus(g, x.Path) {
			continue
		}
		outs++
		if h, err := fileHash(filepath.Join(root, x.Path)); err == nil && sameHash(h, x.Hash) {
			return true
		}
	}
	return outs == 0
}

// markKept adds a mark per later step and file, replacing an earlier mark of the same step and file.
func markKept(ctx context.Context, c *cockpit.Cockpit, root, cause string, hit []affected) error {
	ms, err := readMarks(root)
	if err != nil {
		return err
	}
	signs, by, when := keyLabel(ctx, c), chooser(ctx, root), time.Now().UTC().Format(time.RFC3339)
	if signs != "" {
		by = signs
	}
	key := func(a affected) string { return a.Step + "\x00" + a.Path }
	fresh := map[string]bool{}
	for _, a := range hit {
		fresh[key(a)] = true
	}
	var keep []mark
	for _, m := range standing(ctx, c, root, ms) {
		if !fresh[key(m.affected)] {
			keep = append(keep, m)
		}
	}
	for _, a := range hit {
		keep = append(keep, mark{affected: a, Cause: cause, Choice: "keep-as-is", By: by, Key: signs, When: when})
	}
	return writeMarks(root, keep)
}

// keyLabel is the key this checkout signs with, named as check-in names it (person): the identity's session_id,
// read from the configuration so a repository that turns the identity verb off still names it; "" for none.
func keyLabel(ctx context.Context, c *cockpit.Cockpit) string {
	if cfg, err := c.Config(ctx); err == nil {
		return cfg.Identity.SessionID
	}
	return ""
}

// chooser is git's author name, who chose when this checkout has no key to name.
func chooser(ctx context.Context, root string) string {
	if out, err := exec.CommandContext(ctx, "git", "-C", root, "var", "GIT_AUTHOR_IDENT").Output(); err == nil {
		if name, _, ok := strings.Cut(string(out), " <"); ok {
			return strings.TrimSpace(name)
		}
	}
	return ""
}
