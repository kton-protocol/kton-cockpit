package recordermod

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// story says where a file came from: the steps that made it or read it as it is now, each with what it
// is based on (its corpus), its description and rationale (claims about it), and per input the version
// that step used and the version here.
type story struct {
	Path  string      `json:"path"`
	Hash  string      `json:"hash"`
	Steps []storyStep `json:"steps"`
	// NotRead are the federation sources the answers behind this story could not read: it may be partial.
	NotRead []unreadSource `json:"notRead"`
	// Says is the story's one line when no step made or read these bytes.
	Says string `json:"says,omitempty"`
	// PublishedAs names, for every record of this story that was rebuilt here under its own id (the improve
	// steps store), the foton it was published as: the id its publisher and everyone else use. From the
	// backend's step, not signed here.
	PublishedAs map[string]string `json:"publishedAs,omitempty"`
}

type storyStep struct {
	ID string `json:"id"`
	// Role: made (the file is its output), upstream (it made the version of an input a made or upstream step
	// used: the chain behind the file, with its words) or read (the file is its input)
	Role   string `json:"role"`
	Cmd    string `json:"cmd,omitempty"`
	Signer string `json:"signer,omitempty"`
	// SignerName is what this repository's trust configuration calls the key that verified the record (a keyid
	// is not a person): "user-a (self)"; empty when no trusted key there has that keyid.
	SignerName string `json:"signerName,omitempty"`
	// Owner is whose step it is. A record the backend rebuilt here is signed by this checkout's key, whoever made the
	// step: its owner is the backend's word, or not known.
	Owner *storyOwner `json:"owner,omitempty"`
	// BasedOn is the record's signed corpus.
	BasedOn     []string     `json:"basedOn"`
	Description []string     `json:"description"`
	Rationale   []string     `json:"rationale"`
	Inputs      []storyInput `json:"inputs"`
	// What the backend's step says (the improve steps store), not signed in the record: kept apart so a
	// reader can tell it from the record (kton-review F1 on #605). StepBasedOn is the step's based-on;
	// WordsFrom is "step" when Description and Rationale came from the step, not from claims here;
	// Published is the foton the step was published as, when the record here was rebuilt under another id.
	StepBasedOn string `json:"stepBasedOn,omitempty"`
	// SaidBasedOn are the fotons a based-on claim about the step names (the story editor says one for a new
	// version of a published step); signed, but not part of the record (storytelling 15.12.).
	SaidBasedOn []string `json:"saidBasedOn,omitempty"`
	WordsFrom   string   `json:"wordsFrom,omitempty"`
	Published   string   `json:"published,omitempty"`
	// Reproductions: the reruns of this step and what they gave: the reproduces and differs claims signed about it
	// (git; Claim set), and the backend's own (improve: the step's reproduce child steps).
	Reproductions []Reproduction `json:"reproductions,omitempty"`
	// Reviews: the rounds of the backend's review of this step, oldest first (improve: its review).
	Reviews []ReviewWord `json:"reviews,omitempty"`
	// Scopes are where the step's claims were said: a branch scope as "branch <b>", once however many keys
	// wrote one (ADR-031: a branch/<b> scope per signing key, one label; ui-design Q2), else the scope's label.
	Scopes []string `json:"scopes,omitempty"`
	// Notes are the notes on the step in force (`note`), EarlierNotes those an edit replaced (they stay in the
	// record), SignedReviews the review statements signed about it (git; Reviews are the backend's rounds); each
	// signed, with who and when.
	Notes         []storyNote `json:"notes,omitempty"`
	EarlierNotes  []storyNote `json:"earlierNotes,omitempty"`
	SignedReviews []storyNote `json:"signedReviews,omitempty"`
}

type storyOwner struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	Mine bool   `json:"mine"`
	From string `json:"from"` // key: who signed the record; backend: what the backend's step says, not signed
}

// ownerOf is whose step the record f is: the backend's word for a record rebuilt here, else who signed it; own is the
// key this checkout signs with. rec may be nil.
func ownerOf(f *cockpit.Foton, rec *cockpit.AskResult, w StepWords, own string) *storyOwner {
	if w.Owner != nil && (w.Owner.ID != "" || w.Owner.Name != "") {
		return &storyOwner{ID: w.Owner.ID, Name: w.Owner.Name, Mine: w.Owner.Mine, From: "backend"}
	}
	if rebuilt(f.ID, w) || signer(f) == "" {
		return nil
	}
	o := &storyOwner{ID: signer(f), Mine: signer(f) == own, From: "key"}
	if rec != nil {
		o.Name = rec.SignerName // "user-a (self)": the key's name and its trust tier, where a colleague's key can be too
		if at := strings.LastIndex(o.Name, " ("); at > 0 {
			o.Name = o.Name[:at]
		}
	}
	return o
}

