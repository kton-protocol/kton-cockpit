package recordermod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// ringKey writes a claims key pair <name>-claims.key/.pub into ring; its public half, hex.
func ringKey(t *testing.T, ring, name string) string {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ring, name+"-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ring, name+"-claims.pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(pub)
}

func storyOf(t *testing.T, path string) story {
	t.Helper()
	var s story
	out := capture(t, func() error { return cmdStory(context.Background(), []string{path, "--json"}) })
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return s
}

// T28 (F5): a note is added later on a published step, signed; the person edits it until someone else has
// reviewed the step (the edit replaces it, the earlier stays in the record); after another key's review, an edit
// is refused and a new note is added instead.
func TestANoteIsEditedUntilSomeoneElseReviews(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/note.json", string(noteTemplate))
	r.Write(t, ".kton/templates/reviews.json", string(reviewsTemplate))
	r.Write(t, ".kton/templates/based-on.json", string(basedOnTemplate))
	ring := t.TempDir()
	r.Write(t, ".kton/keys/peers/user-b-claims.pub", ringKey(t, ring, "user-b")+"\n")
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "note", "reviews", "based-on")
	raw.Trust.Tiers = append(raw.Trust.Tiers, "peers")
	r.SetKeyring(t, ring)
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "models/run2.lst", "run2\n")
	ctx := context.Background()
	id := author(t, r, nil, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	note := func(args ...string) error { return cmdNote(ctx, args) }

	if err := note(id, "--edit", "nothing yet"); err == nil || !strings.Contains(err.Error(), "no note of yours") {
		t.Fatalf("an edit without a note: %v", err)
	}
	if err := note(id, "first look: fine"); err != nil {
		t.Fatal(err)
	}
	if err := note(id, "--edit", "first look: fine, OFV ok"); err != nil {
		t.Fatalf("an edit before any review: %v", err)
	}
	st := storyOf(t, "models/run2.lst").Steps[0]
	if len(st.Notes) != 1 || st.Notes[0].Text != "first look: fine, OFV ok" || !st.Notes[0].Own || st.Notes[0].Replaces == "" ||
		len(st.EarlierNotes) != 1 || st.EarlierNotes[0].Text != "first look: fine" || st.EarlierNotes[0].ReplacedBy != st.Notes[0].ID {
		t.Fatalf("after the edit: notes %+v earlier %+v", st.Notes, st.EarlierNotes)
	}
	if len(st.Description) != 0 || len(st.Rationale) != 0 {
		t.Fatalf("a note shown as a description or rationale: %+v", st)
	}

	// user-b reviews the step (another key, trusted in a tier of its own)
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: id, Template: "reviews", As: "user-b", Fields: map[string]string{"value": "checked"}}); err != nil {
		t.Fatalf("say reviews as user-b: %v", err)
	}
	c.Close()
	err = note(id, "--edit", "changed")
	if err == nil || !strings.Contains(err.Error(), "reviewed by user-b") || !strings.Contains(err.Error(), "only added") {
		t.Fatalf("an edit after user-b's review: %v", err)
	}
	if err := note(id, "second look"); err != nil {
		t.Fatal(err)
	}
	st = storyOf(t, "models/run2.lst").Steps[0]
	if len(st.Notes) != 2 || st.Notes[0].Text != "first look: fine, OFV ok" || st.Notes[1].Text != "second look" || len(st.EarlierNotes) != 1 {
		t.Fatalf("after the review: notes %+v earlier %+v", st.Notes, st.EarlierNotes)
	}
	if len(st.SignedReviews) != 1 || st.SignedReviews[0].By != "user-b" || st.SignedReviews[0].Own || st.SignedReviews[0].Text != "checked" {
		t.Fatalf("reviews %+v", st.SignedReviews)
	}
	text := capture(t, func() error { return cmdStory(ctx, []string{"models/run2.lst"}) })
	for _, w := range []string{"note       first look: fine, OFV ok", "note       second look", "earlier    first look: fine  (", "reviewed   checked  (user-b"} {
		if !strings.Contains(text, w) {
			t.Fatalf("story text lacks %q:\n%s", w, text)
		}
	}
	// a next version of run2 (based on it, writing the same file): its story keeps run2's notes and review,
	// each marked with the version it is on
	r.Write(t, "models/run2.lst", "run2 v2\n")
	v2 := author(t, r, nil, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	c, err = cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: v2, Template: "based-on", Fields: map[string]string{"based-on": id}}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	st = storyOf(t, "models/run2.lst").Steps[0]
	if st.ID != v2 || len(st.Notes) != 2 || st.Notes[1].Text != "second look" || st.Notes[1].On != id || len(st.SignedReviews) != 1 || st.SignedReviews[0].On != id {
		t.Fatalf("v2's story: %+v", st)
	}
	if text := capture(t, func() error { return cmdStory(ctx, []string{"models/run2.lst"}) }); !strings.Contains(text, "second look  (") ||
		!strings.Contains(text, "on "+short(id)+", a version this is based on") {
		t.Fatalf("v2's story text:\n%s", text)
	}
	if noteDraft == nil {
		if err := note("models/run2.lst", "--draft", "x"); err == nil || !strings.Contains(err.Error(), "--draft") {
			t.Fatalf("--draft without the draft path: %v", err)
		}
	}
}

