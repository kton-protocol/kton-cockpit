package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"kton.dev/plankton/core"
)

// A record `cockpit run` made is laid out again as a run folder, so the clone runs the same command.
func TestLayoutOf_ARunFolderStaysOne(t *testing.T) {
	rec := &binaries.FotonDetail{ID: "sha256:aa", Cmd: "cd runs/first && python3 run.py",
		Inputs: []binaries.FotonFile{{Path: "runs/first/inputs/in.csv"}, {Path: "runs/first/run.py"}}}
	files, script, body := layoutOf(rec)
	if script != "run.py" || body != "" {
		t.Fatalf("script %q body %q", script, body)
	}
	if files[0].to != "inputs/in.csv" || files[1].to != "run.py" {
		t.Errorf("placed at %q, %q", files[0].to, files[1].to)
	}
}

// Any other record keeps its paths under inputs/, and run.sh moves its outputs to out/ — moved, so a
// second run does not count them as inputs.
func TestLayoutOf_AnyOtherRecordGetsARunScript(t *testing.T) {
	rec := &binaries.FotonDetail{ID: "sha256:bb", Cmd: "python3 session-1/clean.py",
		Inputs:  []binaries.FotonFile{{Path: "data/runs.csv"}, {Path: "session-1/clean.py"}},
		Outputs: []binaries.FotonFile{{Path: "session-1/clean.csv"}}}
	files, script, body := layoutOf(rec)
	if script != "run.sh" || files[0].to != "inputs/data/runs.csv" {
		t.Fatalf("script %q, first at %q", script, files[0].to)
	}
	for _, want := range []string{"cd inputs\n", "python3 session-1/clean.py\n", `mv "session-1/clean.csv" ../out/`} {
		if !strings.Contains(body, want) {
			t.Errorf("run.sh lacks %q:\n%s", want, body)
		}
	}
}

// A locator that cannot be fetched over HTTP is tried as git at the pinned commit, and bytes are
// taken only when they hash to what the record names.
func TestFetch_GitAtThePinnedCommitAndOnlyTheRecordedBytes(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "origin.git")
	work := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	must(t, exec.Command("git", "init", "-q", "--bare", "-b", "main", bare).Run())
	git(work, "init", "-q", "-b", "main")
	must(t, os.WriteFile(filepath.Join(work, "a.txt"), []byte("first\n"), 0o644))
	git(work, "add", "a.txt")
	git(work, "commit", "-qm", "1")
	sha := git(work, "rev-parse", "HEAD")
	git(work, "push", "-q", bare, "main")

	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+bare+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/someone/somewhere.git")
	uri := "https://raw.githubusercontent.com/someone/somewhere/" + sha + "/a.txt"

	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // the backend's clone cache, not the user's
	b, _, err := cockpit.FetchVerified(context.Background(), core.HashBytes([]byte("first\n")), []string{uri})
	if err != nil || string(b) != "first\n" {
		t.Fatalf("got %q, %v", b, err)
	}
	// The negative control: the same locator, a different recorded hash.
	if _, _, err := cockpit.FetchVerified(context.Background(), core.HashBytes([]byte("other\n")), []string{uri}); err == nil {
		t.Error("bytes that do not match the recorded hash were accepted")
	}
}

func TestReproducesOf(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RUN.md")
	must(t, os.WriteFile(p, []byte("# x\n\nReproduces: sha256:abc\nSigned by: keyid k\n"), 0o644))
	if got := reproducesOf(p); got != "sha256:abc" {
		t.Errorf("got %q", got)
	}
	must(t, os.WriteFile(p, []byte("# x\n\nFrom: runs/first\n"), 0o644))
	if got := reproducesOf(p); got != "" {
		t.Errorf("a run folder from a folder names %q", got)
	}
}

