package cockpit

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// repeatRepo is a repository with the templates the repeat tests say: status replaces this signer's
// previous claim (replace: previous), decision names what it replaces itself (a withdrawal), and note
// carries a log file as evidence.
func repeatRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/status.json", `{"name": "status", "target": "either", "replace": "previous",
  "predicate": "https://example.org/status", "fields": {"state": {"type": "string", "required": true}}}`)
	r.Write(t, ".kton/templates/decision.json", `{"name": "decision", "target": "either",
  "predicate": "https://example.org/decision", "fields": {"state": {"type": "string", "required": true}, "replaces": {"type": "ref"}}}`)
	r.Write(t, ".kton/templates/note.json", `{"name": "note", "target": "either",
  "predicate": "https://example.org/note", "fields": {"text": {"type": "string", "required": true}, "log": {"type": "file", "role": "evidence"}}}`)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "status", "decision", "note")
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

const repeatSubject = "urn:example:item"

func sayOne(t *testing.T, in SayRequest) *SayResult {
	t.Helper()
	if in.Subject == "" {
		in.Subject = repeatSubject
	}
	out, err := New(Start{}).Say(context.Background(), in)
	if err != nil {
		t.Fatalf("say %s %v: %v", in.Template, in.Fields, err)
	}
	return out
}

// nextSecond waits for the clock to pass the second a claim was signed in: a claim is dated to the second,
// so the same statement said twice within one second is one claim, with one id.
func nextSecond() {
	for signed := time.Now().Unix(); time.Now().Unix() <= signed; {
		time.Sleep(50 * time.Millisecond)
	}
}

func working1(step string) SayRequest {
	return SayRequest{Subject: repeatSubject, Template: "working-on", Fields: map[string]string{"step": step, "by-session": testrepo.SessionID}}
}

// storeState is what a say that writes nothing leaves as it was: the commit, and every file of the
// claim registry with its bytes.
func storeState(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(r.HeadSHA(t))
	filepath.WalkDir(filepath.Join(r.Root, ".kton"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		c, _ := os.ReadFile(p)
		b.WriteString("\n" + p + " " + string(c))
		return nil
	})
	st, _ := exec.Command("git", "-C", r.Root, "status", "--porcelain").Output()
	return b.String() + "\n" + string(st)
}

// Without unlessSaid say does not look for a repeat: the lookup costs the kernel's statement-key index on
// the first question, seconds on a large registry (SPEC §8.10). A claim said again is signed anew, as
// before, and the answer names no repeat.
func TestSay_WithoutUnlessSaidARepeatIsSignedAndNotLookedFor(t *testing.T) {
	repeatRepo(t)
	first := sayOne(t, working1("cleaning"))
	nextSecond()
	lookups := repeatLookups.Load()
	again := sayOne(t, working1("cleaning"))
	if n := repeatLookups.Load() - lookups; n != 0 {
		t.Fatalf("a say without unlessSaid looked for a repeat %d time(s)", n)
	}
	if again.RepeatOf != "" || again.Skipped || again.ClaimID == first.ClaimID || !strings.HasPrefix(again.ClaimID, "sha256:") {
		t.Fatalf("without unlessSaid a repeat is signed anew: %+v", again)
	}
	if !strings.HasPrefix(again.Confirmation, "registered") {
		t.Errorf("the repeat is registered as any claim: %q", again.Confirmation)
	}
}

// unlessSaid does not sign a repeat: the answer names the claim in force as the claim, marked skipped, and
// nothing is written or committed. A claim that is no repeat is signed with it as without.
func TestSay_UnlessSaidSkipsARepeatAndWritesNothing(t *testing.T) {
	r := repeatRepo(t)
	first := sayOne(t, SayRequest{Template: "working-on", UnlessSaid: true, Fields: map[string]string{"step": "cleaning", "by-session": testrepo.SessionID}})
	if first.Skipped || first.RepeatOf != "" {
		t.Fatalf("a first claim is signed with unlessSaid: %+v", first)
	}
	before := storeState(t, r)
	again := sayOne(t, SayRequest{Template: "working-on", UnlessSaid: true, Fields: map[string]string{"step": "cleaning", "by-session": testrepo.SessionID}})
	if !again.Skipped || again.ClaimID != first.ClaimID || again.RepeatOf != first.ClaimID {
		t.Fatalf("want skipped, claimId and repeatOf %s: %+v", first.ClaimID, again)
	}
	if !strings.HasPrefix(again.Confirmation, "not said again") {
		t.Errorf("the confirmation says it was not said: %q", again.Confirmation)
	}
	if after := storeState(t, r); after != before {
		t.Errorf("a skipped repeat wrote or committed something")
	}
}

// A repeat is found in the scope the claim joins: the kernel's write registry loads that scope (SPEC §8.10).
func TestSay_ARepeatInAScopeIsFound(t *testing.T) {
	scopedRepo(t)
	in := working1("review")
	in.Scope = "review"
	first := sayOne(t, in)
	in.UnlessSaid = true
	again := sayOne(t, in)
	if !again.Skipped || again.ClaimID != first.ClaimID {
		t.Fatalf("a scoped claim said again: want skipped as %s, got %+v", first.ClaimID, again)
	}
	// The same statement in no scope is another statement.
	in.Scope = ""
	if out := sayOne(t, in); out.Skipped || out.RepeatOf != "" {
		t.Fatalf("the claim outside the scope repeats nothing: %+v", out)
	}
}

// A revert is no repeat: A, then B replacing A, then A's statement again: A is not in force, so the claim
// is signed anew with unlessSaid (ADR-013 A5, kton §7.5). The new claim is then the one
// in force, and saying it again is a repeat of it.
func TestSay_ARevertIsSignedAnew(t *testing.T) {
	repeatRepo(t)
	status := func(state string, unless bool) *SayResult {
		return sayOne(t, SayRequest{Template: "status", UnlessSaid: unless, Fields: map[string]string{"state": state}})
	}
	a := status("open", false)
	b := status("closed", false)
	if b.Replaces != a.ClaimID {
		t.Fatalf("the fixture: closed replaces open, got %q", b.Replaces)
	}
	back := status("open", true)
	if back.RepeatOf != "" || back.Skipped {
		t.Fatalf("a revert is no repeat of the replaced claim: %+v", back)
	}
	c := status("closed", true) // replaces back; repeats b's statement, which back retired
	if c.Skipped || c.RepeatOf != "" || c.ClaimID == b.ClaimID {
		t.Fatalf("closed again after a revert: want signed anew, got %+v", c)
	}
	again := status("open", true)
	if again.Skipped || again.RepeatOf != "" {
		t.Fatalf("open again after closed: a revert with unlessSaid is signed anew, got %+v", again)
	}
	same := status("open", true)
	if !same.Skipped || same.ClaimID != again.ClaimID {
		t.Fatalf("open said again while in force: want skipped as %s, got %+v", again.ClaimID, same)
	}
}

// A claim withdrawn by a claim that names it in replaces is not in force: its statement said again is
// signed anew.
func TestSay_AWithdrawnClaimSaidAgainIsSignedAnew(t *testing.T) {
	repeatRepo(t)
	approved := sayOne(t, SayRequest{Template: "decision", Fields: map[string]string{"state": "approved"}})
	sayOne(t, SayRequest{Template: "decision", Fields: map[string]string{"state": "withdrawn", "replaces": approved.ClaimID}})
	nextSecond()
	again := sayOne(t, SayRequest{Template: "decision", UnlessSaid: true, Fields: map[string]string{"state": "approved"}})
	if again.Skipped || again.RepeatOf != "" || again.ClaimID == approved.ClaimID {
		t.Fatalf("a withdrawn claim's statement again: want signed anew, got %+v", again)
	}
}

// The newest claim of a statement is not the only one: with A1 and A2 both this key's, and B replacing A2
// only, A1 is still in force, and the statement again repeats A1 (kton's Registry.Said, newest first, the
// first in force).
func TestSay_AnOlderClaimStillInForceIsRepeatedWhenTheNewerIsReplaced(t *testing.T) {
	repeatRepo(t)
	approved := func() *SayResult {
		return sayOne(t, SayRequest{Template: "decision", Fields: map[string]string{"state": "approved"}})
	}
	a1 := approved()
	nextSecond()
	a2 := approved()
	if a2.ClaimID == a1.ClaimID {
		t.Fatalf("the fixture: A2 is another claim repeating A1, got %+v", a2)
	}
	sayOne(t, SayRequest{Template: "decision", Fields: map[string]string{"state": "withdrawn", "replaces": a2.ClaimID}})
	nextSecond()
	again := sayOne(t, SayRequest{Template: "decision", UnlessSaid: true, Fields: map[string]string{"state": "approved"}})
	if !again.Skipped || again.RepeatOf != a1.ClaimID || again.ClaimID != a1.ClaimID {
		t.Fatalf("A2 replaced, A1 in force: want skipped as A1 %s, got %+v", a1.ClaimID, again)
	}
}

// Only this repository's own registry counts: a federation source holding the same statement, even signed
// by this key, makes no repeat (SPEC §8.10).
func TestSay_AFederationSourceWithTheSameStatementIsNoRepeat(t *testing.T) {
	theirs := testrepo.New(t)
	ours := repeatRepo(t)
	first := sayOne(t, working1("cleaning"))
	// Our claim moves to the source: the source holds it, our registry no longer does.
	nek := filepath.Join(ours.Root, ".kton", "nekton")
	if err := os.RemoveAll(filepath.Join(theirs.Root, ".kton", "nekton")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(nek, filepath.Join(theirs.Root, ".kton", "nekton")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(nek, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "status", "decision", "note")
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.Root})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	ours.WriteConfig(t, raw)
	ours.Use(t)
	// The union holds it: the source is read.
	about, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "by", Axis: "predicate", Ref: "https://kton.dev/v/working-on"})
	if err != nil || !strings.Contains(func() string { b, _ := json.Marshal(about); return string(b) }(), first.ClaimID) {
		t.Fatalf("the fixture: the union should hold %s through the source (%v)", first.ClaimID, err)
	}
	nextSecond()
	again := sayOne(t, SayRequest{Template: "working-on", UnlessSaid: true, Fields: map[string]string{"step": "cleaning", "by-session": testrepo.SessionID}})
	if again.Skipped || again.RepeatOf != "" || again.ClaimID == first.ClaimID {
		t.Fatalf("a source's claim with the same statement is no repeat: %+v", again)
	}
}

// Another object or other evidence is another statement: no repeat. The same evidence is (kton §7.5).
func TestSay_AnotherObjectOrOtherEvidenceIsNoRepeat(t *testing.T) {
	r := repeatRepo(t)
	r.Write(t, "data/log-a.txt", "run a\n")
	r.Write(t, "data/log-b.txt", "run b\n")
	note := func(text, log string) *SayResult {
		return sayOne(t, SayRequest{Template: "note", UnlessSaid: true, Fields: map[string]string{"text": text, "log": log}})
	}
	first := note("fine", "data/log-a.txt")
	if out := note("fine", "data/log-b.txt"); out.Skipped || out.RepeatOf != "" {
		t.Fatalf("other evidence: want signed as a new statement, got %+v", out)
	}
	if out := note("not fine", "data/log-a.txt"); out.Skipped || out.RepeatOf != "" {
		t.Fatalf("another object: want signed as a new statement, got %+v", out)
	}
	if out := note("fine", "data/log-a.txt"); !out.Skipped || out.ClaimID != first.ClaimID {
		t.Fatalf("the same object and evidence: want skipped as %s, got %+v", first.ClaimID, out)
	}
}

// Without unlessSaid a batch does not look for repeats and signs every claim. With it, a repeat of a claim
// the store holds, or of one earlier in the batch, is not signed: the claims answered in order, the skipped
// ones by the claim in force.
func TestSayBatch_RepeatsInAMixedBatch(t *testing.T) {
	r := repeatRepo(t)
	ctx := context.Background()
	c := New(Start{})
	held := sayOne(t, working1("held"))
	nextSecond()

	lookups := repeatLookups.Load()
	first, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{working1("held"), working1("new"), working1("new"), working1("other")}})
	out := first
	if err != nil {
		t.Fatal(err)
	}
	if n := repeatLookups.Load() - lookups; n != 0 || out.Repeated != 0 || out.Skipped != 0 {
		t.Fatalf("a batch without unlessSaid: want no lookup and no repeat, got %d lookup(s): %+v", n, out)
	}
	for i, cl := range out.Claims {
		if cl.Skipped || cl.RepeatOf != "" || cl.ClaimID == held.ClaimID || cl.ClaimID == "" || !strings.HasPrefix(cl.Confirmation, "registered") {
			t.Errorf("claim %d: without unlessSaid every claim is signed and registered: %+v", i+1, cl)
		}
	}

	// unlessSaid: the repeats are not signed, the new claim is.
	out, err = c.SayBatch(ctx, SayBatchRequest{UnlessSaid: true, Claims: []SayRequest{working1("held"), working1("fresh"), working1("fresh"), working1("other")}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Repeated != 3 || out.Skipped != 3 {
		t.Fatalf("want 3 repeats, all skipped: %+v", out)
	}
	// held repeats the newest of its two claims, which the batch above signed; other the one it signed.
	if !out.Claims[0].Skipped || out.Claims[0].ClaimID != first.Claims[0].ClaimID || out.Claims[3].ClaimID != first.Claims[3].ClaimID || out.Claims[1].Skipped ||
		!out.Claims[2].Skipped || out.Claims[2].ClaimID != out.Claims[1].ClaimID || !out.Claims[3].Skipped {
		t.Fatalf("skipped per claim: %+v", out.Claims)
	}

	// A batch of repeats only writes nothing.
	before := storeState(t, r)
	out, err = c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{
		{Subject: repeatSubject, Template: "working-on", UnlessSaid: true, Fields: map[string]string{"step": "fresh", "by-session": testrepo.SessionID}},
		{Subject: repeatSubject, Template: "working-on", UnlessSaid: true, Fields: map[string]string{"step": "other", "by-session": testrepo.SessionID}},
	}})
	if err != nil || out.Skipped != 2 || out.Pending != nil {
		t.Fatalf("a batch of repeats with unlessSaid per claim: %+v %v", out, err)
	}
	if after := storeState(t, r); after != before {
		t.Errorf("a batch of skipped repeats wrote or committed something")
	}
}

// Within a batch, a claim retired by an earlier claim of the batch is not in force: its statement again is
// signed anew, with unlessSaid too.
func TestSayBatch_ARevertWithinTheBatchIsSignedAnew(t *testing.T) {
	repeatRepo(t)
	open := sayOne(t, SayRequest{Template: "status", Fields: map[string]string{"state": "open"}})
	status := func(state string) SayRequest {
		return SayRequest{Subject: repeatSubject, Template: "status", Fields: map[string]string{"state": state}}
	}
	out, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{UnlessSaid: true, Claims: []SayRequest{status("closed"), status("open"), status("open")}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Claims[0].Replaces != open.ClaimID || out.Claims[1].Skipped || out.Claims[1].RepeatOf != "" {
		t.Fatalf("open after closed in one batch: want signed anew, got %+v", out.Claims)
	}
	if !out.Claims[2].Skipped || out.Claims[2].ClaimID != out.Claims[1].ClaimID || out.Repeated != 1 {
		t.Fatalf("open said twice in one batch: want the second skipped as the first: %+v", out)
	}
}

// A claim of another key that declares this key's keyid in its signature is not this signer's: the kernel's
// Said returns it, by its key, whoever signed it, and say counts the claim only when the signature verifies under the signing key
// (kton-review P1 on #166).
func TestSay_AClaimThatOnlyDeclaresTheKeyidIsNoRepeat(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/decision.json", `{"name": "decision", "target": "either",
  "predicate": "https://example.org/decision", "fields": {"state": {"type": "string", "required": true}}}`)
	ring := t.TempDir()
	lane := keyringKey(t, ring, "lane-a")
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", lane+"\n")
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "decision")
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.SetKeyring(t, ring)
	r.WriteConfig(t, raw)
	r.Use(t)
	theirs := sayOne(t, SayRequest{Template: "decision", As: "lane-a", Fields: map[string]string{"state": "approved"}})

	// lane-a's stored claim now declares my keyid; its signature is still lane-a's.
	me, _, err := keyOf(r.Config(t).NektonKey)
	if err != nil {
		t.Fatal(err)
	}
	laneID := keyIDHexOf(t, lane)
	files, _ := filepath.Glob(filepath.Join(r.Root, ".kton", "nekton", "objects", "*", "*"))
	more, _ := filepath.Glob(filepath.Join(r.Root, ".kton", "nekton", "objects", "*"))
	rewrote := false
	for _, f := range append(files, more...) {
		b, err := os.ReadFile(f)
		if err != nil || !strings.Contains(string(b), laneID) {
			continue
		}
		os.WriteFile(f, []byte(strings.ReplaceAll(string(b), `"keyid":"`+laneID+`"`, `"keyid":"`+me+`"`)), 0o644)
		rewrote = true
	}
	if !rewrote {
		t.Fatal("found no stored claim declaring lane-a's keyid to rewrite")
	}
	nextSecond()
	mine := sayOne(t, SayRequest{Template: "decision", UnlessSaid: true, Fields: map[string]string{"state": "approved"}})
	if mine.Skipped || mine.RepeatOf != "" || mine.ClaimID == theirs.ClaimID {
		t.Fatalf("lane-a's relabelled claim is no repeat of mine: %+v", mine)
	}
}
