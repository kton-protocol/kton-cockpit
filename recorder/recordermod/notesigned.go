package recordermod

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// `cockpit recorder note <foton> '<text>'` adds a signed note on a published step, later (F5, T28): a claim of
// the note template about the step, signed with this checkout's key. `note <foton> --edit '<text>'` replaces the
// person's own newest note, by a new note that names it in replaces (the earlier one stays in the record), until
// someone else has reviewed the step: after a review statement by another key, an edit is refused and a new note
// is added instead. "Until reviewed" is the recorder's read-side rule over the claims about the step; the core
// only signs (kton-cockpit 15.12.: F5 exists as say again).

const (
	noteIRI    = "https://kton.dev/v/pmx/note"    // the note template record on writes
	reviewsIRI = "https://kton.dev/v/pmx/reviews" // the reviews template record on writes
)

// noteDraft is `note <file> --draft`: a draft on an unpublished step (T21), nothing signed. The draft path sets
// it when it is built in; without it, --draft is refused.
var noteDraft func(ctx context.Context, args []string) error

// storyNote is one note or review on a step, as the story shows it.
type storyNote struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// By is the signer as this repository's trust tiers name its key, else "key <keyid>"; Own is this
	// checkout's own key (trust tier self).
	By   string `json:"by,omitempty"`
	Own  bool   `json:"own,omitempty"`
	When string `json:"when,omitempty"`
	// Replaces is the note this one replaced (an edit); ReplacedBy the note that replaced this one.
	Replaces   string `json:"replaces,omitempty"`
	ReplacedBy string `json:"replacedBy,omitempty"`
	// On is the version of the step the note is about, when it is not the step itself: an earlier version this
	// step is based on (one that wrote the same paths).
	On  string `json:"on,omitempty"`
	key string // the key id the claim declares, to tell an edit (the same key) from another's replaces
}

// stepNotes are the notes and reviews about one step.
type stepNotes struct {
	Notes   []storyNote // in force: no note replaced them
	Earlier []storyNote // replaced by a later note
	Reviews []storyNote
}

// reviewedByOther is the first review of the step signed by another key than this checkout's, nil when none.
func (s stepNotes) reviewedByOther() *storyNote {
	for i := range s.Reviews {
		if !s.Reviews[i].Own {
			return &s.Reviews[i]
		}
	}
	return nil
}

// ownCurrent is this checkout's newest note in force, nil when it has none.
func (s stepNotes) ownCurrent() *storyNote {
	var cur *storyNote
	for i := range s.Notes {
		if n := &s.Notes[i]; n.Own && (cur == nil || n.When >= cur.When) {
			cur = n
		}
	}
	return cur
}

// notesOf reads the notes and reviews out of an "about" answer. names maps a key id to the name its trust tier
// file gives it.
func notesOf(res *cockpit.AskResult, names map[string]string) stepNotes {
	var s stepNotes
	if res == nil {
		return s
	}
	own := map[string]bool{}
	for _, r := range res.Records {
		if r.Verified && r.Tier == "self" {
			own[r.ID] = true
		}
	}
	var notes []storyNote
	for _, cl := range res.Claims {
		if cl.Predicate != noteIRI && cl.Predicate != reviewsIRI {
			continue
		}
		n := storyNote{ID: cl.ID, Text: clean(value(cl.Object)), Own: own[cl.ID], When: cl.When, By: signerName(cl.SignatureKeyIDs, cl.DeclaredBy, names),
			key: strings.TrimPrefix(cl.DeclaredBy, "key:")}
		if len(cl.SignatureKeyIDs) > 0 {
			n.key = cl.SignatureKeyIDs[0]
		}
		if cl.Predicate == reviewsIRI {
			s.Reviews = append(s.Reviews, n)
			continue
		}
		if m, ok := cl.Object.(map[string]any); ok {
			if r, ok := m["replaces"].(string); ok {
				n.Replaces = r
			}
		}
		notes = append(notes, n)
	}
	// A note is replaced when a later note of the same signer names it (an edit); another key's replaces does
	// not retire a person's note.
	for i := range notes {
		for j := range notes {
			if i != j && notes[j].Replaces != "" && sameHash(notes[j].Replaces, notes[i].ID) && notes[j].key == notes[i].key {
				notes[i].ReplacedBy = notes[j].ID
			}
		}
	}
	for _, n := range notes {
		if n.ReplacedBy != "" {
			s.Earlier = append(s.Earlier, n)
		} else {
			s.Notes = append(s.Notes, n)
		}
	}
	for _, l := range []*[]storyNote{&s.Notes, &s.Earlier, &s.Reviews} {
		sort.SliceStable(*l, func(i, j int) bool { return (*l)[i].When < (*l)[j].When })
	}
	return s
}

// signerName is the name of the key that signed a claim, by the trust tiers' files (<name>-claims.pub), else
// "key <keyid>".
func signerName(keyIDs []string, declared string, names map[string]string) string {
	ids := append([]string{}, keyIDs...)
	if d := strings.TrimPrefix(declared, "key:"); d != "" {
		ids = append(ids, d)
	}
	for _, id := range ids {
		for k, n := range names {
			if id != "" && (strings.HasPrefix(k, id) || strings.HasPrefix(id, k)) {
				return n
			}
		}
	}
	if len(ids) > 0 && ids[0] != "" {
		return "key " + clean(ids[0])
	}
	return ""
}