// ownKey is the id of the key this checkout signs its steps with, "" when it has none.
func ownKey(ctx context.Context, c *cockpit.Cockpit) string {
	cfg, err := c.Config(ctx)
	if err != nil || cfg.PlanktonKey == "" {
		return ""
	}
	return cockpit.CheckKey(cfg, "fotons", cfg.Identity.SessionID, cfg.PlanktonKey).KeyID
}

// rebuilt says whether the record id was made here from a backend's step that was published as another foton.
func rebuilt(id string, w StepWords) bool {
	return publisherID(id) != id || w.Published != "" && w.Published != id
}

type storyInput struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Used string `json:"used,omitempty"` // the step that produced the version this step read
	// HereHash and Here are the file at that path in this checkout now, and the step that produced it.
	HereHash string `json:"hereHash,omitempty"`
	Here     string `json:"here,omitempty"`
}

func cmdStory(ctx context.Context, args []string) error {
	o, pos, err := parse("story", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usage("story")
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx = askOnce(ctx)
	root, err := repoRoot(ctx, c)
	if err != nil {
		return err
	}
	// The story is found by the bytes' hash (F7, T29): of a file in this checkout, of a file anywhere (the file
	// need not be in a checkout: a result someone sent), or of a bare sha256:<hex>.
	var rel, h string
	if isHashArg(pos[0]) {
		h = "sha256:" + strings.ToLower(strings.TrimPrefix(pos[0], "sha256:"))
	} else {
		abs, err := filepath.Abs(pos[0])
		if err != nil {
			return err
		}
		if h, err = fileHash(abs); err != nil {
			return fmt.Errorf("recorder story: %w", err)
		}
		if r, err := filepath.Rel(root, abs); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			rel = filepath.ToSlash(r)
		} else {
			rel = filepath.ToSlash(abs) // outside this checkout: found by its bytes alone
		}
	}
	s := story{Path: rel, Hash: h, Steps: []storyStep{}}
	seen := map[string]bool{}
	var fotons []*cockpit.Foton // of s.Steps
	add := func(id, role string) {
		if seen[id] {
			return
		}
		seen[id] = true
		f, err := fotonOf(ctx, c, id)
		if err != nil {
			return
		}
		fotons = append(fotons, f)
		s.Steps = append(s.Steps, stepFiles(ctx, c, root, f, role))
	}
	for _, id := range checkedOutFirst(ctx, c, root, s.Path, h, producers(ctx, c, h)) {
		add(id, "made")
	}
	// the chain behind it: the steps that made the versions its makers used, and theirs, each once
	for i := 0; i < len(s.Steps); i++ {
		for _, in := range s.Steps[i].Inputs {
			if in.Used != "" {
				add(in.Used, "upstream")
			}
		}
	}
	for _, id := range users(ctx, c, h, false) {
		add(id, "read")
	}
	var ids []string
	for _, f := range fotons {
		ids = append(ids, f.ID)
	}
	askAhead(ctx, root, ids)
	for i, f := range fotons {
		stepSaid(ctx, c, root, f, &s.Steps[i])
	}
	s.NotRead = notRead()
	s.PublishedAs = publishedAs(ctx, root, s.Steps)
	if len(s.Steps) == 0 {
		s.Says = cmp.Or(notCheckedInLine(root, s.Path, s.Hash), notKnownLine(s.Path, s.Hash))
	}
	if o.json {
		return printJSON(s)
	}
	for _, u := range s.NotRead {
		fmt.Printf("%s; what it holds is missing from this story\n", notReadLine(u))
	}
	if s.Says != "" {
		fmt.Println(s.Says)
		return nil
	}
	if s.Path == "" {
		fmt.Println(s.Hash)
	} else {
		fmt.Printf("%s  %s\n", s.Path, short(s.Hash))
	}
	name := func(id string) string { // a record's short id, and the foton it was published as (the step's word)
		if p, ok := s.PublishedAs[id]; ok && shownID(id) == id {
			return short(id) + " (published as " + short(p) + ", from the step)"
		}
		return short(id)
	}
	for _, st := range s.Steps {
		fmt.Printf("  %s %s  %s\n", st.Role, short(st.ID), st.Cmd)
		from := ""
		if st.WordsFrom != "" {
			from = "  (from the " + st.WordsFrom + ")"
		}
		if o := st.Owner; o != nil && o.From == "backend" {
			fmt.Printf("      step of    %s  (from the step)\n", cmp.Or(o.Name, o.ID))
		}
		if st.SignerName != "" {
			said := "signed by "
			if rebuilt(st.ID, StepWords{Published: st.Published}) {
				said = "record here rebuilt and signed by"
			}
			fmt.Printf("      %s %s\n", said, st.SignerName)
		}
		if shownID(st.ID) != st.ID {
			fmt.Printf("      here as    %s  (rebuilt from the step)\n", cut(st.ID))
		} else if st.Published != "" {
			fmt.Printf("      published as %s  (from the step)\n", short(st.Published))
		}
		for _, b := range st.BasedOn {
			fmt.Printf("      based on   %s\n", name(b))
		}
		if st.StepBasedOn != "" {
			fmt.Printf("      based on   %s  (from the step)\n", name(st.StepBasedOn))
		}
		for _, b := range st.SaidBasedOn {
			fmt.Printf("      based on   %s  (said)\n", name(b))
		}
		for _, d := range st.Description {
			fmt.Printf("      describes  %s%s\n", d, from)
		}
		for _, r := range st.Rationale {
			fmt.Printf("      rationale  %s%s\n", r, from)
		}
		for _, n := range st.Notes {
			fmt.Printf("      note       %s\n", noteLine(n))
		}
		for _, n := range st.EarlierNotes {
			fmt.Printf("      earlier    %s  (replaced by an edit)\n", noteLine(n))
		}
		for _, n := range st.SignedReviews {
			fmt.Printf("      reviewed   %s\n", noteLine(n))
		}
		if len(st.Scopes) > 0 {
			fmt.Printf("      said in    %s\n", strings.Join(st.Scopes, ", "))
		}
		for _, r := range st.Reproductions {
			if r.Claim != "" {
				fmt.Printf("      %s  (signed)\n", reproductionLine(r))
				continue
			}
			fmt.Printf("      %s  (from the step)\n", reproductionLine(r)) // the backend's state, not a signed claim
		}
		for _, r := range st.Reviews {
			fmt.Printf("      %s  (from the review)\n", reviewLine(r)) // the backend's review, not a signed claim
		}
		for _, in := range st.Inputs {
			line := fmt.Sprintf("      in %s", in.Path)
			if in.Used != "" {
				line += "  used " + name(in.Used)
			}
			switch {
			case in.HereHash == "":
				line += "  (not here)"
			case sameHash(in.HereHash, in.Hash):
				line += "  (same here)"
			case in.Here != "":
				line += "  here " + name(in.Here)
			default:
				line += "  (differs here, unpublished)"
			}
			fmt.Println(line)
		}
	}
	return nil
}

