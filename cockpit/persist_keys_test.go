package cockpit

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// untrackSelfKeys leaves r as keygen leaves a fresh checkout: tier self's public keys in the working
// tree, in no commit and not on the remote.
func untrackSelfKeys(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	gitIn(t, r.Root, "rm", "--quiet", "--cached", "-r", ".kton/keys/self")
	gitIn(t, r.Root, "commit", "--quiet", "-m", "keys not committed yet")
	gitIn(t, r.Root, "push", "--quiet", "origin", "main")
	if remote := gitIn(t, r.Origin, "ls-tree", "-r", "--name-only", "main", "--", ".kton/keys/self"); remote != "" {
		t.Fatalf("setup: the remote still holds the keys: %s", remote)
	}
}

// The first write that carries a signature publishes the public keys it verifies with: after keygen
// (keys in the working tree only), one say pushed to the remote is enough for a peer's `trust add
// <tier> <source>` to find them (ui-shell, finding 3).
func TestPersist_ASaySharesTheSelfPublicKeysAPeerTrusts(t *testing.T) {
	user := testrepo.New(t)
	untrackSelfKeys(t, user)
	user.Use(t)
	if _, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "sha256:" + strings.Repeat("a", 64),
		Template: "working-on", Fields: map[string]string{"step": "s", "by-session": "user-a"}}); err != nil {
		t.Fatal(err)
	}
	remote := strings.Fields(gitIn(t, user.Origin, "ls-tree", "-r", "--name-only", "main", "--", ".kton/keys/self"))
	for _, want := range []string{".kton/keys/self/" + testrepo.SessionID + ".pub", ".kton/keys/self/" + testrepo.SessionID + "-claims.pub"} {
		if !slices.Contains(remote, want) {
			t.Errorf("the say did not share %s; the remote has %v", want, remote)
		}
	}

	// The peer is a checkout with keys of its own, made apart from the user's.
	peer := testrepo.New(t)
	peer.Use(t)
	res, err := New(Start{}).TrustAdd(context.Background(), TrustAddRequest{Tier: "peers", Source: user.Origin})
	if err != nil {
		t.Fatalf("the peer's trust add did not find the keys: %v", err)
	}
	if len(res.Keys) != 2 || res.Keys[0].Status != TrustKeyNew || res.Keys[1].Status != TrustKeyNew {
		t.Errorf("want the user's two public keys, new to the peer, got %+v", res.Keys)
	}
}