// Another key's replaces does not retire a person's note: only an edit by the same key does. The key is the one
// that verified the claim: n2 declares user-a's keyid, which its signature does not cover (kton-review F1 on #744).
func TestOnlyTheSameKeyRetiresANote(t *testing.T) {
	res := &cockpit.AskResult{}
	b := []byte(`{"records":[{"id":"sha256:n1","tier":"self","verified":true,"key":".kton/keys/self/user-a-claims.pub"},
	  {"id":"sha256:n2","tier":"peers","verified":true,"key":".kton/keys/peers/user-b-claims.pub"},
	  {"id":"sha256:n3","tier":"self","verified":true,"key":".kton/keys/self/user-a-claims.pub"}],
	  "claims":[{"id":"sha256:n1","predicate":"` + noteIRI + `","object":{"value":"mine"},"signatureKeyIds":["aaaa"],"when":"2026-12-16T09:00:00Z"},
	  {"id":"sha256:n2","predicate":"` + noteIRI + `","object":{"value":"theirs","replaces":"sha256:n1"},"signatureKeyIds":["aaaa"],"declaredBy":"key:aaaa","when":"2026-12-16T09:01:00Z"},
	  {"id":"sha256:n3","predicate":"` + reviewsIRI + `","object":{"value":"checked"},"signatureKeyIds":["aaaa"],"when":"2026-12-16T09:02:00Z"}]}`)
	if err := json.Unmarshal(b, res); err != nil {
		t.Fatal(err)
	}
	s := notesOf(res)
	if len(s.Notes) != 2 || len(s.Earlier) != 0 || s.Notes[0].By != "user-a" || s.Notes[1].By != "user-b" || s.Notes[1].Own {
		t.Fatalf("notes %+v earlier %+v", s.Notes, s.Earlier)
	}
	if cur := s.ownCurrent(); cur == nil || cur.ID != "sha256:n1" {
		t.Fatalf("own current %+v", cur)
	}
	if r := s.reviewedByOther(); r != nil {
		t.Fatalf("the person's own review locks their notes: %+v", r)
	}
}

// kton-review F1 on #744: a note signed with this checkout's key whose stored envelope declares user-b's keyid is
// not user-b's note: who signed is the key that verified it, never the keyid the envelope declares.
func TestANotesSignerIsTheKeyThatVerifiedIt(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/note.json", string(noteTemplate))
	ring := t.TempDir()
	pubB := ringKey(t, ring, "user-b")
	r.Write(t, ".kton/keys/peers/user-b-claims.pub", pubB+"\n")
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "note")
	raw.Trust.Tiers = append(raw.Trust.Tiers, "peers")
	r.SetKeyring(t, ring)
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "models/run2.lst", "run2\n")
	ctx := context.Background()
	id := author(t, r, nil, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	var a noteAnswer
	out := capture(t, func() error { return cmdNote(ctx, []string{id, "mine, signed by me", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil || a.Claim == "" {
		t.Fatalf("%v: %s", err, out)
	}
	raw32, err := hex.DecodeString(pubB)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw32)
	keyB := hex.EncodeToString(sum[:])[:16]
	// the stored envelope's declared keyids, changed to user-b's (not covered by the signature)
	changed := false
	err = filepath.WalkDir(filepath.Join(r.Root, ".kton", "nekton"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if strings.Contains(l, a.Claim) {
				lines[i] = keyidField.ReplaceAllString(l, `"keyid":"`+keyB+`"`)
				changed = changed || lines[i] != l
			}
		}
		return os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644)
	})
	if err != nil || !changed {
		t.Fatalf("the claim's keyid was not changed (%v)", err)
	}
	for _, st := range storyOf(t, "models/run2.lst").Steps {
		for _, n := range append(append([]storyNote{}, st.Notes...), st.EarlierNotes...) {
			if n.Text == "mine, signed by me" && (n.By == "user-b" || !n.Own) {
				t.Fatalf("a note signed with this checkout's key shows as %q (own %v), by its declared keyid", n.By, n.Own)
			}
		}
	}
}

var keyidField = regexp.MustCompile(`"keyid"\s*:\s*"[0-9a-fA-F]*"`)

// T29 (F7): the story is found by the bytes' hash: of a file outside the checkout, or of a bare sha256; a
// changed byte finds nothing and says so.
func TestTheStoryIsFoundByContent(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "figures/eda/ids.txt", "1\n2\n")
	id := author(t, r, nil, []string{"figures/eda/ids.txt"}, "sh R/03_eda.R")
	sent := filepath.Join(t.TempDir(), "ids.txt") // a file someone sent: not in any checkout
	if err := os.WriteFile(sent, []byte("1\n2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, _ := fileHash(sent)
	for _, arg := range []string{sent, h} {
		s := storyOf(t, arg)
		if len(s.Steps) == 0 || s.Steps[0].ID != id || s.Steps[0].Role != "made" || s.Hash != h || s.Says != "" {
			t.Fatalf("story of %s: %+v", arg, s)
		}
	}
	if err := os.WriteFile(sent, []byte("1\n2\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := capture(t, func() error { return cmdStory(context.Background(), []string{sent}) })
	if strings.Contains(text, short(id)) || !strings.Contains(text, "not known here") || !strings.Contains(text, "no step") {
		t.Fatalf("a changed byte: %s", text)
	}
	if s := storyOf(t, sent); len(s.Steps) != 0 || !strings.Contains(s.Says, "not known here") {
		t.Fatalf("a changed byte, --json: %+v", s)
	}
}
