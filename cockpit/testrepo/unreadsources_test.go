package testrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// Under ReadPast, a source that cannot be read is gone past and named once, with code source.unreadable and
// why; the readable ones are read. It is not fetched again in the same read, so every read of one answer
// sees the same sources, even when the source became readable in between. Without ReadPast it still fails the
// read (SPEC §9.8).
func TestInputs_ReadPastNamesASourceOnceAndFetchesItOnce(t *testing.T) {
	alice, bob := New(t), New(t)
	bc := bob.Config(t)
	withSource(t, bc, "alice", alice.Root)
	gone := filepath.Join(t.TempDir(), "no-such-repo")
	withSource(t, bc, "typo", gone)

	if _, err := binaries.Inputs(context.Background(), bc); err == nil || !strings.Contains(err.Error(), "no registry") {
		t.Fatalf("without ReadPast, a source with no registry must still fail the read: %v", err)
	}

	ctx, unread := binaries.ReadPast(context.Background())
	inputs, err := binaries.Inputs(ctx, bc)
	if err != nil {
		t.Fatalf("under ReadPast, one unreadable source failed the read: %v", err)
	}
	names := func(ins []binaries.Input) (out []string) {
		for _, in := range ins {
			out = append(out, in.Name)
		}
		return out
	}
	if got := strings.Join(names(inputs), ","); got != binaries.Own+",alice" {
		t.Fatalf("inputs %s, want the own registry and alice", got)
	}
	u := unread()
	if len(u) != 1 || u[0].Name != "typo" || u[0].Code != binaries.SourceUnreadable || !strings.Contains(u[0].Reason, "no registry") {
		t.Fatalf("unread %+v, want typo once, source.unreadable, saying it holds no registry", u)
	}

	// Readable now; this read already went past it and does not read it again.
	for _, d := range []string{"plankton", "nekton"} {
		if err := os.MkdirAll(filepath.Join(gone, ".kton", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	inputs, err = binaries.Inputs(ctx, bc)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(inputs), ","); got != binaries.Own+",alice" {
		t.Fatalf("the same read read the source it went past: inputs %s", got)
	}
	if _, err := binaries.OpenUnion(ctx, bc); err != nil {
		t.Fatalf("the union under ReadPast: %v", err)
	}
	if u := unread(); len(u) != 1 {
		t.Fatalf("the source is named %d times, want once: %+v", len(u), u)
	}
}
