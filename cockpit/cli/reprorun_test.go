package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// reproRunFixture is a record of somebody's and run folders made from it with `run new --from`: the
// record's output is id,result 1,84.
func reproRunFixture(t *testing.T) (*testrepo.Repo, cockpit.PublishResult) {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	pub, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "double data/in.csv > data/out.csv"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/"+testrepo.Owner+"/"+testrepo.Name+".git")
	return r, *pub
}

// reproRunOnce records a run of the folder work/<slug> that wrote out, as `cockpit run` records it: its
// command runs in the folder.
func reproRunOnce(t *testing.T, r *testrepo.Repo, slug, out string) string {
	t.Helper()
	dir := "work/" + slug
	r.Write(t, dir+"/out/out.csv", out)
	pub, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{dir + "/inputs/data/in.csv"}, Outputs: []string{dir + "/out/out.csv"}, Cmd: "cd " + dir + " && sh run.sh"})
	if err != nil {
		t.Fatal(err)
	}
	return pub.FotonID
}

func refusalCode(err error) string {
	var rf *cockpit.Refusal
	if errors.As(err, &rf) {
		return rf.Code
	}
	return ""
}

// ReproducesFromRun fills the reproduces claim of a run folder made with run new --from a record whose
// bytes it reproduces, from a path relative to the repository root or an absolute one, and Say signs it
// (SPEC §8.2).
func TestReproducesFromRun_FillsTheClaimSaySigns(t *testing.T) {
	r, theirs := reproRunFixture(t)
	ctx := context.Background()
	if err := runNew(ctx, []string{"copy", "--from", theirs.FotonID}); err != nil {
		t.Fatal(err)
	}
	mine := reproRunOnce(t, r, "copy", "id,result\n1,84\n")

	c := cockpit.New(cockpit.Start{})
	for _, dir := range []string{"work/copy", filepath.Join(r.Root, "work", "copy")} {
		rep, err := c.ReproducesFromRun(ctx, dir)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		want := cockpit.SayRequest{Template: "reproduces", Subject: theirs.FotonID,
			SubjectOutputHash: theirs.OutputHashes["data/out.csv"], ReproducedOutput: "work/copy/out/out.csv", ReproducedFotonID: mine}
		if rep.Say.Template != want.Template || rep.Say.Subject != want.Subject || rep.Say.SubjectOutputHash != want.SubjectOutputHash ||
			rep.Say.ReproducedOutput != want.ReproducedOutput || rep.Say.ReproducedFotonID != want.ReproducedFotonID {
			t.Fatalf("%s: filled %+v, want %+v", dir, rep.Say, want)
		}
		if wantLine := "(work/copy reproduces " + theirs.FotonID + ": work/copy/out/out.csv has the bytes of its data/out.csv)"; rep.Line != wantLine {
			t.Errorf("%s: line %q, want %q", dir, rep.Line, wantLine)
		}
	}
	rep, _ := c.ReproducesFromRun(ctx, "work/copy")
	said, err := c.Say(ctx, rep.Say)
	if err != nil {
		t.Fatalf("Say refused the filled claim: %v", err)
	}
	if said.ClaimID == "" || said.Level != "L0" {
		t.Errorf("said %+v, want a claim at L0", said)
	}
}

