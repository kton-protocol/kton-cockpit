package recordermod

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// namingBackend knows one step by its own name.
type namingBackend struct {
	fakeBackend
	fails error
}

func (b namingBackend) Record(ctx context.Context, root, id string) (string, error) {
	if b.fails != nil {
		return "", b.fails
	}
	return b.fakeBackend.Record(ctx, root, id)
}

// A backend's name of a step (improve's ST-n) is no file here: restore asks the backend, as select, base-on and
// checkout do, and does not take it for a missing file.
func TestRestoreTakesTheBackendsNameOfAStep(t *testing.T) {
	r, eda, _, run2 := restoreRepo(t)
	data := filepath.Join(r.Root, "data/derived/pk_obs.csv")
	os.Remove(data)
	b := namingBackend{fakeBackend: fakeBackend{alias: "ST-7", local: run2, step: "ST-7"}}
	SetResolver(b)
	defer SetResolver(nil)

	if a := restoreJSON(t, "ST-7"); a.Step != run2 || len(a.Bring) != 1 || a.Bring[0].From != eda {
		t.Errorf("restore ST-7 --json: %+v, want run2's input from EDA", a)
	}
	capture(t, func() error { return cmdRestore(context.Background(), []string{"ST-7"}) })
	if got, _ := os.ReadFile(data); string(got) != "id,dv\n1,5\n" {
		t.Errorf("restore ST-7 brought %q", got)
	}

	// a name neither a step here read nor the backend knows offers nothing, as before
	if a := restoreJSON(t, "ST-8"); a.Step != "" || len(a.Bring) != 0 {
		t.Errorf("restore ST-8: %+v, want nothing offered", a)
	}

	// a missing file a step here read is that file: the backend is not asked for it by name
	capture(t, func() error { return cmdCheckout(context.Background(), []string{run2}) })
	os.Remove(data)
	b.fails = errors.New("the server does not answer")
	SetResolver(b)
	if a := restoreJSON(t, "data/derived/pk_obs.csv"); a.Step != eda || len(a.Bring) == 0 {
		t.Errorf("restore of a missing file: %+v, want EDA's output", a)
	}

	// a lookup that failed is said, not taken for "nothing to restore"
	err := cmdRestore(context.Background(), []string{"ST-7"})
	if err == nil || !strings.Contains(err.Error(), "the server does not answer") {
		t.Errorf("restore ST-7 with the backend away: %v", err)
	}
}
