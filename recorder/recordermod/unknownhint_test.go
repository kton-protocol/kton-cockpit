package recordermod

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// hintBackend stands for improve: it knows local for the id known, and says what to do for another one of its kind.
type hintBackend struct {
	known, local string
	err          error
}

func (b hintBackend) Record(_ context.Context, _, id string) (string, error) {
	if id == b.known {
		return b.local, nil
	}
	return "", b.err
}
func (hintBackend) Step(context.Context, string, string) (string, string, error) { return "", "", nil }
func (hintBackend) UnknownHint(_ context.Context, _, id string) string {
	if strings.HasPrefix(id, "sha256:") || strings.HasPrefix(id, "ST-") {
		return "bring the folder up to date"
	}
	return ""
}

// spoken runs a command as the command line does and gives what it prints for a refusal: its reason, not what stands
// around it. A plain error is its text.
func spoken(t *testing.T, name string, args ...string) (said, code string) {
	t.Helper()
	for _, c := range commands {
		if c.Name != name {
			continue
		}
		err := c.Run(context.Background(), args)
		var r *cockpit.Refusal
		switch {
		case err == nil:
			t.Fatalf("%s %v: no error", name, args)
		case errors.As(err, &r):
			return r.Reason, r.Code
		}
		return err.Error(), ""
	}
	t.Fatalf("no command %s", name)
	return "", ""
}

// An id nothing here knows is refused as before, and the backend's word on what to do stands behind it: in check-out,
// restore, select and note. It says nothing when the id is not one of its kind, when it could not look it up, or when
// it knows the record and reading that failed.
func TestAnUnknownIDSaysWhatToDo(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	t.Cleanup(func() { SetResolver(nil) })
	id, known := pubID("ab"), pubID("cd")
	SetResolver(hintBackend{known: known, local: pubID("ef")})
	for name, args := range map[string][]string{"checkout": {id}, "restore": {id}, "select": {id}, "note": {id, "text"}} {
		said, code := spoken(t, name, args...)
		if !strings.Contains(said, "no foton "+id) || !strings.HasSuffix(said, "; bring the folder up to date") || code != "foton.unknown" {
			t.Errorf("%s: %s (%s)", name, said, code)
		}
	}
	if said, _ := spoken(t, "checkout", "ST-9"); !strings.HasSuffix(said, "; bring the folder up to date") {
		t.Errorf("a step's name: %s", said)
	}
	silent := func(what, id string) {
		t.Helper()
		if said, _ := spoken(t, "checkout", id); strings.Contains(said, "up to date") || strings.HasSuffix(said, "; ") {
			t.Errorf("%s: %s", what, said)
		}
	}
	silent("not one of its kind", "nonsense")
	silent("known, but not readable", known)
	SetResolver(hintBackend{err: errors.New("no records")})
	silent("not looked up", id)
	if said, _ := spoken(t, "checkout", id); !strings.Contains(said, "looking it up in the backend failed: no records") {
		t.Errorf("that the look-up failed is not said: %s", said)
	}
	SetResolver(nil)
	silent("git", id)
}

// What stands around a refusal is in what the command line prints; the refusal keeps its code and fields, and one
// with nothing around it is passed on as it is.
func TestTheWordsAroundARefusalAreSaid(t *testing.T) {
	ref := &cockpit.Refusal{Code: "claim.template", Reason: "no such template", Stored: []string{"x"}}
	var got *cockpit.Refusal
	err := wholeRefusal(broughtBefore(fmt.Errorf("the note was not signed: %w", ref), []*plan{{root: &cockpit.Foton{ID: pubID("ab")}}}))
	if !errors.As(err, &got) || got.Code != ref.Code || len(got.Stored) != 1 ||
		!strings.HasPrefix(got.Reason, "the note was not signed: no such template\n(brought before it") {
		t.Errorf("%+v", got)
	}
	if ref.Reason != "no such template" {
		t.Error("the refusal itself was changed")
	}
	plain := errors.New("disk full")
	if wholeRefusal(ref) != error(ref) || wholeRefusal(plain) != plain || wholeRefusal(nil) != nil {
		t.Error("an error with nothing around it is not passed on as it is")
	}
}
