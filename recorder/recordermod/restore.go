package recordermod

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// `cockpit recorder restore <step|file>` puts back what a step read, so it can run again as it ran: for
// each of its inputs that is missing here or differs, the version it read, fetched through the step's own
// record and noted in the manifest as coming from the step that produced it. --json only says what it
// would bring, writing nothing. A file names the step that read it as it is here; a file no published
// step read offers nothing. A file here that differs is a clash, decided as in a check-out (--take,
// --keep); while one is undecided nothing is written.

// restoreItem is one input of the step and what is here.
type restoreItem struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Here string `json:"here"` // missing or differs
	// From is the step that produced the version the step read, "" when none readable here (delivered data).
	From    string `json:"from,omitempty"`
	FromCmd string `json:"fromCmd,omitempty"`
}

type restoreAnswer struct {
	Step string `json:"step,omitempty"`
	Cmd  string `json:"cmd,omitempty"`
	// Steps are the steps that read the file named, when more than one did: name one of them.
	Steps   []string       `json:"steps,omitempty"`
	Bring   []restoreItem  `json:"bring"`
	Same    []string       `json:"same"` // inputs here as the step read them
	NotRead []unreadSource `json:"notRead"`
	// PublishedAs maps the step and each from to the foton it was published as, when the records here were
	// rebuilt from it (improve): the publisher's ids, by the backend's word.
	PublishedAs map[string]string `json:"publishedAs,omitempty"`
}

