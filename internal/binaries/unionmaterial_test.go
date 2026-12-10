package binaries_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

func withDirSource(t *testing.T, r *testrepo.Repo, name, path string) {
	t.Helper()
	raw := r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": name, "kind": "dir", "path": path})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = append(raw.Federation.Sources, spec)
	r.WriteConfig(t, raw)
}

// A foton's material read over a union that cannot be read is an error, never an empty answer: an empty
// answer reads as "this record carries no locators", and verify would then find none. Read past an
// unreadable source (ReadPast), the source is left out and named, and the rest answers.
// Mutation check: returning nil on an Inputs error (the old swallow) answers no material, no error.
func TestMaterialForFoton_AnUnreadableUnionIsAnErrorNotNoMaterial(t *testing.T) {
	r := testrepo.New(t)
	withDirSource(t, r, "gone", filepath.Join(t.TempDir(), "not-there"))
	cfg := r.Config(t)
	id := "sha256:" + strings.Repeat("a", 64)

	m, err := binaries.New(cfg).MaterialForFoton(context.Background(), id)
	if err == nil {
		t.Fatalf("a union with a source gone answered material %v and no error", m)
	}
	if !strings.Contains(err.Error(), "gone") {
		t.Errorf("the error does not name the source: %v", err)
	}

	ctx, unread := binaries.ReadPast(context.Background())
	if _, err := binaries.New(cfg).MaterialForFoton(ctx, id); err != nil {
		t.Fatalf("read past the source: %v", err)
	}
	if u := unread(); len(u) != 1 || u[0].Name != "gone" {
		t.Errorf("unread: %+v, want the source gone", u)
	}
}