// The predicates of cockpit init's describes and rationale templates: a claim is matched by them, not by the
// template's name, which the predicate does not carry (kton-cockpit on 14.12.: no story showed a description).
const (
	describesIRI = "http://purl.org/dc/terms/description"
	rationaleIRI = "https://w3id.org/ep-plan#hasRationale"
	basedOnIRI   = "https://kton.dev/v/pmx/based-on" // the based-on template the story editor signs
)

func step(ctx context.Context, c *cockpit.Cockpit, root string, f *cockpit.Foton, role string) storyStep {
	st := stepFiles(ctx, c, root, f, role)
	stepSaid(ctx, c, root, f, &st)
	return st
}

// stepFiles is a step with what its record holds: the command, and the files it read with the steps that made them. It
// asks no backend, so a story finds all its steps before it asks for their words.
func stepFiles(ctx context.Context, c *cockpit.Cockpit, root string, f *cockpit.Foton, role string) storyStep {
	st := storyStep{ID: f.ID, Role: role, Cmd: f.Cmd, Signer: f.SignerKeyID, BasedOn: append([]string{}, f.Corpus...),
		Description: []string{}, Rationale: []string{}, Inputs: []storyInput{}}
	for _, in := range f.Files {
		if in.Role != cockpit.RoleIn || strings.HasPrefix(in.Path, ".kton/") || isCorpus(f, in.Path) {
			continue
		}
		si := storyInput{Path: in.Path, Hash: in.Hash}
		if ps := producers(ctx, c, in.Hash); len(ps) > 0 {
			si.Used = ps[0]
		}
		if h, err := fileHash(filepath.Join(root, in.Path)); err == nil {
			si.HereHash = h
			if !sameHash(h, in.Hash) {
				if ps := producers(ctx, c, h); len(ps) > 0 {
					si.Here = ps[0]
				}
			} else {
				si.Here = si.Used
			}
		}
		st.Inputs = append(st.Inputs, si)
	}
	return st
}

