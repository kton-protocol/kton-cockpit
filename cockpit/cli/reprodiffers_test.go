package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// writeDiffers puts steps@1's differs template into the repository as its own, not allowed yet.
func writeDiffers(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "packages", "steps", "templates", "differs.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.Write(t, ".kton/templates/differs.json", string(b))
}

// admitDiffers puts steps@1's differs template into the repository as its own and allows it, as an
// installed steps@1 offers it (ADR-037).
func admitDiffers(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	writeDiffers(t, r)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "differs")
	r.WriteConfig(t, raw)
}

// A run folder whose output has other bytes than the record it reproduces: where the repository admits
// differs, ReproducesFromRun fills the claim for the output of the same name and says it does not
// reproduce, and Say signs a differs claim naming the run and the record's output (ADR-037 section 4).
// The commit names the reproduction and the file. Without differs it stays reproduces.nomatch.
func TestReproducesFromRun_ARunThatDiffersIsSignedAsDiffers(t *testing.T) {
	r, theirs := reproRunFixture(t)
	ctx := context.Background()
	if err := runNew(ctx, []string{"other", "--from", theirs.FotonID}); err != nil {
		t.Fatal(err)
	}
	mine := reproRunOnce(t, r, "other", "id,result\n1,85\n")
	c := cockpit.New(cockpit.Start{})
	if _, err := c.ReproducesFromRun(ctx, "work/other"); refusalCode(err) != "reproduces.nomatch" {
		t.Fatalf("without differs: want reproduces.nomatch, got %v", err)
	}
	writeDiffers(t, r)
	if _, err := c.ReproducesFromRun(ctx, "work/other"); refusalCode(err) != "reproduces.nomatch" {
		t.Fatalf("with differs there but not allowed: want reproduces.nomatch, got %v", err)
	}

	admitDiffers(t, r)
	rep, err := c.ReproducesFromRun(ctx, "work/other")
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Differs || rep.Say.Template != "reproduces" || rep.Say.Subject != theirs.FotonID || rep.Say.ReproducedOutput != "work/other/out/out.csv" ||
		rep.Say.SubjectOutputHash != theirs.OutputHashes["data/out.csv"] || rep.Say.ReproducedFotonID != mine {
		t.Fatalf("filled %+v", rep)
	}
	if want := "(work/other does not reproduce " + theirs.FotonID + ": work/other/out/out.csv has other bytes than its data/out.csv)"; rep.Line != want {
		t.Errorf("line %q, want %q", rep.Line, want)
	}
	said, err := c.Say(ctx, rep.Say)
	if err != nil {
		t.Fatalf("Say refused the run that differs: %v", err)
	}
	if said.Level != "" || len(said.Differs) != 1 || said.Differs[0] != "data/out.csv" || said.ClaimID == "" {
		t.Fatalf("said %+v, want a differs claim naming data/out.csv", said)
	}
	about, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: theirs.FotonID})
	if err != nil {
		t.Fatal(err)
	}
	var found string
	for _, cl := range about.Claims {
		if cl.ID == said.ClaimID {
			b, _ := json.Marshal(cl)
			found = string(b)
		}
	}
	for _, want := range []string{"https://kton.dev/v/pmx/differs", mine, `data/out.csv`} {
		if !strings.Contains(found, want) {
			t.Errorf("the differs claim does not carry %s: %s", want, found)
		}
	}
	if strings.Contains(found, `"level"`) {
		t.Errorf("a differs claim carries a level: %s", found)
	}
	subject, err := exec.Command("git", "-C", r.Root, "log", "-1", "--format=%s").Output()
	if err != nil {
		t.Fatal(err)
	}
	if s := string(subject); !strings.Contains(s, "differs") || !strings.Contains(s, "reproduces") || !strings.Contains(s, "data/out.csv") {
		t.Errorf("the commit's subject does not name the reproduction and the file: %q", s)
	}
}