func cmdRestore(ctx context.Context, args []string) error {
	resetUnread()
	o, pos, err := parse("restore", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usage("restore")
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
	ans := restoreAnswer{Bring: []restoreItem{}, Same: []string{}}
	if rel, ok := missingHere(root, pos[0]); ok {
		step, err := namesAStep(ctx, c, root, pos[0], rel)
		if err != nil {
			return err
		}
		if !step {
			return restoreMissing(ctx, c, root, rel, o, &ans)
		}
	}
	f, err := restoreTarget(ctx, c, root, pos[0], &ans)
	if err != nil {
		return err
	}
	var p *plan
	if f != nil {
		ans.Step, ans.Cmd = f.ID, f.Cmd
		p = restorePlan(ctx, c, root, f, &ans)
		ids := map[string]bool{f.ID: true}
		for _, b := range ans.Bring {
			ids[b.From] = true
		}
		ans.PublishedAs = publishedAsIDs(ctx, root, ids)
	}
	ans.NotRead = notRead()
	if o.json {
		return printJSON(ans)
	}
	for _, u := range ans.NotRead {
		fmt.Printf("%s; the step that made an input may be there\n", notReadLine(u))
	}
	switch {
	case len(ans.Steps) > 1:
		var b strings.Builder
		fmt.Fprintf(&b, "recorder restore: %d published steps read %s as it is here; name one:\n", len(ans.Steps), pos[0])
		for _, s := range ans.Steps {
			fmt.Fprintf(&b, "  cockpit recorder restore %s\n", shownID(s))
		}
		return fmt.Errorf("%s", strings.TrimRight(b.String(), "\n"))
	case f == nil:
		fmt.Printf("%s: no published step read it as it is now; nothing to restore\n", pos[0])
		return nil
	case len(ans.Bring) == 0:
		fmt.Printf("everything %s (%s) read is here as it read it\n", short(f.ID), f.Cmd)
		return nil
	}
	return apply(ctx, c, root, p, o, "restore")
}

// restoreTarget is the step a restore is about: a foton id (the publisher's or this checkout's), or the one
// step that read a file as it is here; nil with no error when no published step read that file.
func restoreTarget(ctx context.Context, c *cockpit.Cockpit, root, arg string, ans *restoreAnswer) (*cockpit.Foton, error) {
	abs, _ := filepath.Abs(arg)
	if st, err := os.Stat(abs); strings.HasPrefix(arg, "sha256:") || err != nil || st.IsDir() {
		return resolveFoton(ctx, c, arg)
	}
	if rel, err := filepath.Rel(root, abs); err != nil || strings.HasPrefix(rel, "..") {
		return nil, fmt.Errorf("recorder restore: %s is not in this checkout", arg)
	}
	h, err := fileHash(abs)
	if err != nil {
		return nil, fmt.Errorf("recorder restore: %w", err)
	}
	read := users(ctx, c, h, false)
	switch len(read) {
	case 0:
		return nil, nil
	case 1:
		return fotonOf(ctx, c, read[0])
	}
	ans.Steps = read
	return nil, nil
}

// restorePlan fills ans with the step's inputs and returns the plan that brings the missing and differing
// ones: fetched through the step's record (it locates what it read), each noted as from its producer.
func restorePlan(ctx context.Context, c *cockpit.Cockpit, root string, f *cockpit.Foton, ans *restoreAnswer) *plan {
	p := &plan{root: f, fotons: map[string]*cockpit.Foton{f.ID: f}, order: []string{f.ID}, files: map[string]*planned{}}
	for _, in := range f.Files {
		if in.Role != cockpit.RoleIn || strings.HasPrefix(in.Path, ".kton/") || isCorpus(f, in.Path) {
			continue
		}
		it := restoreItem{Path: in.Path, Hash: in.Hash, Here: "missing"}
		if h, err := fileHash(filepath.Join(root, in.Path)); err == nil {
			if sameHash(h, in.Hash) {
				ans.Same = append(ans.Same, in.Path)
				continue
			}
			it.Here = "differs"
		}
		pl := &planned{file: in, group: f}
		for _, pid := range producers(ctx, c, in.Hash) {
			if up, err := fotonOf(ctx, c, pid); err == nil {
				it.From, it.FromCmd, pl.from = up.ID, up.Cmd, up
				break
			}
		}
		ans.Bring = append(ans.Bring, it)
		p.files[in.Path] = pl
	}
	sort.Slice(ans.Bring, func(i, j int) bool { return ans.Bring[i].Path < ans.Bring[j].Path })
	sort.Strings(ans.Same)
	return p
}

// missingHere is arg as a repo-relative path when it names a file in this checkout that is not there.
func missingHere(root, arg string) (string, bool) {
	if strings.HasPrefix(arg, "sha256:") {
		return "", false
	}
	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", false
	}
	if _, err := os.Lstat(abs); !os.IsNotExist(err) {
		return "", false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// namesAStep says whether arg, no file here, is the backend's name for a step (improve's ST-n), as select, base-on
// and checkout take it. A path a step here read is that file, and the backend is not asked.
func namesAStep(ctx context.Context, c *cockpit.Cockpit, root, arg, rel string) (bool, error) {
	r := currentResolver()
	if r == nil {
		return false, nil
	}
	if _, hashes, err := readersHere(ctx, c, root, rel); err != nil || len(hashes) > 0 {
		return false, err
	}
	local, err := r.Record(ctx, root, arg)
	if err != nil {
		return false, fmt.Errorf("recorder restore: %s is no file here and no step here read one there; looking it up as a step in the backend failed: %w", arg, err)
	}
	return local != "", nil
}

// readersHere are the steps here (the manifest's) that read rel, by the hash they read, and those hashes in order.
func readersHere(ctx context.Context, c *cockpit.Cockpit, root, rel string) (read map[string][]string, hashes []string, err error) {
	es, err := readManifest(root)
	if err != nil {
		return nil, nil, err
	}
	read = map[string][]string{}
	seen := map[string]bool{}
	for _, e := range es {
		if seen[e.Version] {
			continue
		}
		seen[e.Version] = true
		f, err := fotonOf(ctx, c, e.Version)
		if err != nil {
			continue
		}
		for _, in := range f.Files {
			if in.Role == cockpit.RoleIn && in.Path == rel {
				if len(read[in.Hash]) == 0 {
					hashes = append(hashes, in.Hash)
				}
				read[in.Hash] = append(read[in.Hash], f.ID)
			}
		}
	}
	return read, hashes, nil
}

// restoreMissing brings back a file that is gone (T32: a run failed on it): the bytes the steps here read at
// that path (the manifest's steps), with the step that made them, its other files and the steps it rests on, as
// a check-out of that step would. A path no step here read, or bytes no readable step made, offer nothing.
func restoreMissing(ctx context.Context, c *cockpit.Cockpit, root, rel string, o *opts, ans *restoreAnswer) error {
	read, hashes, err := readersHere(ctx, c, root, rel)
	if err != nil {
		return err
	}
	if len(hashes) > 1 {
		var b strings.Builder
		fmt.Fprintf(&b, "recorder restore: the steps here read %s in %d versions; restore one of them by its step:\n", rel, len(hashes))
		for _, h := range hashes {
			for _, s := range read[h] {
				fmt.Fprintf(&b, "  cockpit recorder restore %s   (read %s)\n", shownID(s), short(h))
			}
		}
		return fmt.Errorf("%s", strings.TrimRight(b.String(), "\n"))
	}
	var up *cockpit.Foton
	if len(hashes) == 1 {
		for _, pid := range producers(ctx, c, hashes[0]) {
			if f, err := fotonOf(ctx, c, pid); err == nil {
				up = f
				break
			}
		}
	}
	if up == nil {
		ans.NotRead = notRead()
		if o.json {
			return printJSON(ans)
		}
		why := "no step here read it"
		if len(hashes) == 1 {
			why = "no step readable here made the version " + strings.Join(shorts(read[hashes[0]]), ", ") + " read"
		}
		fmt.Printf("%s: missing, and %s; nothing to restore\n", rel, why)
		return nil
	}
	p, err := makePlan(ctx, c, up.ID, false)
	if err != nil {
		return err
	}
	ans.Step, ans.Cmd = up.ID, up.Cmd
	for path, pl := range p.files {
		it := restoreItem{Path: path, Hash: pl.file.Hash, Here: "missing", From: pl.group.ID, FromCmd: pl.group.Cmd}
		if h, err := fileHash(filepath.Join(root, path)); err == nil {
			if sameHash(h, pl.file.Hash) {
				ans.Same = append(ans.Same, path)
				continue
			}
			it.Here = "differs"
		}
		ans.Bring = append(ans.Bring, it)
	}
	sort.Slice(ans.Bring, func(i, j int) bool { return ans.Bring[i].Path < ans.Bring[j].Path })
	sort.Strings(ans.Same)
	ans.NotRead = notRead()
	if o.json {
		return printJSON(ans)
	}
	for _, u := range ans.NotRead {
		fmt.Printf("%s; a step that made an input may be there\n", notReadLine(u))
	}
	p.doneAs = "restored " + rel + " with"
	p.commitMsg = fmt.Sprintf("restore: %s with the step that made it, foton %s (%s)", rel, shownID(up.ID), up.Cmd)
	return apply(ctx, c, root, p, o, "restore")
}