// stepSaid adds what was said about the step: who signed it, descriptions, notes, reviews, reproductions, and the words the
// backend keeps.
func stepSaid(ctx context.Context, c *cockpit.Cockpit, root string, f *cockpit.Foton, st *storyStep) {
	rec, err := c.Ask(ctx, cockpit.AskRequest{Query: "record", Ref: f.ID})
	if err != nil {
		rec = nil
	}
	if rec != nil {
		st.SignerName = rec.SignerName
	}
	res, err := aboutRecord(ctx, c, f.ID)
	if err == nil && res != nil {
		for _, cl := range res.Claims {
			if cl.Scope != "" {
				if l := scopeShown(cl.ScopeLabel, cl.Scope); !contains(st.Scopes, l) {
					st.Scopes = append(st.Scopes, l)
				}
			}
			if cl.Predicate == noteIRI || cl.Predicate == reviewsIRI || cl.Predicate == reproducesIRI || cl.Predicate == differsIRI {
				continue // notes, reviews and reproductions: below
			}
			if cl.Predicate == basedOnIRI {
				if b := ref(cl.Object); b != "" && b != f.ID && b != publisherID(f.ID) && !names(st.BasedOn, b) && !contains(st.SaidBasedOn, b) {
					st.SaidBasedOn = append(st.SaidBasedOn, b)
				}
				continue
			}
			v := value(cl.Object)
			switch name := last(cl.Predicate + " " + cl.PredicateType); {
			case v == "":
			case cl.Predicate == describesIRI || strings.Contains(name, "describes"):
				st.Description = append(st.Description, v)
			case cl.Predicate == rationaleIRI || strings.Contains(name, "rationale"):
				st.Rationale = append(st.Rationale, v)
			}
		}
	}
	st.Reproductions = signedReproductions(res)
	sn := notesOf(res)
	st.Notes, st.EarlierNotes, st.SignedReviews = sn.Notes, sn.Earlier, sn.Reviews
	// A backend that keeps the words on its step (improve) is read when there are no claims here.
	w, ok := stepWords(ctx, root, f.ID)
	st.Owner = ownerOf(f, rec, w, ownKey(ctx, c))
	if ok {
		if len(st.Description) == 0 && len(st.Rationale) == 0 && (w.Description != "" || w.Rationale != "") {
			if w.Description != "" {
				st.Description = append(st.Description, w.Description)
			}
			if w.Rationale != "" {
				st.Rationale = append(st.Rationale, w.Rationale)
			}
			st.WordsFrom = "step"
		}
		if w.BasedOn != "" && !names(st.BasedOn, w.BasedOn) {
			st.StepBasedOn = w.BasedOn
		}
		if w.Published != "" && w.Published != f.ID {
			st.Published = w.Published
		}
		st.Reproductions = append(st.Reproductions, w.Reproductions...)
		st.Reviews = sortedReviews(append(st.Reviews, w.Reviews...))
	}
	// the notes and reviews on the versions this step is based on (a based-on step that wrote the same paths),
	// each marked with the version it is on
	vn := versionNotes(ctx, c, f, append(append(append([]string{}, st.BasedOn...), st.StepBasedOn), st.SaidBasedOn...))
	st.Notes, st.EarlierNotes, st.SignedReviews = append(st.Notes, vn.Notes...), append(st.EarlierNotes, vn.Earlier...), append(st.SignedReviews, vn.Reviews...)
}

func isCorpus(f *cockpit.Foton, path string) bool {
	return f.CorpusFile != "" && (path == f.CorpusFile || strings.HasSuffix(f.CorpusFile, "/"+path) || strings.HasSuffix(path, "/"+f.CorpusFile))
}

func last(s string) string {
	s = strings.ToLower(s)
	return s
}

// ref is the foton a based-on claim names: the template's ref field, {"based-on": "sha256:…"}, the one
// shape the story editor and improve sign.
func ref(o any) string {
	if m, ok := o.(map[string]any); ok {
		if s, ok := m["based-on"].(string); ok && strings.HasPrefix(s, "sha256:") {
			return s
		}
	}
	return ""
}

// value is a claim object's text: a string, or the value field of an object.
func value(o any) string {
	switch v := o.(type) {
	case string:
		return v
	case map[string]any:
		for _, k := range []string{"value", "@value", "text"} {
			if s, ok := v[k].(string); ok {
				return s
			}
		}
	}
	return ""
}