// Only tier self's regular *.pub files go with a write: never another file in the folder, never a
// private key. A private key in a tier folder, by its extension or as this checkout's own key under a
// .pub name, is refused before anything is written (SPEC §5.6), so no write can stage it.
func TestPersist_TakesOnlyTheSelfTiersPublicKeys(t *testing.T) {
	r := testrepo.New(t)
	untrackSelfKeys(t, r)
	r.Write(t, ".kton/keys/self/notes.txt", "not a key\n")
	r.Write(t, "data/x.csv", "1\n")
	if _, err := Persist(context.Background(), r.Config(t), []string{"data/x.csv"}, "a write"); err != nil {
		t.Fatal(err)
	}
	tracked := r.TrackedFiles(t)
	if !slices.Contains(tracked, ".kton/keys/self/"+testrepo.SessionID+".pub") {
		t.Errorf("the public key was not committed with the write: %v", tracked)
	}
	if slices.Contains(tracked, ".kton/keys/self/notes.txt") {
		t.Error("a file in the tier folder that is no public key was committed")
	}

	// A private key under its own extension, and this checkout's private key copied in under a .pub
	// name: the configuration refuses to load, so there is no write that could take either.
	priv, err := os.ReadFile(r.Key(testrepo.SessionID + "-claims"))
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"stray.key": string(priv), "copied.pub": string(priv)} {
		p := filepath.Join(r.Root, ".kton", "keys", "self", name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		before := r.HeadSHA(t)
		if _, err := New(Start{Dir: r.Root}).Say(context.Background(), SayRequest{Subject: "sha256:" + strings.Repeat("b", 64),
			Template: "working-on", Fields: map[string]string{"step": "s", "by-session": "user-a"}}); err == nil {
			t.Errorf("%s: a say with a private key in tier self was not refused", name)
		}
		if r.HeadSHA(t) != before || slices.Contains(r.TrackedFiles(t), ".kton/keys/self/"+name) {
			t.Errorf("%s: committed", name)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
}

// A repository whose own .gitignore ignores *.pub keeps the keys out: a write takes them neither as they
// are nor forced, goes through, and says so once, naming the keys. Keys git tracks already are not ignored
// (ignore rules do not apply to a tracked file), so they bring no warning.
func TestPersist_AnIgnoredSelfPublicKeyIsLeftOutWithAWarning(t *testing.T) {
	r := testrepo.New(t)
	untrackSelfKeys(t, r)
	r.Write(t, ".gitignore", "*.pub\n")
	gitIn(t, r.Root, "add", ".gitignore")
	gitIn(t, r.Root, "commit", "--quiet", "-m", "the owner ignores *.pub")
	r.Use(t)
	say := func(step string) *SayResult {
		t.Helper()
		res, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "sha256:" + strings.Repeat("a", 64),
			Template: "working-on", Fields: map[string]string{"step": step, "by-session": "user-a"}})
		if err != nil {
			t.Fatalf("a say in a repository that ignores *.pub: %v", err)
		}
		return res
	}
	res := say("one")
	for _, f := range r.TrackedFiles(t) {
		if strings.HasSuffix(f, ".pub") {
			t.Errorf("%s was committed against the repository's .gitignore", f)
		}
	}
	key := ".kton/keys/self/" + testrepo.SessionID + ".pub"
	var named int
	for _, w := range res.Warnings {
		if strings.Contains(w, key) && strings.Contains(w, "trust add") {
			named++
		}
	}
	if named != 1 {
		t.Errorf("want one warning naming %s and trust add, got %q", key, res.Warnings)
	}

	// Persist without a verb's warnings says it on stderr.
	var buf strings.Builder
	old := warnOut
	warnOut = &buf
	defer func() { warnOut = old }()
	r.Write(t, "data/y.csv", "2\n")
	if _, err := Persist(context.Background(), r.Config(t), []string{"data/y.csv"}, "a write"); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "warning: ") != 1 || !strings.Contains(buf.String(), key) {
		t.Errorf("want one warning on stderr naming %s, got %q", key, buf.String())
	}

	// Tracked keys are unaffected: once committed (by hand, against the ignore), no warning.
	gitIn(t, r.Root, "add", "-f", ".kton/keys/self")
	gitIn(t, r.Root, "commit", "--quiet", "-m", "keys committed by hand")
	if w := say("two").Warnings; len(w) != 0 {
		t.Errorf("tracked keys brought a warning: %q", w)
	}
}

// A symlink named *.pub in tier self is not taken by a write (selfPublicKeys reads it with Lstat, never
// following it): git would store the link's target path, not a key, so a peer would find no key there.
// Mutation check: Lstat → Stat takes the link.
func TestPersist_ASymlinkedSelfPublicKeyIsNotTaken(t *testing.T) {
	r := testrepo.New(t)
	untrackSelfKeys(t, r)
	pub, err := os.ReadFile(filepath.Join(r.Root, ".kton", "keys", "self", testrepo.SessionID+".pub"))
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere.pub")
	if err := os.WriteFile(target, pub, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(r.Root, ".kton", "keys", "self", "linked.pub")); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "data/x.csv", "1\n")
	if _, err := Persist(context.Background(), r.Config(t), []string{"data/x.csv"}, "a write"); err != nil {
		t.Fatal(err)
	}
	tracked := r.TrackedFiles(t)
	if slices.Contains(tracked, ".kton/keys/self/linked.pub") {
		t.Error("a symlink named .pub in tier self was committed")
	}
	if !slices.Contains(tracked, ".kton/keys/self/"+testrepo.SessionID+".pub") {
		t.Errorf("the regular public key was not committed: %v", tracked)
	}
}
