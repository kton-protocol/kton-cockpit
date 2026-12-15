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

// fakeBackend stands for a steps store: the publisher's foton is here under another record, made from an
// improve step in a tree.
type fakeBackend struct{ alias, local, step, tree string }

func (b fakeBackend) Record(_ context.Context, root, id string) (string, error) {
	if id == b.alias {
		return b.local, nil
	}
	return "", nil
}

func (b fakeBackend) Step(_ context.Context, root, id string) (string, string, error) {
	if id == b.local {
		return b.step, b.tree, nil
	}
	return "", "", nil
}

// The person who checks out names the publisher's foton; the backend knows the record it is here as, and
// the manifest names the backend's step and tree, and the command as the call.
func TestACheckOutByThePublishersIDUsesTheRecordItIsHereAs(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "in\n")
	ctx := context.Background()
	local := author(t, r, nil, []string{"data/in.csv"}, "Rscript qc.R")
	publisher := "sha256:" + strings.Repeat("ab", 32)
	SetResolver(fakeBackend{alias: publisher, local: local, step: "ST-1", tree: "pk-qc"})
	defer SetResolver(nil)
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := checkout(ctx, c, publisher, &opts{}); err != nil {
		t.Fatalf("checkout by the publisher's id: %v", err)
	}
	es, err := readManifest(r.Root)
	if err != nil || len(es) != 1 {
		t.Fatalf("manifest %+v, %v", es, err)
	}
	e := es[0]
	if e.Version != local || e.Step != "ST-1" || e.Tree != "pk-qc" || e.Call != "Rscript qc.R" || len(e.By) != 1 || e.By[0] != local {
		t.Fatalf("manifest line %+v", e)
	}
	// Putting it back by the publisher's id finds it too.
	if err := remove(ctx, c, []string{publisher}); err != nil {
		t.Fatalf("remove by the publisher's id: %v", err)
	}
	// data/in.csv was here with these bytes before the check-out, so it stays; the manifest forgets it
	if es, _ := readManifest(r.Root); len(es) != 0 {
		t.Errorf("the manifest still lists %+v after --remove", es)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "data/in.csv")); err != nil {
		t.Error("data/in.csv, here before the check-out, went with --remove")
	}
}

// In git there is no resolver: the step is the foton, and there is no tree.
func TestWithoutAResolverTheStepIsTheFoton(t *testing.T) {
	SetResolver(nil)
	if s, tr := stepOf(context.Background(), t.TempDir(), "sha256:aa"); s != "sha256:aa" || tr != "" {
		t.Fatalf("stepOf = %q, %q", s, tr)
	}
}