// What the run folder cannot claim is refused with its code, and nothing is filled: a record id, a
// folder outside the repository, one whose RUN.md names no record, one that has not run, and one whose
// bytes differ from the record's.
func TestReproducesFromRun_RefusesWhatItCannotClaim(t *testing.T) {
	r, theirs := reproRunFixture(t)
	ctx := context.Background()
	if err := runNew(ctx, []string{"other", "--from", theirs.FotonID}); err != nil {
		t.Fatal(err)
	}
	if err := runNew(ctx, []string{"idle", "--from", theirs.FotonID}); err != nil {
		t.Fatal(err)
	}
	reproRunOnce(t, r, "other", "id,result\n1,85\n")
	r.Write(t, "work/plain/RUN.md", "# plain\n\nFrom: work/other\n")

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "RUN.md"), []byte(cockpit.ReproducesLine+theirs.FotonID+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := cockpit.New(cockpit.Start{})
	for _, tc := range []struct{ dir, code, says string }{
		{theirs.FotonID, "argument", "takes the run folder"},
		{outside, "argument", "not a run folder inside this repository"},
		{"../elsewhere", "argument", "not a run folder inside this repository"},
		{"work/plain", "reproduces.norecord", "work/plain was not made from a record"},
		{"work/idle", "run.unrecorded", "work/idle has not run yet"},
		{"work/other", "reproduces.nomatch", "work/other did not produce the bytes"},
	} {
		rep, err := c.ReproducesFromRun(ctx, tc.dir)
		if got := refusalCode(err); got != tc.code || rep != nil {
			t.Errorf("%s: refused %q (%v), filled %v; want %s", tc.dir, got, err, rep, tc.code)
			continue
		}
		if !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: reason %q lacks %q", tc.dir, err, tc.says)
		}
	}
}

// `say reproduces <folder>` is ReproducesFromRun at the shell: it prints the line and signs the claim, and
// a folder whose bytes differ is a refusal (exit 2) that signs nothing.
func TestShellSayReproduces_CallsTheGoAPI(t *testing.T) {
	r, theirs := reproRunFixture(t)
	for _, slug := range []string{"copy", "other"} {
		if out, code := r.Cockpit(t, "run", "new", slug, "--from", theirs.FotonID); code != 0 {
			t.Fatalf("run new %s: %d\n%s", slug, code, out)
		}
	}
	reproRunOnce(t, r, "copy", "id,result\n1,84\n")
	reproRunOnce(t, r, "other", "id,result\n1,85\n")

	out, errOut, code := r.CockpitSplit(t, "say", "reproduces", "work/copy")
	if code != 0 {
		t.Fatalf("say reproduces work/copy exited %d:\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "(work/copy reproduces "+theirs.FotonID+": work/copy/out/out.csv has the bytes of its data/out.csv)") {
		t.Errorf("the line is not printed:\n%s", out)
	}
	out, errOut, code = r.CockpitSplit(t, "say", "reproduces", "work/other")
	if code != 2 || !strings.Contains(errOut, "work/other did not produce the bytes") {
		t.Errorf("say reproduces work/other exited %d, want 2 with the reason:\n%s%s", code, out, errOut)
	}
}

// A run folder's own record is one whose command ran in that folder: another run folder's record of the
// same bytes is not it, or the claim would name somebody else's run as this one (kton-review F1 on #635).
func TestReproducesFromRun_AnotherFoldersRecordIsNotThisRun(t *testing.T) {
	r, theirs := reproRunFixture(t)
	ctx := context.Background()
	for _, slug := range []string{"other", "copy"} {
		if err := runNew(ctx, []string{slug, "--from", theirs.FotonID}); err != nil {
			t.Fatal(err)
		}
	}
	reproRunOnce(t, r, "other", "id,result\n1,84\n")
	r.Write(t, "work/copy/out/out.csv", "id,result\n1,84\n") // the bytes, but no record of its own run
	_, err := cockpit.New(cockpit.Start{}).ReproducesFromRun(ctx, "work/copy")
	if refusalCode(err) != "run.unrecorded" {
		t.Errorf("work/copy without its own record: %v, want run.unrecorded", err)
	}
}

// A RUN.md naming a record this repository cannot read is foton.unknown: no claim and no crash
// (kton-review F1 on #635).
func TestReproducesFromRun_ARecordNotHereIsFotonUnknown(t *testing.T) {
	r, _ := reproRunFixture(t)
	r.Write(t, "work/ghost/RUN.md", "# ghost\n\nReproduces: sha256:"+strings.Repeat("ab", 32)+"\n")
	r.Write(t, "work/ghost/inputs/data/in.csv", "id,value\n1,42\n")
	reproRunOnce(t, r, "ghost", "id,result\n1,84\n")
	_, err := cockpit.New(cockpit.Start{}).ReproducesFromRun(context.Background(), "work/ghost")
	if refusalCode(err) != "foton.unknown" {
		t.Errorf("a RUN.md naming a record not here: %v, want foton.unknown", err)
	}
}
