package recordermod

import (
	"strings"
	"testing"
)

// A person's own build run through a script (not itself a compiler) keeps its program as the step's result;
// only what a compiler or linker writes under NONMEM's nmfe (which builds its own program) is the tool's work.
func TestCheckInKeepsTheProgramOfAScriptedBuild(t *testing.T) {
	for _, c := range []struct {
		cmd, script, child, out string
		kept                    bool
	}{
		{"sh -c './run.sh'", "/bin/sh ./run.sh", "./nmexec", "app", true},
		{"sh -c './build.sh'", "/bin/sh ./build.sh", "gcc -O2 -o app app.c", "app", true},
		{"sh -c './configure && make'", "/bin/sh ./configure", "make", "bin/tool", true},
		{"sh -c 'R CMD INSTALL --build mypkg'", "/bin/sh R CMD INSTALL", "gcc -shared -o mypkg/src/mypkg.so mypkg/src/a.o", "mypkg/src/mypkg.so", true},
		{"gcc -o prog prog.c", "collect2 -o prog", "ld -o prog", "prog", true},
		// NONMEM run by a person's script: the compiler's output under nmfe is the tool's work
		{"sh -c './fit.sh'", "/bin/sh /opt/nm/run/nmfe75 run1.mod run1.lst", "gfortran -c FSUBS.f90 -o model.o", "model.o", false},
		// a file argument named nmfe… does not make a build the tool's work
		{"sh -c './build.sh nmfe-notes.txt'", "/bin/sh ./build.sh nmfe-notes.txt", "gcc -o app app.c", "app", true},
	} {
		l := &traceLog{root: "/p"}
		l.add(100, 1, "exec", "q", "/p", c.cmd)
		l.add(101, 100, "exec", "q", "/p", c.script)
		l.add(102, 101, "exec", "q", "/p", c.child)
		l.write(102, 101, c.out, "elf\n")
		if !c.kept {
			l.write(101, 100, "run1.lst", "ofv\n")
		}
		steps := parseTrace(strings.NewReader("#ktontrace v3\thash=/p\n"+strings.Join(l.lines, "\n")+"\n"), "/p", logInfo{})
		if len(steps) != 1 {
			t.Errorf("%s: %d steps", c.cmd, len(steps))
			continue
		}
		if _, ok := steps[0].wrote(c.out); ok != c.kept {
			t.Errorf("%s: %s written by %q under %q: kept=%v, want %v", c.cmd, c.out, c.child, c.script, ok, c.kept)
		}
	}
}

func TestSelfBuilding(t *testing.T) {
	for cmd, want := range map[string]bool{
		"nmfe75 run1.mod run1.lst":              true,
		"/opt/nm/run/nmfe76 run1.mod run1.lst":  true,
		"/bin/sh /opt/nm/run/nmfe75 run1.mod x": true,
		"bash -c 'nmfe75 run1.mod run1.lst'":    true,
		"sh -c './build.sh'":                    false,
		"gcc -o nmfe75 nmfe.c":                  false,
		"cat nmfe75.log":                        false,
		"sh -c 'cp nmfe75 /tmp/x'":              false,
		"":                                      false,
	} {
		if got := selfBuilding(cmd); got != want {
			t.Errorf("selfBuilding(%q) = %v, want %v", cmd, got, want)
		}
	}
}