// `run new --from sha256:<foton>` lays a record's inputs out in a run folder, each fetched by its
// locators and checked against the record; when no locator yields the bytes it refuses and leaves no
// folder (the fetch is cockpit.FetchVerified, SPEC §12.3).
func TestRunNewFrom_ARecordsInputsAreFetchedAndChecked(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	pub, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "double data/in.csv > data/out.csv"})
	if err != nil {
		t.Fatal(err)
	}
	// The checkout no longer holds the recorded bytes, so the locator relative to it (SPEC §5.2) yields nothing.
	r.Write(t, "data/in.csv", "id,value\n1,43\n")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.Join(t.TempDir(), "nowhere.git")+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/"+testrepo.Owner+"/"+testrepo.Name+".git")
	if err := runNew(context.Background(), []string{"lost", "--from", pub.FotonID}); err == nil ||
		!strings.Contains(err.Error(), "input data/in.csv: no locator yields the recorded bytes") {
		t.Fatalf("an input no locator yields: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "work", "lost")); !os.IsNotExist(err) {
		t.Error("work/lost is left behind after the refusal")
	}

	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	if err := runNew(context.Background(), []string{"copy", "--from", pub.FotonID}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(r.Root, "work", "copy", "inputs", "data", "in.csv"))
	if err != nil || string(b) != "id,value\n1,42\n" {
		t.Fatalf("the input in the run folder: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(r.Root, "work", "copy", "RUN.md")); err != nil || !strings.Contains(string(b), reproducesLine+pub.FotonID) {
		t.Errorf("RUN.md: %q %v", b, err)
	}
}

// `run new --from` reads the record past a federation source that cannot be read, as ask does, and says
// that source on stderr once (SPEC §9.8, SPEC §12.3).
func TestRunNewFrom_ReadsPastASourceItCannotReadAndSaysIt(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	pub, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "double data/in.csv > data/out.csv"})
	if err != nil {
		t.Fatal(err)
	}
	addSources(t, r, map[string]string{"name": "gone", "kind": "dir", "path": filepath.Join(t.TempDir(), "not-there")})
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/"+testrepo.Owner+"/"+testrepo.Name+".git")
	out, errOut, code := r.CockpitSplit(t, "run", "new", "copy", "--from", pub.FotonID)
	if code != 0 {
		t.Fatalf("run new --from exited %d with a source gone:\n%s%s", code, out, errOut)
	}
	if n := strings.Count(errOut, "source gone can't be read: "); n != 1 {
		t.Errorf("the unread source is said %d times on stderr, want once:\n%s", n, errOut)
	}
	if b, err := os.ReadFile(filepath.Join(r.Root, "work", "copy", "inputs", "data", "in.csv")); err != nil || string(b) != "id,value\n1,42\n" {
		t.Errorf("the input in the run folder: %q %v", b, err)
	}
}

// run list asks about each run's record and what it reproduces; past a federation source it can't read it
// still lists the runs and says that source once on stderr, in the text and the JSON form (SPEC §9.8; kton-review
// on #554: the lines had no test).
func TestRunList_ReadsPastASourceItCannotReadAndSaysItOnce(t *testing.T) {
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
	if out, code := r.Cockpit(t, "run", "new", "copy", "--from", pub.FotonID); code != 0 {
		t.Fatalf("run new --from: %d\n%s", code, out)
	}
	addSources(t, r, map[string]string{"name": "gone", "kind": "dir", "path": filepath.Join(t.TempDir(), "not-there")})
	for _, form := range [][]string{{"run", "list"}, {"run", "list", "--json"}} {
		out, errOut, code := r.CockpitSplit(t, form...)
		if code != 0 {
			t.Fatalf("%v exited %d with a source gone:\n%s%s", form, code, out, errOut)
		}
		if !strings.Contains(out, "copy") {
			t.Errorf("%v does not list the run:\n%s", form, out)
		}
		if n := strings.Count(errOut, "source gone can't be read: "); n != 1 {
			t.Errorf("%v says the unread source %d times on stderr, want once:\n%s", form, n, errOut)
		}
	}
}