// keyNames maps every key id in this repository's trust tiers to the name its file gives it.
func keyNames(ctx context.Context, c *cockpit.Cockpit) map[string]string {
	out := map[string]string{}
	tiers, err := c.TrustList(ctx)
	if err != nil {
		return out
	}
	for _, t := range tiers {
		for _, k := range t.Keys {
			if k.KeyID == "" {
				continue
			}
			n := k.File
			if i := strings.LastIndexAny(n, `/\`); i >= 0 {
				n = n[i+1:]
			}
			n = strings.TrimSuffix(strings.TrimSuffix(n, ".pub"), "-claims")
			out[k.KeyID] = clean(n)
		}
	}
	return out
}

// versionNotes are the notes and reviews on the versions of f among ids: the based-on steps that wrote a path f
// writes, so a note on run2 stays in the story of run2's next version. Each is marked with the version it is on.
func versionNotes(ctx context.Context, c *cockpit.Cockpit, f *cockpit.Foton, ids []string, names map[string]string) stepNotes {
	var out stepNotes
	writes := map[string]bool{}
	for _, x := range f.Files {
		if x.Role == cockpit.RoleOut {
			writes[x.Path] = true
		}
	}
	seen := map[string]bool{f.ID: true, "": true}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		v, err := fotonOf(ctx, c, id)
		if err != nil {
			continue
		}
		same := false
		for _, x := range v.Files {
			same = same || (x.Role == cockpit.RoleOut && writes[x.Path])
		}
		if !same {
			continue
		}
		res, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: v.ID})
		noteUnread(res)
		if err != nil {
			continue
		}
		sn := notesOf(res, names)
		for _, l := range []*[]storyNote{&sn.Notes, &sn.Earlier, &sn.Reviews} {
			for i := range *l {
				(*l)[i].On = v.ID
			}
		}
		out.Notes, out.Earlier, out.Reviews = append(out.Notes, sn.Notes...), append(out.Earlier, sn.Earlier...), append(out.Reviews, sn.Reviews...)
	}
	return out
}

// noteLine is a note or review in the story's text: "first look: fine  (user-a 16.12.)".
func noteLine(n storyNote) string {
	var who []string
	if n.By != "" {
		who = append(who, n.By)
	}
	if t, err := time.Parse(time.RFC3339, n.When); err == nil {
		who = append(who, t.Local().Format("02.01."))
	}
	line := n.Text
	if len(who) > 0 {
		line += "  (" + strings.Join(who, " ") + ")"
	}
	if n.On != "" {
		line += "  on " + short(n.On) + ", a version this is based on"
	}
	return line
}

// reviewedBy is " by user-b on 16.12. (checked)", as far as the review says.
func reviewedBy(r storyNote) string {
	out := ""
	if r.By != "" {
		out += " by " + r.By
	}
	if t, err := time.Parse(time.RFC3339, r.When); err == nil {
		out += " on " + t.Local().Format("02.01.")
	}
	if r.Text != "" {
		out += " (" + r.Text + ")"
	}
	return out
}

type noteAnswer struct {
	Foton    string `json:"foton"`
	Claim    string `json:"claim"`
	Replaces string `json:"replaces,omitempty"`
	Says     string `json:"says"`
}

// cmdNote dispatches `note`: --draft goes to the draft path; every other form signs.
func cmdNote(ctx context.Context, args []string) error {
	for _, a := range args {
		if a == "--draft" || a == "-draft" {
			if noteDraft == nil {
				return errors.New("recorder note --draft: drafts are not built into this cockpit")
			}
			return noteDraft(ctx, args)
		}
	}
	return noteSigned(ctx, args)
}

// noteSigned is `note <foton> [--edit] '<text>' [--json]`.
func noteSigned(ctx context.Context, args []string) error {
	var edit, asJSON bool
	fs := flag.NewFlagSet("recorder note", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&edit, "edit", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return fmt.Errorf("recorder note: %w", err)
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	if len(pos) != 2 || strings.TrimSpace(pos[1]) == "" {
		return usage("note")
	}
	text := strings.TrimSpace(pos[1])
	c, err := open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	f, err := resolveFoton(ctx, c, pos[0])
	if err != nil {
		return fmt.Errorf("recorder note: %s is not a published step here: %w", pos[0], err)
	}
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: f.ID})
	noteUnread(res)
	if err != nil {
		return fmt.Errorf("recorder note: reading the claims about %s: %w", short(f.ID), err)
	}
	sn := notesOf(res, keyNames(ctx, c))
	a := noteAnswer{Foton: f.ID}
	fields := map[string]string{"value": text}
	if edit {
		if r := sn.reviewedByOther(); r != nil {
			return fmt.Errorf("recorder note: %s was reviewed%s: a note on it is no longer edited, only added: cockpit recorder note %s '<text>'",
				short(f.ID), reviewedBy(*r), f.ID)
		}
		cur := sn.ownCurrent()
		if cur == nil {
			return fmt.Errorf("recorder note: no note of yours on %s to edit; add one: cockpit recorder note %s '<text>'", short(f.ID), f.ID)
		}
		fields["replaces"] = cur.ID
		a.Replaces = cur.ID
	}
	said, err := c.Say(ctx, cockpit.SayRequest{Subject: f.ID, Template: "note", Fields: fields})
	if err != nil {
		var ref *cockpit.Refusal
		if errors.As(err, &ref) && strings.Contains(ref.Code, "template") {
			return fmt.Errorf("recorder note: the note was not signed: %w (cockpit recorder record on adds the note template)", err)
		}
		return fmt.Errorf("recorder note: the note was not signed: %w", err)
	}
	a.Claim = said.ClaimID
	if a.Replaces != "" {
		a.Says = fmt.Sprintf("note on %s edited: %s replaces %s, which stays in the record", short(f.ID), short(a.Claim), short(a.Replaces))
	} else {
		a.Says = fmt.Sprintf("note on %s added: %s, signed", short(f.ID), short(a.Claim))
	}
	if asJSON {
		return printJSON(a)
	}
	fmt.Println(a.Says)
	return nil
}
