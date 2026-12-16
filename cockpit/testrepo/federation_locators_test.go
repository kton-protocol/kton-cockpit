package testrepo

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// Asking about a record a federation source holds asks for its locators too, and those are read
// from the same union. They were read from the own registry only, so `ask reproductions` over a
// peer's result failed with "no foton … in this registry" for every federated record.
func TestFederation_LocatorsOfAFederatedRecord(t *testing.T) {
	theirs := New(t)
	theirs.Write(t, "data/in.csv", "id,value\n1,42\n")
	theirs.Write(t, "data/out.csv", "id,result\n1,84\n")
	tc := theirs.Config(t)
	a, err := binaries.New(tc).Author(context.Background(), binaries.AuthorInput{Inputs: []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"}, Cmd: "double data/in.csv > data/out.csv", SignKey: tc.PlanktonKey,
		Located: []string{"data/in.csv=https://example.test/theirs/data/in.csv"}})
	if err != nil {
		t.Fatal(err)
	}

	oc := New(t).Config(t)
	run := binaries.New(oc)
	// The negative control: not a source, not found.
	if _, err := verify.Locators(context.Background(), run, oc, a.ID); err == nil {
		t.Fatal("a record no source holds was found")
	}
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": tc.RepoRoot})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	oc.Raw.Federation.Sources = []source.Spec{spec}
	// Theirs are signed by a key of theirs, so only once ours trusts it are they passed on.
	if locs, err := verify.Locators(context.Background(), run, oc, a.ID); err != nil || len(locs) != 0 {
		t.Fatalf("locators signed by a key no tier names: %v %+v", err, locs)
	}
	theirPub, err := os.ReadFile(filepath.Join(tc.RepoRoot, ".kton", "keys", "self", SessionID+".pub"))
	if err != nil {
		t.Fatal(err)
	}
	TrustPub(t, oc, "peer", "theirs", string(theirPub))
	locs, err := verify.Locators(context.Background(), run, oc, a.ID)
	if err != nil || len(locs) != 1 || locs[0].Path != "data/in.csv" || locs[0].Tier != "peer" ||
		len(locs[0].URI) != 1 || locs[0].URI[0] != "https://example.test/theirs/data/in.csv" {
		t.Fatalf("the locators of a federated record, signed by a trusted peer: %v %+v", err, locs)
	}
}

// A relative locator is read with the root of the store its statement was read in: the own repository's root, a
// source's directory, both when both hold the same statement. Fetchable resolves it under each, as a file: URL;
// the uri the key signed is passed on as it was. A source whose layout has no root leaves it unresolved.
func TestFederation_ARelativeLocatorResolvesUnderTheRootOfItsStore(t *testing.T) {
	theirs := New(t)
	theirs.Write(t, "data/in.csv", "id,value\n1,42\n")
	tc := theirs.Config(t)
	a, err := binaries.New(tc).Author(context.Background(), binaries.AuthorInput{Inputs: []string{"data/in.csv"},
		Cmd: "read data/in.csv", SignKey: tc.PlanktonKey,
		Located: []string{"data/in.csv=./data/in.csv", "data/in.csv=https://example.test/theirs/data/in.csv"}})
	if err != nil {
		t.Fatal(err)
	}
	own, err := verify.Locators(context.Background(), binaries.New(tc), tc, a.ID)
	if err != nil || len(own) != 1 || !slices.Equal(own[0].Roots, []string{tc.RepoRoot}) {
		t.Fatalf("the own registry's statement: %v %+v", err, own)
	}
	want := []string{backend.FileURL(filepath.Join(tc.RepoRoot, "data", "in.csv")), "https://example.test/theirs/data/in.csv"}
	if got := own[0].Fetchable(); !slices.Equal(got, want) {
		t.Errorf("Fetchable in the own repository: %v, want %v", got, want)
	}

	oc := New(t).Config(t)
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": tc.RepoRoot})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	oc.Raw.Federation.Sources = []source.Spec{spec}
	theirPub, err := os.ReadFile(filepath.Join(tc.RepoRoot, ".kton", "keys", "self", SessionID+".pub"))
	if err != nil {
		t.Fatal(err)
	}
	TrustPub(t, oc, "peer", "theirs", string(theirPub))
	locs, err := verify.Locators(context.Background(), binaries.New(oc), oc, a.ID)
	if err != nil || len(locs) != 1 || !slices.Equal(locs[0].URI, []string{"./data/in.csv", "https://example.test/theirs/data/in.csv"}) ||
		!slices.Equal(locs[0].Roots, []string{tc.RepoRoot}) {
		t.Fatalf("a source's statement: %v %+v", err, locs)
	}
	if got := locs[0].Fetchable(); !slices.Equal(got, want) {
		t.Errorf("Fetchable from a source: %v, want %v", got, want)
	}

	// The same statement in the own registry too: two places, one statement.
	ownDir := filepath.Join(oc.RepoRoot, ".kton", "plankton")
	if err := os.RemoveAll(ownDir); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(ownDir, os.DirFS(filepath.Join(tc.RepoRoot, ".kton", "plankton"))); err != nil {
		t.Fatal(err)
	}
	locs, err = verify.Locators(context.Background(), binaries.New(oc), oc, a.ID)
	if err != nil || len(locs) != 1 || !slices.Equal(locs[0].Roots, []string{oc.RepoRoot, tc.RepoRoot}) {
		t.Fatalf("one statement in two stores: %v %+v", err, locs)
	}
	if got := locs[0].Fetchable(); len(got) != 3 || got[0] != backend.FileURL(filepath.Join(oc.RepoRoot, "data", "in.csv")) || got[1] != want[0] {
		t.Errorf("Fetchable from two stores: %v", got)
	}

	// No root: the relative uri is kept as it is, and only the absolute one is fetchable.
	if got := (verify.Locator{URI: []string{"./data/in.csv", "https://example.test/x"}}).Fetchable(); !slices.Equal(got, []string{"./data/in.csv", "https://example.test/x"}) {
		t.Errorf("Fetchable with no root: %v", got)
	}
	for dir, want := range map[string]string{
		filepath.Join("/srv", "store", ".kton", "plankton"):               filepath.Join("/srv", "store"),
		filepath.Join("/srv", "clone", "federation", ".kton", "plankton"): filepath.Join("/srv", "clone", "federation"),
		filepath.Join("/srv", "clone", "plankton-data"):                   "",
		filepath.Join("/srv", "clone", "plankton"):                        "",
	} {
		if got := binaries.StoreRoot(dir); got != want {
			t.Errorf("StoreRoot(%s) = %q, want %q", dir, got, want)
		}
	}
}