// A differs claim is never filled by a caller: say differs is refused, as SayIn refuses it (SPEC §8.2); and a
// reproduces call that could not be compared (a field missing) is not a difference: nothing is signed.
func TestSay_DiffersIsSignedOnlyFromSaysOwnComparison(t *testing.T) {
	r, theirs := reproRunFixture(t)
	admitDiffers(t, r)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: theirs.FotonID, Template: "differs",
		Fields: map[string]string{"reproducedBy": theirs.FotonID, "differs": `["data/out.csv"]`}}); refusalCode(err) != "argument" {
		t.Errorf("say differs with the fields filled: want argument, got %v", err)
	}
	cfg := r.Config(t)
	if _, err := cockpit.SayIn(ctx, cfg, nil, "", theirs.FotonID, "differs", map[string]string{"reproducedBy": theirs.FotonID, "differs": "[]"}, ""); refusalCode(err) != "argument" {
		t.Errorf("SayIn differs: want argument, got %v", err)
	}
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: theirs.FotonID, Template: "reproduces",
		SubjectOutputHash: theirs.OutputHashes["data/out.csv"], ReproducedFotonID: theirs.FotonID}); refusalCode(err) != "reproduction.not-met" {
		t.Errorf("a reproduces call with no reproducedOutput: want reproduction.not-met, got %v", err)
	}
	out, err := exec.Command("git", "-C", r.Root, "log", "--format=%s").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "claim:") {
		t.Errorf("a refused say committed a claim: %s", out)
	}
}

// kton-review #754: a differs claim is signed only from say's own comparison — so the comparison must be about the
// subject and the reproducing record. A hash that is no output of the subject, and a "reproducing" record that does
// not exist, compare as "not matching" and must not become a signed differs claim against the subject.
func TestSay_DiffersOnlyComparesTheSubjectsOwnOutput(t *testing.T) {
	r, theirs := reproRunFixture(t)
	admitDiffers(t, r)
	ctx := context.Background()
	r.Write(t, "unrelated.csv", "anything\n")
	c := cockpit.New(cockpit.Start{})
	said, err := c.Say(ctx, cockpit.SayRequest{Subject: theirs.FotonID, Template: "reproduces",
		SubjectOutputHash: "sha256:" + "ab" + "0000000000000000000000000000000000000000000000000000000000000000"[2:],
		ReproducedOutput:  "unrelated.csv",
		ReproducedFotonID: "sha256:" + "1111111111111111111111111111111111111111111111111111111111111111"})
	if err == nil {
		t.Fatalf("a hash that is no output of the subject and a record that does not exist were signed as differs: %+v", said)
	}
}

// Each grounding of a differs claim is checked on its own (kton-review #754): the compared hash an output of the
// subject, the reproducing record there and verified by a key of the trust tiers, and the reproduced file's bytes
// one of its outputs. Each failure is reproduction.not-met naming why, and nothing is signed.
func TestSay_DiffersIsGroundedInTheRecords(t *testing.T) {
	r, theirs := reproRunFixture(t)
	admitDiffers(t, r)
	ctx := context.Background()
	if err := runNew(ctx, []string{"other", "--from", theirs.FotonID}); err != nil {
		t.Fatal(err)
	}
	mine := reproRunOnce(t, r, "other", "id,result\n1,85\n")
	r.Write(t, "unrecorded.csv", "id,result\n1,86\n")

	// a record of the same run signed by a key no trust tier holds
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	strangerKey := filepath.Join(t.TempDir(), "stranger.key")
	if err := os.WriteFile(strangerKey, []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := r.Config(t)
	r.Write(t, "work/other/out/strange.csv", "id,result\n1,87\n")
	a, err := binaries.New(cfg).Author(ctx, binaries.AuthorInput{Inputs: []string{"work/other/inputs/data/in.csv"},
		Outputs: []string{"work/other/out/strange.csv"}, Cmd: "cd work/other && sh run.sh strange", SignKey: strangerKey})
	if err != nil {
		t.Fatal(err)
	}

	out := theirs.OutputHashes["data/out.csv"]
	c := cockpit.New(cockpit.Start{})
	for _, tc := range []struct {
		name, subjectOutput, file, by, says string
	}{
		{"the input, not an output", inputHash(t, r, "data/in.csv"), "work/other/out/out.csv", mine, "is no output of"},
		{"no such record", out, "work/other/out/out.csv", "sha256:" + strings.Repeat("1", 64), "cannot be read"},
		{"a record no tier verifies", out, "work/other/out/strange.csv", a.ID, "signed by no key"},
		{"a file the record does not name", out, "unrecorded.csv", mine, "does not record unrecorded.csv"},
	} {
		_, err := c.Say(ctx, cockpit.SayRequest{Subject: theirs.FotonID, Template: "reproduces",
			SubjectOutputHash: tc.subjectOutput, ReproducedOutput: tc.file, ReproducedFotonID: tc.by})
		if refusalCode(err) != "reproduction.not-met" || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: want reproduction.not-met saying %q, got %v", tc.name, tc.says, err)
		}
	}
	log, err := exec.Command("git", "-C", r.Root, "log", "--format=%s").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "claim: differs") {
		t.Errorf("an ungrounded difference was committed: %s", log)
	}
}

func inputHash(t *testing.T, r *testrepo.Repo, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return core.HashBytes(b)
}
