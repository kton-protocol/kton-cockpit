package recordermod

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// nmfeRepo is a project after the work: nm_data.csv delivered, run1 run by nmfe75 in the folder
// (its scratch files left beside it, as NONMEM leaves them), gof.R reading run1.lst. The scratch files are on disk.
func nmfeRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	for p, b := range nmfeFiles {
		r.Write(t, p, b)
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "the project")
	return r
}

var nmfeFiles = map[string]string{
	"nm_data.csv": "ID,TIME,DV\n1,0,0\n", "run1.mod": "$PROBLEM run1\n$DATA nm_data.csv\n",
	"run1.lst": "OFV 104\n", "run1.ext": "ITERATION OBJ\n", "gof.R": "gof\n", "gof.png": "png\n",
	"PRSIZES.f90": "LVR=30\n", "FDATA": "1,0,0\n", "gfortran.txt": "gfortran 12\n", "nmprd4p.mod": "MODULE\n",
	"LINK.LNK": "link\n", "INTER": "iteration 0\n", "LINKC.LNK": "linkc\n", "compile.lnk": "compile\n",
	"model.o": "obj\n", "extra.o": "obj 2\n", "nmexec": "elf\n",
}

// gofStep logs Rscript gof.R run1: it reads run1.lst and nm_data.csv and writes gof.png.
func gofStep(l *traceLog) {
	l.add(900, 1, "exec", "q", l.root, "sh -c 'Rscript gof.R run1'")
	l.read(900, 1, "gof.R", nmfeFiles["gof.R"])
	l.read(900, 1, "run1.lst", nmfeFiles["run1.lst"])
	l.read(900, 1, "nm_data.csv", nmfeFiles["nm_data.csv"])
	l.write(900, 1, "gof.png", nmfeFiles["gof.png"])
}

func paths(fs []stepFile) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Path)
	}
	return strings.Join(out, ",")
}

