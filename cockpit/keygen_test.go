package cockpit

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// Keygen needs no repository: with nothing configured it makes both halves in the ring and binds nothing.
func TestKeygen_WorksWithNoRepository(t *testing.T) {
	ring := filepath.Join(t.TempDir(), "ring")
	res, err := Keygen(context.Background(), KeygenRequest{Name: "alice", Ring: ring, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Repo != nil || len(res.Keys) != 2 {
		t.Fatalf("result %+v", res)
	}
	for _, f := range []string{"alice.key", "alice.pub", "alice-claims.key", "alice-claims.pub"} {
		if _, err := os.Stat(filepath.Join(ring, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	// The private half is the seed in hex, which is what the kernel reads.
	b, _ := os.ReadFile(filepath.Join(ring, "alice.key"))
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatalf("private half is not a hex seed: %q", b)
	}
	pub, _ := os.ReadFile(filepath.Join(ring, "alice.pub"))
	if got := hex.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)); got != strings.TrimSpace(string(pub)) {
		t.Errorf("the .pub is not the public half of the .key")
	}
}

// An existing private key is kept, never replaced; a second call makes nothing new.
func TestKeygen_RefusesToOverwriteAnExistingKey(t *testing.T) {
	ring := t.TempDir()
	req := KeygenRequest{Name: "alice", Ring: ring, Dir: t.TempDir()}
	if _, err := Keygen(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(ring, "alice.key"))
	res, err := Keygen(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range res.Keys {
		if !k.Kept {
			t.Errorf("%s was not kept", k.Stem)
		}
	}
	if after, _ := os.ReadFile(filepath.Join(ring, "alice.key")); string(after) != string(before) {
		t.Error("an existing key was overwritten")
	}
}

// Encrypted: the private half is the OpenSSH form, ssh-keygen -y reads it with the passphrase, and the
// passphrase source is asked once for both keys.
func TestKeygen_EncryptedIsReadBySSHKeygen(t *testing.T) {
	ring := t.TempDir()
	asked := 0
	pass := func(string) ([]byte, error) { asked++; return []byte("correct horse"), nil }
	if _, err := Keygen(context.Background(), KeygenRequest{Name: "alice", Ring: ring, Dir: t.TempDir(), Encrypt: true, Passphrase: pass}); err != nil {
		t.Fatal(err)
	}
	if asked != 1 {
		t.Errorf("the passphrase was asked %d times, want once", asked)
	}
	b, _ := os.ReadFile(filepath.Join(ring, "alice.key"))
	if !strings.HasPrefix(string(b), "-----BEGIN OPENSSH PRIVATE KEY-----") {
		t.Fatalf("not the OpenSSH form: %.40q", b)
	}
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is not installed")
	}
	cmd := exec.Command("ssh-keygen", "-y", "-P", "correct horse", "-f", filepath.Join(ring, "alice.key"))
	if out, err := cmd.CombinedOutput(); err != nil || !strings.HasPrefix(string(out), "ssh-ed25519 ") {
		t.Errorf("ssh-keygen -y: %v\n%s", err, out)
	}
}

func TestKeygen_EncryptNeedsAPassphraseSource(t *testing.T) {
	ring := filepath.Join(t.TempDir(), "ring")
	_, err := Keygen(context.Background(), KeygenRequest{Name: "alice", Ring: ring, Dir: t.TempDir(), Encrypt: true})
	wantScopeRefusal(t, err, "argument")
	if _, serr := os.Stat(ring); !os.IsNotExist(serr) {
		t.Error("a refused keygen made the ring")
	}
}

func TestKeygen_NameRefusals(t *testing.T) {
	ring := filepath.Join(t.TempDir(), "ring")
	for _, n := range []string{"", "-h", "--help", "a/b", "../x"} {
		_, err := Keygen(context.Background(), KeygenRequest{Name: n, Ring: ring, Dir: t.TempDir()})
		wantScopeRefusal(t, err, "keygen.name")
	}
	if _, err := os.Stat(ring); !os.IsNotExist(err) {
		t.Error("a refused keygen wrote keys")
	}
}

// In a repository without an identity Keygen binds the one it made; with one, it publishes the public
// keys and leaves the identity alone. A ring inside the repository is refused; a broken configuration is said.
func TestKeygen_BindsOnlyWhenTheCheckoutHasNoIdentity(t *testing.T) {
	r := testrepo.New(t)
	if err := os.Remove(config.IdentityPath(r.Root)); err != nil {
		t.Fatal(err)
	}
	ring := t.TempDir()
	res, err := Keygen(context.Background(), KeygenRequest{Name: "alice", Ring: ring, Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if res.Repo == nil || !res.Repo.Bound || len(res.Repo.PublicKeys) != 2 {
		t.Fatalf("binding %+v", res.Repo)
	}
	var id config.Identity
	b, _ := os.ReadFile(config.IdentityPath(r.Root))
	if err := json.Unmarshal(b, &id); err != nil || id.SessionID != "alice" || id.PlanktonKey != filepath.Join(ring, "alice.key") {
		t.Fatalf("identity not bound: %s", b)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "keys", "self", "alice-claims.pub")); err != nil {
		t.Errorf("alice's claim key not in tier self: %v", err)
	}

	res, err = Keygen(context.Background(), KeygenRequest{Name: "bob", Ring: ring, Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if res.Repo.Bound || res.Repo.SignsAs != "alice" {
		t.Errorf("binding %+v", res.Repo)
	}
	b, _ = os.ReadFile(config.IdentityPath(r.Root))
	if json.Unmarshal(b, &id); id.SessionID != "alice" {
		t.Errorf("an existing identity was replaced by bob: %s", b)
	}
}

func TestKeygen_RefusesARingInsideTheRepository(t *testing.T) {
	r := testrepo.New(t)
	ring := filepath.Join(r.Root, "keys")
	_, err := Keygen(context.Background(), KeygenRequest{Name: "alice", Ring: ring, Dir: r.Root})
	wantScopeRefusal(t, err, "keygen.ring")
	if _, serr := os.Stat(ring); !os.IsNotExist(serr) {
		t.Error("keys were written anyway")
	}
}

func TestKeygen_ABrokenConfigIsSaid(t *testing.T) {
	dir := t.TempDir()
	ring := filepath.Join(t.TempDir(), "ring")
	if err := os.MkdirAll(filepath.Join(dir, ".kton"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".kton", "cockpit.config.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	var ref *Refusal
	if _, err := Keygen(context.Background(), KeygenRequest{Name: "alice", Ring: ring, Dir: dir}); err == nil || errors.As(err, &ref) && ref.Code == "keygen.name" {
		t.Fatalf("keygen went ahead past a configuration that does not load: %v", err)
	}
	if _, err := os.Stat(ring); !os.IsNotExist(err) {
		t.Error("keys were written anyway")
	}
}
