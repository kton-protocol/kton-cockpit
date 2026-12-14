package sessionmod

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// kton-review #613: open never ends a session a person has in a terminal, one a panel holds, or one with no
// conversation id; and it answers the command line that resumes the conversation, not one that starts it.
func TestOpenRefusesAttachedHeldAndNoID(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	h.watched = func(string) int { return 1 }
	if _, err := h.Open("a"); err == nil || !strings.Contains(err.Error(), "session.attached") {
		t.Fatalf("attached: %v", err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("open ended a session a person is attached to")
	}
	h.watched = func(string) int { return 0 }
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: os.Getpid(), Since: now()})
	if _, err := h.Open("a"); err == nil || !strings.Contains(err.Error(), "session.held") {
		t.Fatalf("panel: %v", err)
	}
	h.Adopt("b", t.TempDir(), "")
	if _, err := h.Open("b"); err == nil || !strings.Contains(err.Error(), "session.noid") {
		t.Fatalf("no id: %v", err)
	}
}

type resumeFake struct{ fake }

func (f resumeFake) Command(s Session, resume bool) []string {
	c := f.fake.Command(s, resume)
	if resume {
		return append(c, "RESUME")
	}
	return c
}

func TestOpenAnswersTheResumingCommand(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	h.Adapter = resumeFake{h.Adapter.(fake)}
	o, err := h.Open("a")
	if err != nil || !slices.Contains(o.Args, "RESUME") {
		t.Fatalf("open = %+v, %v; want the command that resumes", o, err)
	}
}
