package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"kton.dev/plankton/core"
)

// A flag where the name goes is a flag someone tried, not a name. `keygen --help` used to write
// keys/--help.key and keys/--help-claims.key and say nothing was wrong.
func TestKeygen_RefusesAFlagAsName(t *testing.T) {
	t.Chdir(t.TempDir())
	ring := filepath.Join(t.TempDir(), "ring")
	t.Setenv("KTON_KEYS", ring)
	for _, arg := range []string{"--help", "-h", "-x"} {
		if err := runKeygen(context.Background(), []string{arg}); err == nil {
			t.Errorf("keygen %s: accepted", arg)
		}
	}
	if _, err := os.Stat(ring); !os.IsNotExist(err) {
		entries, _ := os.ReadDir(ring)
		t.Errorf("a refused keygen wrote keys: %v", entries)
	}
}

// The negative control: a plain name still makes both halves of the identity, in the machine's key
// folder and nowhere in the current directory (ADR-016).
func TestKeygen_MakesBothHalves(t *testing.T) {
	t.Chdir(t.TempDir())
	ring := t.TempDir()
	t.Setenv("KTON_KEYS", ring)
	if err := runKeygen(context.Background(), []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"alice.key", "alice.pub", "alice-claims.key", "alice-claims.pub"} {
		if _, err := os.Stat(filepath.Join(ring, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	if ents, _ := os.ReadDir("."); len(ents) != 0 {
		t.Errorf("keygen wrote into the current directory: %v", ents)
	}
}

// In a checkout without an identity, keygen binds the one it made: init → keygen needs no edit. The
// negative control is the second keygen: an identity that exists is not replaced, though the new
// public keys are put into tier self.
func TestKeygen_BindsOnlyWhenTheCheckoutHasNoIdentity(t *testing.T) {
	r := testrepo.New(t)
	t.Chdir(r.Root)
	ring := t.TempDir()
	t.Setenv("KTON_KEYS", ring)
	must(t, os.Remove(config.IdentityPath(r.Root)))

	must(t, runKeygen(context.Background(), []string{"alice"}))
	var id config.Identity
	b, _ := os.ReadFile(config.IdentityPath(r.Root))
	must(t, json.Unmarshal(b, &id))
	if id.SessionID != "alice" || id.PlanktonKey != filepath.Join(ring, "alice.key") {
		t.Fatalf("identity not bound: %s", b)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "keys", "self", "alice-claims.pub")); err != nil {
		t.Errorf("alice's claim key not in tier self: %v", err)
	}

	must(t, runKeygen(context.Background(), []string{"bob"}))
	b, _ = os.ReadFile(config.IdentityPath(r.Root))
	must(t, json.Unmarshal(b, &id))
	if id.SessionID != "alice" {
		t.Errorf("an existing identity was replaced by bob: %s", b)
	}
}

// A key folder inside the repository is refused: a private key there is one commit from being
// shared (ADR-016, kton-review L3).
func TestKeygen_RefusesAKeyFolderInsideTheRepository(t *testing.T) {
	r := testrepo.New(t)
	t.Chdir(r.Root)
	t.Setenv("KTON_KEYS", filepath.Join(r.Root, "keys"))
	if err := runKeygen(context.Background(), []string{"alice"}); err == nil {
		t.Fatal("keygen wrote private keys into the repository")
	}
	if _, err := os.Stat(filepath.Join(r.Root, "keys")); !os.IsNotExist(err) {
		t.Error("keys were written anyway")
	}
}

// A configuration that is there and does not load is said, not taken for "none yet": the keys would
// otherwise land unbound and the reason unsaid.
func TestKeygen_ABrokenConfigIsSaid(t *testing.T) {
	t.Chdir(t.TempDir())
	ring := filepath.Join(t.TempDir(), "ring")
	t.Setenv("KTON_KEYS", ring)
	must(t, os.MkdirAll(".kton", 0o755))
	must(t, os.WriteFile(filepath.Join(".kton", "cockpit.config.json"), []byte("{not json"), 0o644))
	if err := runKeygen(context.Background(), []string{"alice"}); err == nil {
		t.Fatal("keygen went ahead past a configuration that does not load")
	}
	if _, err := os.Stat(ring); !os.IsNotExist(err) {
		t.Error("keys were written anyway")
	}
}

// `cockpit keygen --agent <name>` needs no checkout (cockpit-runtime's fresh-container run, finding 4: an
// agent key took a throwaway checkout and a hand-edited identity.keyring). It makes both halves in the key
// folder, prints their key ids, writes nothing where it ran, and refuses the same name again, saying so.
func TestKeygen_AgentNeedsNoCheckoutAndRefusesATakenName(t *testing.T) {
	dir := t.TempDir()
	r := testrepo.New(t) // only for its binary
	ring := t.TempDir()
	t.Setenv("KTON_KEYS", ring)
	run := func(args ...string) (string, string, int) {
		c := r.CockpitCommand(t, args...)
		c.Dir = dir
		c.Env = append(c.Env, "COCKPIT_REPO_DIR=") // not the fixture: no checkout here
		var o, e strings.Builder
		c.Stdout, c.Stderr = &o, &e
		code := 0
		if err := c.Run(); err != nil {
			code = 1
		}
		return o.String(), e.String(), code
	}
	stdout, stderr, code := run("keygen", "--agent", "lanes-listener")
	if code != 0 {
		t.Fatalf("keygen --agent (exit %d): %s\n%s", code, stdout, stderr)
	}
	for _, f := range []string{"lanes-listener.key", "lanes-listener.pub", "lanes-listener-claims.key", "lanes-listener-claims.pub"} {
		if _, err := os.Stat(filepath.Join(ring, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	for _, f := range []string{"lanes-listener", "lanes-listener-claims"} {
		pub, _ := os.ReadFile(filepath.Join(ring, f+".pub"))
		p, err := core.ParsePublicKeyHex(strings.TrimSpace(string(pub)))
		if err != nil || !strings.Contains(stdout, "keyid "+core.KeyIDHex(p)) {
			t.Errorf("the output does not name %s's key id:\n%s", f, stdout)
		}
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("keygen --agent wrote where it ran: %v", ents)
	}
	before, _ := os.ReadFile(filepath.Join(ring, "lanes-listener-claims.key"))
	if _, stderr, code := run("keygen", "--agent", "lanes-listener"); code == 0 || !strings.Contains(stderr, "lanes-listener is taken") {
		t.Errorf("a second keygen --agent lanes-listener: exit %d, %s", code, stderr)
	}
	if after, _ := os.ReadFile(filepath.Join(ring, "lanes-listener-claims.key")); string(after) != string(before) {
		t.Error("the refused keygen --agent replaced the key")
	}
	for _, args := range [][]string{{"keygen", "--tier", "agents", "alice"}, {"keygen", "--agent"}, {"keygen", "--agent", "a", "b"}} {
		if _, _, code := run(args...); code == 0 {
			t.Errorf("%v: accepted", args)
		}
	}
}

// In the repository that trusts it, `keygen --agent <name> --tier agents` is all `say --as <name>` needs:
// the keyring named in the checkout's identity, the public halves in tier agents, the tier configured.
func TestKeygen_AgentThenSayAs(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Setenv("KTON_KEYS", t.TempDir())
	if out, code := r.Cockpit(t, "keygen", "--agent", "lanes-listener", "--tier", "agents"); code != 0 || !strings.Contains(out, "trusted in tier agents") {
		t.Fatalf("keygen --agent --tier (exit %d):\n%s", code, out)
	}
	subj := "sha256:" + strings.Repeat("e", 64)
	stdout, stderr, code := r.CockpitSplit(t, "say", "working-on", subj, "step=a", "--as", "lanes-listener", "--json")
	var said struct {
		ClaimID string `json:"claimId"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &said) != nil || !strings.HasPrefix(said.ClaimID, "sha256:") {
		t.Fatalf("say --as lanes-listener (exit %d): %s\n%s", code, stdout, stderr)
	}
	// The negative control: a name with no key is refused as before.
	if _, stderr, code := r.CockpitSplit(t, "say", "working-on", subj, "step=b", "--as", "nobody"); code == 0 || !strings.Contains(stderr, "no key nobody-claims.key") {
		t.Errorf("say --as nobody: exit %d, %s", code, stderr)
	}
}
