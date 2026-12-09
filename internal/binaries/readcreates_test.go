package binaries_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// The reads of the own registries read one that is not there yet (git keeps no empty folder, so a clone
// that never stored a record has none) as empty, and do not make it: the kernels' Open would, writing
// its objects/.format. Only a write creates the store.
func TestReads_AnOwnRegistryNotThereIsEmptyAndNotMade(t *testing.T) {
	t.Run("no folder", func(t *testing.T) { readsMakeNoStore(t, false) })
	// A folder without objects/ (a stray file in it, a copy made without git) is no store either, and a
	// read does not make it one (kton-review F1 on #563).
	t.Run("a folder without objects", func(t *testing.T) { readsMakeNoStore(t, true) })
}

func readsMakeNoStore(t *testing.T, folder bool) {
	r := testrepo.New(t)
	cfg := r.Config(t)
	reset := func() {
		for _, d := range []string{cfg.PlanktonDir, cfg.NektonDir} {
			if err := os.RemoveAll(d); err != nil {
				t.Fatal(err)
			}
			if folder {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(d, "stray"), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	reset()
	ctx := context.Background()
	id := "sha256:00"
	reads := map[string]func() error{
		"union": func() error { _, err := binaries.OpenUnion(ctx, cfg); return err },
		"material of a foton": func() error {
			m, err := binaries.New(cfg).MaterialForFoton(ctx, id)
			if err == nil && len(m) != 0 {
				t.Errorf("material of a foton from no registry: %v", m)
			}
			return err
		},
		"material of a claim": func() error {
			m, err := binaries.New(cfg).MaterialForClaim(ctx, id)
			if err == nil && len(m) != 0 {
				t.Errorf("material of a claim from no registry: %v", m)
			}
			return err
		},
		"own hits": func() error {
			h, err := binaries.New(cfg).OwnHits("an action", cfg.PlanktonKey)
			if err == nil && len(h) != 0 {
				t.Errorf("hits from no registry: %v", h)
			}
			return err
		},
		"own scope": func() error {
			s, err := binaries.New(cfg).OwnScope(ctx, "a scope", cfg.NektonKey)
			if err == nil && s != "" {
				t.Errorf("a scope from no registry: %s", s)
			}
			return err
		},
	}
	for name, read := range reads {
		if err := read(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for _, d := range []string{cfg.PlanktonDir, cfg.NektonDir} {
			made := d
			if folder {
				made = filepath.Join(d, "objects")
			}
			if _, err := os.Stat(made); !os.IsNotExist(err) {
				rel, _ := filepath.Rel(cfg.RepoRoot, made)
				t.Errorf("%s made %s", name, rel)
			}
		}
		reset()
	}
}
