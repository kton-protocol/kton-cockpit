package recordermod

import (
	"context"
	"errors"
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

// An id nothing here knows is refused as before, and the backend's word on what to do stands behind it: in check-out,
// restore, select and note. It says nothing when the id is not one of its kind, when it could not look it up, or when
// it knows the record and reading that failed.
func TestAnUnknownIDSaysWhatToDo(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	t.Cleanup(func() { SetResolver(nil) })
	id, known := pubID("ab"), pubID("cd")
	SetResolver(hintBackend{known: known, local: pubID("ef")})
	for name, cmd := range map[string]func(context.Context, []string) error{
		"checkout": cmdCheckout, "restore": cmdRestore, "select": cmdSelect,
		"note": func(ctx context.Context, a []string) error { return cmdNote(ctx, append(a, "text")) },
	} {
		err := cmd(ctx, []string{id})
		var ref *cockpit.Refusal
		if err == nil || !strings.Contains(err.Error(), "no foton "+id) || !strings.HasSuffix(err.Error(), "; bring the folder up to date") {
			t.Errorf("%s: %v", name, err)
		} else if !errors.As(err, &ref) || ref.Code != "foton.unknown" {
			t.Errorf("%s: the refusal lost its code: %v", name, err)
		}
	}
	if err := cmdCheckout(ctx, []string{"ST-9"}); err == nil || !strings.HasSuffix(err.Error(), "; bring the folder up to date") {
		t.Errorf("a step's name: %v", err)
	}
	silent := func(what, id string) {
		t.Helper()
		if err := cmdCheckout(ctx, []string{id}); err == nil || strings.Contains(err.Error(), "up to date") || strings.HasSuffix(err.Error(), "; ") {
			t.Errorf("%s: %v", what, err)
		}
	}
	silent("not one of its kind", "nonsense")
	silent("known, but not readable", known)
	SetResolver(hintBackend{err: errors.New("no records")})
	silent("not looked up", id)
	SetResolver(nil)
	silent("git", id)
}
