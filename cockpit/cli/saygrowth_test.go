package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// laneRepo is a participant repository set up as a lane is: a package bringing the template, admitted, and
// a scope the lane says into.
func laneRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "templates", "requests.json"), []byte(`{"name": "requests", "target": "either",
  "predicate": "https://example.org/ln/requests", "fields": {"area": {"type": "string", "required": true},
  "title": {"type": "string", "required": true}, "text": {"type": "string", "required": true}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "lanes")
	if _, _, err := scope.BuildTemplates(pkg, "lanes", "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), cockpit.New(cockpit.Start{}), workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
	lane := r.SeedScope(t, "lane-scale")
	past := r.SeedScope(t, "lane-scale-yesterday")
	cfg := r.Config(t)
	raw := cfg.Raw
	raw.Claims.Scopes = map[string]string{"lane": lane, "past": past}
	r.WriteConfig(t, raw)
	commitAll(t, r.Root, "fixture: lane")
	return r
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=fixture", "-c", "user.email=fixture@cockpit.local", "commit", "--quiet", "-m", msg}, {"push", "--quiet", "origin", "main"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// The package templates are resolved once per call, not once per process: a package tampered with
// between two says refuses the second, as a say in a new process would, and the package put back is used
// again by the third (coordination fc81aa89).
func TestSay_APackageChangedBetweenCallsIsSeenByTheNext(t *testing.T) {
	r := laneRepo(t)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})
	say := func(i int) error {
		_, err := c.Say(ctx, cockpit.SayRequest{Subject: fmt.Sprintf("urn:example:%d", i), Template: "requests", Scope: "lane",
			Fields: map[string]string{"area": "kton-cockpit", "title": "t", "text": "x"}})
		return err
	}
	if err := say(1); err != nil {
		t.Fatal(err)
	}
	var blob string
	_ = filepath.WalkDir(filepath.Join(r.Root, ".kton", "packages"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && blob == "" && strings.Contains(p, string(filepath.Separator)+scope.BlobDir+string(filepath.Separator)) {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "example.org/ln/requests") {
				blob = p
			}
		}
		return nil
	})
	if blob == "" {
		t.Fatal("no template blob in the installed package")
	}
	good, err := os.ReadFile(blob)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, []byte(strings.Replace(string(good), "example.org", "evilxxx.org", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := say(2); err == nil {
		t.Fatal("a say after its package was tampered with signed with it")
	}
	if err := os.WriteFile(blob, good, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := say(3); err != nil {
		t.Fatalf("a say after the package was put back: %v", err)
	}
}
