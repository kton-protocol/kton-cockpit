package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The recorded command is what the person typed, never a path of the machine: a script the kernel started
// through its #! line is logged as <interpreter> <the script's path>; it is named as PATH finds it (nmfe75, as
// improve's nmfe75 shim names it), from where it ran when it is in the checkout, else by its name. A command
// line whose interpreter the person typed stays.
func TestTheRecordedCommandIsWhatThePersonTyped(t *testing.T) {
	root := t.TempDir()
	tools := t.TempDir()
	nmfe := filepath.Join(tools, "nonmem", "nmfe75")
	for _, p := range []string{nmfe, filepath.Join(root, "fit.sh"), filepath.Join(root, "bin", "fit.sh"), filepath.Join(root, "tools", "runit.sh")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Dir(nmfe)+":"+filepath.Join(root, "tools")+":/usr/bin:/bin")
	sub := filepath.Join(root, "sub")
	roots := []string{root}
	for _, c := range []struct{ cmdline, cwd, want string }{
		{"/bin/sh " + nmfe + " run1.mod run1.lst", root, "nmfe75 run1.mod run1.lst"}, // the gate's stand-in
		{"/bin/sh ./fit.sh a", root, "./fit.sh a"},
		{"/bin/sh " + root + "/tools/runit.sh", sub, "runit.sh"}, // the project's own tool, on PATH
		{"/bin/sh " + root + "/fit.sh a", root, "./fit.sh a"},
		{"/bin/bash -e " + root + "/bin/fit.sh", root, "bin/fit.sh"},
		{"/bin/bash " + root + "/bin/fit.sh", sub, "../bin/fit.sh"},
		{"/bin/sh /opt/elsewhere/tool.sh 'run 1.mod'", root, "tool.sh 'run 1.mod'"},
		{"/usr/bin/env python3 /opt/elsewhere/run.py x", root, "run.py x"},
		{"sh fit.sh", root, "sh fit.sh"},
		{"Rscript qc.R", root, "Rscript qc.R"},
		{"/usr/bin/Rscript qc.R", root, "/usr/bin/Rscript qc.R"},
		{"sh -c 'nmfe75 run1.mod run1.lst'", root, "nmfe75 run1.mod run1.lst"},
		{"/bin/sh -c 'KTON_AGENT=a ./fit.sh'", root, "./fit.sh"},
	} {
		if got, _ := command(c.cmdline, "", c.cwd, roots); got != c.want {
			t.Errorf("command(%q) = %q, want %q", c.cmdline, got, c.want)
		}
	}
	// through the trace, as check-in reads it
	l := &traceLog{root: root}
	l.add(301, 1, "exec", "q", root, "/bin/sh "+nmfe+" run1.mod run1.lst")
	l.write(301, 1, "run1.lst", "OFV\n")
	l.save(t)
	steps, err := readTrace(root)
	if err != nil || len(steps) != 1 || steps[0].Command != "nmfe75 run1.mod run1.lst" {
		t.Fatalf("steps %+v, %v", steps, err)
	}
}

// B.12: a record this checkout cannot read, but that a fetched remote branch holds in its registry: the
// refusal names the branch and the command that makes it readable here, and runs nothing.
func TestCheckoutNamesTheBranchThatHoldsTheRecord(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "--allow-empty", "-m", "the project")
	before := r.HeadSHA(t)
	r.Write(t, "out.txt", "out\n")
	id := author(t, r, nil, []string{"out.txt"}, "sh make.sh")
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "published")
	origin := filepath.Join(t.TempDir(), "origin.git")
	r.Git(t, "init", "-q", "--bare", origin)
	r.Git(t, "remote", "add", "colleague", origin)
	r.Git(t, "push", "-q", "colleague", "HEAD:refs/heads/team/main")
	r.Git(t, "fetch", "-q", "colleague")
	r.Git(t, "checkout", "-q", "-b", "user-b", before)
	cfgBefore, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "cockpit.config.json"))

	err := cmdCheckout(context.Background(), []string{id})
	if err == nil {
		t.Fatal("a record no registry here holds was checked out")
	}
	want := "it is on branch team/main of colleague: run `cockpit federation add team-main " + origin + " --branch team/main`"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("refusal %q, want it to name %q", err, want)
	}
	if cfg, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "cockpit.config.json")); string(cfg) != string(cfgBefore) {
		t.Error("the refusal changed the configuration")
	}
	// a record no branch holds: the refusal as before
	other := "sha256:" + strings.Repeat("ab", 32)
	if err := cmdCheckout(context.Background(), []string{other}); err == nil || strings.Contains(err.Error(), "federation add") {
		t.Fatalf("a record nowhere: %v", err)
	}
	if _, err := cockpit.New(cockpit.Start{}).Foton(context.Background(), id); err == nil {
		t.Fatal("the test expects the record not to be readable on user-b's branch")
	}
}

// kton-review #785: the kernel logs a script it started through its #! line as <interpreter> <the script's
// path>, but a person can type the same: "/usr/bin/python3 /p/x.py a". Only a script that begins with "#!" is
// rewritten; one without stays as typed; one that cannot be read is rewritten as before.
func TestTheTypedInterpreterOfAScriptWithoutShebangStays(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	withLine := write("run.py", "#!/usr/bin/python3\nprint(1)\n", 0o755)
	without := write("x.py", "print(1)\n", 0o644)
	empty := write("empty.sh", "", 0o644)
	locked := write("locked.py", "print(1)\n", 0o000)
	roots := []string{root}
	cases := []struct{ cmdline, want string }{
		{"/usr/bin/python3 " + withLine + " a", "./run.py a"},
		{"/usr/bin/python3 " + without + " a", "/usr/bin/python3 " + without + " a"},
		{"/usr/bin/python3 ./x.py a", "/usr/bin/python3 ./x.py a"},
		{"/usr/bin/env python3 " + without, "/usr/bin/env python3 " + without},
		{"/bin/sh " + empty, "/bin/sh " + empty},
		{"/usr/bin/python3 " + filepath.Join(root, "gone.py") + " a", "./gone.py a"}, // cannot be read: as before
	}
	if _, err := os.ReadFile(locked); err != nil { // not as root: a file this user cannot read
		cases = append(cases, struct{ cmdline, want string }{"/usr/bin/python3 " + locked, "./locked.py"})
	}
	for _, c := range cases {
		if got, _ := command(c.cmdline, "", root, roots); got != c.want {
			t.Errorf("command(%q) = %q, want %q", c.cmdline, got, c.want)
		}
	}
}
