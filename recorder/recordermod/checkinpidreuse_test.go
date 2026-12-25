package recordermod

import (
	"strings"
	"testing"
)

// A pid NONMEM's compiler had earlier is used again, later, by a person's own build: its output is the build's
// result (being under the tool must not outlive the process that was).
func TestCheckInAPidUsedAgainIsNoLongerUnderTheTool(t *testing.T) {
	l := &traceLog{root: "/p"}
	l.add(300, 1, "exec", "q", "/p", "sh -c 'nmfe75 run1.mod run1.lst'")
	l.add(301, 300, "exec", "q", "/p", "/bin/sh /opt/nm/util/nmfe75 run1.mod run1.lst")
	l.add(302, 301, "exec", "q", "/p", "gfortran -c FSUBS.f90 -o model.o")
	l.write(302, 301, "model.o", "obj\n")
	l.add(304, 301, "exec", "q", "/p", "./nmexec")
	l.write(304, 301, "run1.lst", "OFV\n")
	// later: the person builds; the compiler gets pid 302 again
	l.add(900, 1, "exec", "q", "/p", "sh -c './build.sh'")
	l.add(901, 900, "exec", "q", "/p", "/bin/sh ./build.sh")
	l.add(302, 901, "exec", "q", "/p", "gcc -O2 -o app app.c")
	l.write(302, 901, "app", "elf\n")
	steps := parseTrace(strings.NewReader("#ktontrace v3\thash=/p\n"+strings.Join(l.lines, "\n")+"\n"), "/p", logInfo{})
	var found bool
	for _, s := range steps {
		if _, ok := s.wrote("app"); ok {
			found = true
		}
		if _, ok := s.wrote("model.o"); ok {
			t.Errorf("model.o (NONMEM's) is a step's output")
		}
	}
	if !found {
		t.Errorf("app, built by the person with a pid NONMEM's compiler had before, is no step's output (%d steps)", len(steps))
	}
}