// publishedAs asks the backend, for every record a story names, which foton it was published as, when that
// differs from the record (a record rebuilt here under its own id); git has none.
func publishedAs(ctx context.Context, root string, steps []storyStep) map[string]string {
	if _, ok := currentResolver().(StoryReader); !ok {
		return nil
	}
	ids := map[string]bool{}
	for _, st := range steps {
		ids[st.ID] = true
		ids[st.StepBasedOn] = true
		for _, b := range st.SaidBasedOn {
			ids[b] = true
		}
		for _, b := range st.BasedOn {
			ids[b] = true
		}
		for _, in := range st.Inputs {
			ids[in.Used] = true
			ids[in.Here] = true
		}
	}
	return publishedAsIDs(ctx, root, ids)
}

// publishedAsIDs is the foton each of ids was published as, by the backend's word (StoryReader), for those
// whose publisher's id differs from the one here; nil when none does or the backend has no word.
func publishedAsIDs(ctx context.Context, root string, ids map[string]bool) map[string]string {
	if _, ok := currentResolver().(StoryReader); !ok {
		return nil
	}
	ctx = askOnce(ctx)
	askAhead(ctx, root, slices.Collect(maps.Keys(ids)))
	out := map[string]string{}
	for id := range ids {
		if id == "" {
			continue
		}
		if w, ok := stepWords(ctx, root, id); ok && w.Published != "" && w.Published != id {
			out[id] = w.Published
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// reproductionLine is one rerun in the story: "reproduced 15.12. by user-a · differs (figures/t/stamp.txt)", or
// "reproduced 15.12. by user-a · same (L0)" for a reproduces claim with its level.
func reproductionLine(r Reproduction) string {
	line := "reproduced"
	if !r.When.IsZero() {
		line += " " + r.When.Local().Format("02.01.")
	}
	if r.By != "" {
		line += " by " + r.By
	}
	line += " · " + r.Result
	if r.Level != "" {
		line += " (" + r.Level + ")"
	}
	if len(r.Differs) > 0 {
		line += " (" + strings.Join(r.Differs, ", ") + ")"
	}
	return line
}

// sortedReviews puts a step's review rounds oldest first.
func sortedReviews(rs []ReviewWord) []ReviewWord {
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].When.Before(rs[j].When) })
	return rs
}

// checkedOutFirst puts first, of the steps that made these bytes, the one the check-out manifest says this file
// came from (the record it is here as): several steps may have made the same bytes (a version and a rerun based
// on it, in one shared improve root), and the story's first maker is the one this file was brought as.
func checkedOutFirst(ctx context.Context, c *cockpit.Cockpit, root, rel, hash string, ids []string) []string {
	es, err := readManifest(root)
	if err != nil || len(ids) < 2 {
		return ids
	}
	want := ""
	for _, e := range es {
		if e.Path == rel && e.Hash == hash {
			want = resolveID(ctx, c, e.Version)
		}
	}
	for i, id := range ids {
		if id == want && i > 0 {
			return append([]string{id}, append(append([]string{}, ids[:i]...), ids[i+1:]...)...)
		}
	}
	return ids
}

// isHashArg says whether a story's argument is a bare content hash, sha256:<64 hex>, not a file.
func isHashArg(a string) bool {
	h, ok := strings.CutPrefix(a, "sha256:")
	if !ok || len(h) != 64 {
		return false
	}
	for _, r := range strings.ToLower(h) {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// notCheckedInLine is for a file that a step recorded here made and that is not checked in: the story tells what is in
// kton, and there is nothing yet. "" when no recorded step made these bytes.
func notCheckedInLine(root, path, hash string) string {
	if path == "" || filepath.IsAbs(path) {
		return ""
	}
	steps, err := readTrace(root)
	if err != nil {
		return ""
	}
	by := madeBy(steps, root, path, hash)
	if by == nil {
		return ""
	}
	return fmt.Sprintf("%s (%s): made here by %s, and not checked in yet: cockpit recorder check-in %s", path, short(hash), by.Command, toolcall.ShellJoin([]string{path}))
}

// notKnownLine says that no step made or read these bytes: the file is not known here, by its content.
func notKnownLine(path, hash string) string {
	if path == "" {
		return fmt.Sprintf("%s: not known here: no step in this checkout or its federation sources made or read these bytes", hash)
	}
	return fmt.Sprintf("%s (%s): not known here: no step in this checkout or its federation sources made or read these bytes", path, short(hash))
}
