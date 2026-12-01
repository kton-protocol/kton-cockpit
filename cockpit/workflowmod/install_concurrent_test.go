package workflowmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// Two installs of one package at the same time seed its scope once: the install holds the claims lock
// from the package's records through the seed (kton-review M2, T15 on #183). A second seed of the name
// would make every later install refuse the scope as ambiguous.
func TestInstall_ConcurrentInstallsSeedTheScopeOnce(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	r.Use(t)
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "templates"), 0o755)
	os.WriteFile(filepath.Join(src, "templates", "requests.json"), []byte(`{"name": "requests", "target": "either",
  "predicate": "https://example.org/ln/requests", "fields": {"lane": {"type": "string"}}}`), 0o644)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	pkg := filepath.Join(t.TempDir(), "inbox")
	if _, _, err := scope.BuildTemplates(pkg, "inbox", "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	c := cockpit.New(cockpit.Start{})
	const n = 16
	var wg sync.WaitGroup
	start := make(chan struct{}) // released together, so they overlap (kton-review T17 on #183)
	scopes := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			inst, err := Install(ctx, c, InstallRequest{Path: pkg, Allow: true})
			errs[i] = err
			if inst != nil {
				scopes[i] = inst.Scope
			}
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Errorf("install %d: %v", i, errs[i])
		}
		if scopes[i] != scopes[0] {
			t.Errorf("install %d seeded scope %s, install 0 %s", i, scopes[i], scopes[0])
		}
	}
	if _, err := Install(ctx, c, InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Errorf("an install after the concurrent ones: %v", err)
	}
}