// B.9 (git): a step's outputs are its results, not the tool's working files. nmfe75 leaves NONMEM's scratch
// files (by name), what its compiler and linker write (by who wrote them) and FSUBS.f90 it removes; check-in
// lists run1.lst and run1.ext alone, and a scratch file an earlier run left is no input. A build the person runs
// keeps what its linker writes.
func TestCheckInLeavesNonmemScratchOut(t *testing.T) {
	r := nmfeRepo(t)
	l := &traceLog{root: r.Root}
	l.add(300, 1, "exec", "q", r.Root, "sh -c 'nmfe75 run1.mod run1.lst'")
	l.add(301, 300, "exec", "q", r.Root, "/bin/sh /opt/nonmem/nm75/util/nmfe75 run1.mod run1.lst")
	l.read(301, 300, "run1.mod", nmfeFiles["run1.mod"])
	l.read(301, 300, "nm_data.csv", nmfeFiles["nm_data.csv"])
	l.read(301, 300, "PRDERR", "an earlier run's\n")
	l.write(301, 300, "FSUBS.f90", "C generated\n")
	for _, p := range []string{"PRSIZES.f90", "FDATA", "gfortran.txt", "nmprd4p.mod", "LINK.LNK"} {
		l.write(301, 300, p, nmfeFiles[p])
	}
	l.add(302, 301, "exec", "q", r.Root, "gfortran -c FSUBS.f90 -o model.o")
	l.write(302, 301, "model.o", nmfeFiles["model.o"])
	l.write(306, 302, "extra.o", nmfeFiles["extra.o"]) // a process the compiler forked, before any exec of its own
	l.add(303, 301, "exec", "q", r.Root, "/usr/bin/ld -o nmexec model.o")
	l.write(303, 301, "nmexec", nmfeFiles["nmexec"])
	l.add(304, 301, "exec", "q", r.Root, "./nmexec")
	l.read(304, 301, "FDATA", nmfeFiles["FDATA"])
	l.write(304, 301, "run1.lst", nmfeFiles["run1.lst"])
	l.write(304, 301, "run1.ext", nmfeFiles["run1.ext"])
	l.write(304, 301, "INTER", nmfeFiles["INTER"])
	l.add(305, 301, "exec", "q", r.Root, "rm -f FSUBS.f90")
	l.add(305, 301, "unlink", "-", "FSUBS.f90", "")
	gofStep(l)
	l.add(950, 1, "exec", "q", r.Root, "sh -c 'gcc -o prog prog.c'")
	l.add(951, 950, "exec", "q", r.Root, "gcc -o prog prog.c")
	l.read(951, 950, "prog.c", "int main(){}\n")
	l.add(952, 951, "exec", "q", r.Root, "/usr/libexec/gcc/collect2 -o prog")
	l.write(952, 951, "prog", "elf\n")
	l.save(t)

	a := checkInJSON(t, "gof.png")
	if len(a.New) != 2 || a.New[0].Command != "nmfe75 run1.mod run1.lst" {
		t.Fatalf("new: %+v", a.New)
	}
	nm := a.New[0]
	if got := paths(nm.Outputs); got != "run1.lst,run1.ext" {
		t.Errorf("outputs of nmfe75: %s, want run1.lst,run1.ext", got)
	}
	if got := paths(nm.Inputs); got != "run1.mod,nm_data.csv" {
		t.Errorf("inputs of nmfe75: %s, want run1.mod,nm_data.csv", got)
	}
	for _, f := range a.New[1].Inputs {
		if f.Path == "run1.lst" && f.From != nm.ID {
			t.Errorf("gof.R's run1.lst from %q, want the nmfe75 step %s", f.From, nm.ID)
		}
	}
	steps, err := readTrace(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	last := steps[len(steps)-1]
	if last.Command != "gcc -o prog prog.c" || len(last.Writes) != 1 || last.Writes[0].Path != "prog" {
		t.Errorf("the person's build: %q writes %+v, want prog", last.Command, last.Writes)
	}
}

// B.9 (improve): `cockpit improve nmfe75` runs NONMEM in improve, logs the run itself under the command it
// publishes (nmfe75 run1.mod run1.lst, with a remote line naming the improve step) and publishes it with its
// outputs as improve keeps them, scratch included. Check-in lists that run as checked in, not as a new step, so it
// is not published twice; the same log without the remote line is a rerun of the published command and stays new.
func TestCheckInTakesAnImproveRunAsCheckedIn(t *testing.T) {
	r := nmfeRepo(t)
	res, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs:  []string{"run1.mod", "nm_data.csv"},
		Outputs: []string{"run1.lst", "run1.ext", "INTER", "LINKC.LNK", "compile.lnk"}, Cmd: "nmfe75 run1.mod run1.lst"})
	if err != nil {
		t.Fatal(err)
	}
	run := func(remote bool) checkInAnswer {
		l := &traceLog{root: r.Root}
		l.add(400, 399, "exec", "q", r.Root, "nmfe75 run1.mod run1.lst")
		l.read(400, 399, "nm_data.csv", nmfeFiles["nm_data.csv"])
		l.read(400, 399, "run1.mod", nmfeFiles["run1.mod"])
		for _, p := range []string{"INTER", "LINKC.LNK", "compile.lnk", "run1.ext", "run1.lst"} {
			l.add(400, 399, "open", "w", p, "new=1")
			l.add(400, 399, "closew", "w", p, "sha256="+hexSum(nmfeFiles[p]))
		}
		if remote {
			l.add(400, 399, "remote", "-", r.Root, "improve=step-1;run=run-1")
		}
		gofStep(l)
		l.save(t)
		return checkInJSON(t, "gof.png")
	}
	a := run(true)
	if len(a.New) != 1 || a.New[0].Command != "Rscript gof.R run1" {
		t.Fatalf("new %+v, want gof.R alone (run1 is published by cockpit improve nmfe75)", a.New)
	}
	if !strings.Contains(fmt.Sprint(a.CheckedIn), res.FotonID) || !strings.Contains(fmt.Sprint(a.CheckedIn), "run1") {
		t.Errorf("checked in %+v, want run1's %s", a.CheckedIn, short(res.FotonID))
	}
	for _, f := range a.New[0].Inputs {
		if f.Path == "run1.lst" && f.From != res.FotonID {
			t.Errorf("gof.R's run1.lst from %q, want the published %s", f.From, short(res.FotonID))
		}
	}
	if a := run(false); len(a.New) != 2 || paths(a.New[0].Outputs) != "run1.ext,run1.lst" {
		t.Fatalf("without the remote line: new %+v, want the rerun as new with its results alone", a.New)
	}
}