// A record whose output sits in a folder none of its inputs are in reproduces through `run new --from`
// and the run: run.sh makes its outputs' folders before the command runs (an R step writing
// figures/….svg had none to write into), and the run's outputs are the record's bytes.
func TestRunNewFrom_AnOutputInAFolderNoInputIsInReproduces(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution = hostExecution
	r.WriteConfig(t, raw)
	r.Use(t)
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "figures/plot/out.csv", "id,value\n1,42\n")
	pub, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"figures/plot/out.csv"}, Cmd: "cp data/in.csv figures/plot/out.csv"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/"+testrepo.Owner+"/"+testrepo.Name+".git")
	if out, code := r.Cockpit(t, "run", "new", "copy", "--from", pub.FotonID); code != 0 {
		t.Fatalf("run new --from: %d\n%s", code, out)
	}
	out, code := r.Cockpit(t, "run", "copy")
	if code != 0 {
		t.Fatalf("the run: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "same bytes as ") {
		t.Errorf("the run does not reproduce the record:\n%s", out)
	}
	if b, err := os.ReadFile(filepath.Join(r.Root, "work", "copy", "out", "out.csv")); err != nil || string(b) != "id,value\n1,42\n" {
		t.Errorf("the output in the run folder: %q %v", b, err)
	}
}

// A record's paths are whatever its signer wrote: one that leaves the run folder, an input's or an
// output's, is refused before anything is written.
func TestRunNewFrom_APathOutsideTheRunFolderIsRefused(t *testing.T) {
	for _, rec := range []*binaries.FotonDetail{
		{ID: "sha256:cc", Cmd: "cp a b", Inputs: []binaries.FotonFile{{Path: "../../a"}}},
		{ID: "sha256:cc", Cmd: "cd runs/first && sh run.sh",
			Inputs: []binaries.FotonFile{{Path: "runs/first/../../x/run.sh"}, {Path: "runs/first/run.sh"}}},
		{ID: "sha256:cc", Cmd: "cp a b", Inputs: []binaries.FotonFile{{Path: "a"}}, Outputs: []binaries.FotonFile{{Path: "/etc/b"}}},
		{ID: "sha256:cc", Cmd: "cp a b", Inputs: []binaries.FotonFile{{Path: "a"}}, Outputs: []binaries.FotonFile{{Path: "x/../../b"}}},
	} {
		files, _, _ := layoutOf(rec)
		if err := staysInside(rec, files); err == nil || !strings.Contains(err.Error(), "outside the run folder") {
			t.Errorf("%+v: %v", rec, err)
		}
	}
	ok := &binaries.FotonDetail{ID: "sha256:cc", Cmd: "cp a b", Inputs: []binaries.FotonFile{{Path: "a"}}, Outputs: []binaries.FotonFile{{Path: "fig/b"}}}
	files, _, _ := layoutOf(ok)
	if err := staysInside(ok, files); err != nil {
		t.Errorf("a path inside: %v", err)
	}
}

// The command, not only the helper, refuses a run-folder record whose input climbs out of its folder,
// and writes nothing: the kernel's own path rule takes "runs/first/../../x/run.sh" (it cleans to
// "x/run.sh"), but laid out as a run folder it would land outside it (kton-review on #841).
func TestRunNewFrom_TheCommandRefusesAClimbingPathAndWritesNothing(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution = hostExecution
	r.WriteConfig(t, raw)
	r.Use(t)
	r.Write(t, "runs/first/run.sh", "echo b > b\n")
	r.Write(t, "x/run.sh", "elsewhere\n")
	r.Write(t, "runs/first/b", "b\n")
	pub, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"runs/first/run.sh", "runs/first/../../x/run.sh"}, Outputs: []string{"runs/first/b"},
		Cmd: "cd runs/first && sh run.sh"})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/"+testrepo.Owner+"/"+testrepo.Name+".git")
	out, code := r.Cockpit(t, "run", "new", "copy", "--from", pub.FotonID)
	if code == 0 || !strings.Contains(out, "outside the run folder") {
		t.Errorf("run new --from: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "work", "copy")); err == nil {
		t.Error("the run folder was made")
	}
}
