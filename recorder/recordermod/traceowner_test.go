package recordermod

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The names the shim gives a log made from KTON_TRACE_LOG with %p carry the pid of its first process.
func TestLogOwnerFromTheShimsNames(t *testing.T) {
	for name, want := range map[string][]int{
		"shell-30145.tsv":      {30145},
		"shell-30145-2.tsv":    {2, 30145},
		"trace-77.tsv":         {77},
		"r-1-2345.tsv":         {2345, 1},
		"trace.tsv":            nil,
		"positron-console.tsv": nil,
	} {
		if got := logOwner(filepath.Join("/x", name)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// A NONMEM run from a person's shell (a script like nmfe75) reads its dataset in a subshell forked without exec
// (`$(cat … | cksum)`): the log names that subshell only as the parent of `cat`. In the run's own log (the shim's
// shell-<pid>.tsv) it is part of the run, so the run's input is the dataset and check-in finds the data step
// that made it; found by a person's run by hand, 16.12. In a log of no one process (one file for all) a process of
// unknown parent stays a step of its own, as before.
func TestAForkedSubshellBelongsToTheRunWhoseLogItIs(t *testing.T) {
	r, _ := checkInRepo(t)
	dir := useSharedTrace(t)
	r.Write(t, "qc.sh", "qc\n")
	r.Write(t, "data/nm_data.csv", "ID,DV\n1,5\n")
	r.Write(t, "run1.mod", "$DATA data/nm_data.csv\n")
	r.Write(t, "run1.lst", "OFV 104\n")
	now := time.Now()
	qc := &traceLog{root: r.Root, ts: 10_000_000}
	qc.add(400, 1, "exec", "q", r.Root, "sh qc.sh")
	qc.read(400, 1, "qc.sh", "qc\n")
	qc.write(400, 1, "data/nm_data.csv", "ID,DV\n1,5\n")
	writeLog(t, filepath.Join(dir, "shell-400.tsv"), qc.lines, now.Add(-2*time.Minute))
	run := &traceLog{root: r.Root, ts: 20_000_000}
	run.add(500, 1, "exec", "q", r.Root, "/bin/sh /usr/local/bin/nmfe75 run1.mod run1.lst")
	run.add(501, 500, "spawn", "q", "/usr/bin/sed", "argv=sed -n s/x/y/p run1.mod")
	run.read(501, 500, "run1.mod", "$DATA data/nm_data.csv\n")
	run.add(503, 502, "spawn", "q", "/usr/bin/cat", "argv=cat run1.mod data/nm_data.csv")
	run.add(503, 502, "exec", "q", r.Root, "cat run1.mod data/nm_data.csv")
	run.read(503, 502, "data/nm_data.csv", "ID,DV\n1,5\n")
	run.write(500, 1, "run1.lst", "OFV 104\n")
	writeLog(t, filepath.Join(dir, "shell-500.tsv"), run.lines, now.Add(-time.Minute))

	a := checkInJSON(t, "run1.lst")
	if len(a.New) != 2 || a.New[0].Command != "sh qc.sh" || !strings.HasSuffix(a.New[1].Command, "nmfe75 run1.mod run1.lst") {
		t.Fatalf("new: %+v", a.New)
	}
	var data *stepFile
	for i, in := range a.New[1].Inputs {
		if in.Path == "data/nm_data.csv" {
			data = &a.New[1].Inputs[i]
		}
	}
	if data == nil || data.From != a.New[0].ID {
		t.Fatalf("the run's dataset, from the data step: %+v", a.New[1].Inputs)
	}

	// the same lines in a log of no one process: the cat is a step of its own, the run reads only run1.mod
	writeLog(t, filepath.Join(dir, "shell-500.tsv"), nil, now.Add(-3*time.Hour))
	writeLog(t, filepath.Join(dir, "all.tsv"), run.lines, now.Add(-time.Minute))
	a = checkInJSON(t, "run1.lst")
	if len(a.New) != 1 || len(a.New[0].Inputs) != 1 || a.New[0].Inputs[0].Path != "run1.mod" {
		t.Fatalf("in a shared log: %+v", a.New)
	}
}
