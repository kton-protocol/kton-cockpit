package cli

import (
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// `publish --corpus ""` is refused (exit 2) naming the entry, before anything is recorded or committed;
// a whole id is taken (SPEC §7.1).
func TestShellPublish_RefusesACorpusEntryThatIsNoWholeID(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "data/in.csv", "a\n1\n")
	r.Write(t, "work/out.csv", "a\n2\n")
	head := r.HeadSHA(t)
	out, code := r.Cockpit(t, "publish", "--in", "data/in.csv", "--out", "work/out.csv", "--corpus", "", "--", "iq", "check")
	if code != 2 || !strings.Contains(out, `corpus entry 1 = ""`) {
		t.Fatalf("--corpus \"\": want refused naming the entry (exit 2), exit %d:\n%s", code, out)
	}
	if got := r.HeadSHA(t); got != head {
		t.Errorf("a refused publish committed: HEAD %s, was %s", got, head)
	}
	whole := "sha256:" + strings.Repeat("ab", 32)
	if out, code := r.Cockpit(t, "publish", "--in", "data/in.csv", "--out", "work/out.csv", "--corpus", whole, "--", "iq", "check"); code != 0 {
		t.Errorf("--corpus with a whole id: exit %d:\n%s", code, out)
	}
}
