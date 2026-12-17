package raymod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A record that does not verify against the trust tiers never reaches a proposal, even when the source
// resolves an end point to it (ADR-036 section 3): a source only maps, the module drops what does not verify.
func TestRay_AnEndRecordThatDoesNotVerifyIsNotRead(t *testing.T) {
	r, c, ends := rayRepo(t)
	dir := r.Config(t).TierDir("self")
	for _, base := range []string{testrepo.SessionID, testrepo.SessionID + "-claims"} {
		must(t, os.Remove(filepath.Join(dir, base+".pub")))
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	must(t, os.WriteFile(filepath.Join(dir, "stranger.pub"), []byte(hex.EncodeToString(pub)), 0o644))
	out, err := c.Ask(context.Background(), cockpit.AskRequest{Query: "ray", Refs: ends})
	if codeOf(err) != "ray.empty" {
		var included any
		if out != nil {
			included = out.Included
		}
		t.Fatalf("ends whose records verify against no tier: want ray.empty, got %v (included %v)", err, included)
	}
}

// Export copies an installed revision out only when it still passes its check (ADR-036 section 3).
func TestRay_ExportRefusesAnInstalledRevisionThatFailsItsCheck(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	r.Use(t)
	rayOn(t, r, nil, "install", "export")
	c := cockpit.New(cockpit.Start{})
	inst, err := Install(ctx, c, InstallRequest{Path: templatesPackage(t, "inbox"), Allow: true})
	must(t, err)
	root := filepath.Join(r.Root, filepath.FromSlash(inst.Dir))
	changed := ""
	must(t, filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || changed != "" || !strings.Contains(p, string(filepath.Separator)+"blobs"+string(filepath.Separator)) {
			return err
		}
		changed = p
		return os.WriteFile(p, []byte("changed after install\n"), 0o644)
	}))
	if changed == "" {
		t.Fatal("no blob to change")
	}
	if _, err := Export(ctx, c, ExportRequest{Ref: "inbox", Name: "inbox", To: filepath.Join(t.TempDir(), "out")}); err == nil {
		t.Fatalf("export after %s changed: want refused, got nil", changed)
	}
}

// install --dry-run is the same word, so it is under the same verbs line.
func TestRay_ADryRunNeedsTheInstallVerbToo(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	rayOn(t, r, nil, "export")
	_, err := Install(context.Background(), cockpit.New(cockpit.Start{}), InstallRequest{Path: templatesPackage(t, "inbox"), DryRun: true})
	if codeOf(err) != "verb.disabled" {
		t.Fatalf("a dry run without ray.install in verbs: want verb.disabled, got %v", err)
	}
}
