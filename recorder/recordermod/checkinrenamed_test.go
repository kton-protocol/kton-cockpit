package recordermod

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// renamedCopyWorld is the examples world's recorder variant, recorded with the real shim: a script that
// summarises a csv, data/data.csv and data/measurements.csv (a renamed copy: the same bytes under another name),
// record on, and the summary of data/data.csv checked in. run runs the script on one csv under the shim.
func renamedCopyWorld(t *testing.T) (run func(csv string)) {
	t.Helper()
	cache := ownCache(t)
	lib := filepath.Join(t.TempDir(), "libktontrace.so")
	if out, err := exec.Command("gcc", "-shared", "-fPIC", "-O2", "-o", lib, "../shim/ktontrace.c", "-ldl").CombinedOutput(); err != nil {
		t.Fatalf("building the shim: %v\n%s", err, out)
	}
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	csv := "id,dv\n1,5\n2,7\n"
	r.Write(t, "scripts/summarise.sh", "mkdir -p \"$(dirname \"$2\")\"\nwc -l < \"$1\" > \"$2\"\n")
	r.Write(t, "data/data.csv", csv)
	r.Write(t, "data/measurements.csv", csv)
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "the project")
	capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	real, err := filepath.EvalSymlinks(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(cache, "kton-cockpit", "trace")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	n := 0
	run = func(csv string) {
		t.Helper()
		n++
		cmd := exec.Command("sh", "-c", "sh scripts/summarise.sh "+csv+" out/summary.txt")
		cmd.Dir = real
		cmd.Env = append(os.Environ(), "LD_PRELOAD="+lib, "KTON_TRACE_LOG="+filepath.Join(logs, "run"+strconv.Itoa(n)+".tsv"),
			"KTON_TRACE_HASH=@"+filepath.Join(cache, "kton-cockpit", "watched"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	run("data/data.csv")
	capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"out/summary.txt", "--describe", "scripts/summarise.sh=the summary"})
	})
	if a := checkInJSON(t, "out/summary.txt"); len(a.New) != 0 || len(a.CheckedIn) != 1 {
		t.Fatalf("after the check-in: new %+v, checked in %+v", a.New, a.CheckedIn)
	}
	return run
}

// The bug from the examples world: the same script run again on a renamed copy of its input (the same bytes under
// another name) wrote the same output bytes, and check-in credited them to the run already checked in ("0 new, 1
// already checked in"). A foton names its files by path and hash: the run on data/measurements.csv is another step,
// and the run that last wrote the file's bytes is the one offered.
func TestCheckInOffersTheRunOnARenamedCopyAsNew(t *testing.T) {
	run := renamedCopyWorld(t)
	run("data/measurements.csv")
	a := checkInJSON(t, "out/summary.txt")
	if len(a.New) != 1 || len(a.CheckedIn) != 0 {
		t.Fatalf("%s\nnew %+v, checked in %+v; want the run on data/measurements.csv as new", a.Says, a.New, a.CheckedIn)
	}
	if n := a.New[0]; n.Command != "sh scripts/summarise.sh data/measurements.csv out/summary.txt" ||
		!hasInput(n, "data/measurements.csv") || hasInput(n, "data/data.csv") {
		t.Fatalf("new %+v", n)
	}
}

// The same run again on the same file is the same step: still nothing new.
func TestCheckInTakesTheSameRunAgainAsCheckedIn(t *testing.T) {
	run := renamedCopyWorld(t)
	run("data/data.csv")
	if a := checkInJSON(t, "out/summary.txt"); len(a.New) != 0 || len(a.CheckedIn) != 1 {
		t.Fatalf("%s\nnew %+v, checked in %+v; want the one checked in", a.Says, a.New, a.CheckedIn)
	}
}

// The same command on the same path after the input's bytes changed is another record (a foton names its files
// by path and hash), even when the output's bytes stay the same: check-in offers it (kton-review on #874).
func TestCheckInTakesTheSameCommandOnChangedInputBytesAsNew(t *testing.T) {
	run := renamedCopyWorld(t)
	if err := os.WriteFile("data/data.csv", []byte("id,dv\n1,6\n2,8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("data/data.csv")
	if a := checkInJSON(t, "out/summary.txt"); len(a.New) != 1 || len(a.CheckedIn) != 0 {
		t.Fatalf("%s\nnew %+v, checked in %+v; want the run on the changed data/data.csv as new", a.Says, a.New,
			a.CheckedIn)
	}
}

func hasInput(n newStep, path string) bool {
	for _, f := range n.Inputs {
		if f.Path == path {
			return true
		}
	}
	return false
}
