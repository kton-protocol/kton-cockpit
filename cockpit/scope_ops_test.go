package cockpit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

func wantScopeRefusal(t *testing.T, err error, code string) *Refusal {
	t.Helper()
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != code {
		t.Fatalf("want a refusal %q, got %v", code, err)
	}
	return ref
}

// configureScopes writes the claims.scopes of the fixture, as the operator does with the line seed prints.
func configureScopes(t *testing.T, r *testrepo.Repo, scopes map[string]string) {
	t.Helper()
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = scopes
	r.WriteConfig(t, raw)
}

// A scope is opened once per name; the answer carries the line to paste and the configuration is not
// edited (SPEC §8.5).
func TestScopeSeed_OpensOnceAndDoesNotEditTheConfig(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	before, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "cockpit.config.json"))

	res, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "dryrun"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.ID, "sha256:") || res.Name != "dryrun" || res.Parent != "" {
		t.Errorf("result %+v", res)
	}
	if want := `"claims": { "scopes": { "dryrun": "` + res.ID + `" } }`; res.ConfigLine != want {
		t.Errorf("config line %q, want %q", res.ConfigLine, want)
	}
	after, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "cockpit.config.json"))
	if string(before) != string(after) {
		t.Error("seed edited the configuration")
	}

	_, err = c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "dryrun"})
	if ref := wantScopeRefusal(t, err, "scope.exists"); !strings.Contains(ref.Reason, res.ID) {
		t.Errorf("the refusal should name the scope that exists: %s", ref.Reason)
	}
	if _, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "another"}); err != nil {
		t.Errorf("another name is still opened: %v", err)
	}
}

func TestScopeSeed_RefusesANameThatIsEmptyOrReserved(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	for _, name := range []string{"", "qa.area-one@v1"} {
		_, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: name})
		wantScopeRefusal(t, err, "scope.name")
	}
}

func TestScopeSeed_ParentIsAConfiguredNameOrAnId(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	_, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "child", Parent: "nowhere"})
	wantScopeRefusal(t, err, "scope.unknown")

	parent, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	byID, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "byid", Parent: parent.ID})
	if err != nil || byID.Parent != parent.ID {
		t.Fatalf("parent by id: %+v %v", byID, err)
	}
	configureScopes(t, r, map[string]string{"parent": parent.ID})
	byName, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "byname", Parent: "parent"})
	if err != nil || byName.Parent != parent.ID {
		t.Fatalf("parent by configured name: %+v %v", byName, err)
	}
}

// Sealing is the ratchet: it can be repeated, it records the head in the parent, and a scope with no
// parent, or a name this repository neither configures nor seeded, cannot be sealed.
func TestScopeSeal_RatchetsAndRefusesWhereThereIsNoParent(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	ctx := context.Background()
	parent, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "child", Parent: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "orphan"})
	if err != nil {
		t.Fatal(err)
	}

	// A name neither configured nor seeded here: scope.unknown. The checkout's own child needs no
	// configuration entry (TestScope_AScopeSeededInASourceIsNamedOrHasAChildSealedByName).
	_, err = c.ScopeSeal(ctx, ScopeSealRequest{Name: "nosuch"})
	wantScopeRefusal(t, err, "scope.unknown")

	configureScopes(t, r, map[string]string{"parent": parent.ID, "child": child.ID, "orphan": orphan.ID})
	first, err := c.ScopeSeal(ctx, ScopeSealRequest{Name: "child"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Name != "child" || first.Parent != parent.ID || first.Head != child.ID || first.ChainLength != 0 ||
		!strings.HasPrefix(first.ClaimID, "sha256:") || len(first.Warnings) != 0 {
		t.Errorf("first seal %+v", first)
	}
	second, err := c.ScopeSeal(ctx, ScopeSealRequest{Name: "child"})
	if err != nil {
		t.Fatalf("sealing twice is the ratchet, not a mistake: %v", err)
	}
	if second.ClaimID == first.ClaimID {
		t.Error("the second seal is a new claim in the parent")
	}

	_, err = c.ScopeSeal(ctx, ScopeSealRequest{Name: "orphan"})
	wantScopeRefusal(t, err, "scope.noparent")
}

// A scope somebody sent is judged against this repository's trust and is not ingested.
func TestScopeRead_JudgesAForeignFileWithoutIngestingIt(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	ctx := context.Background()
	s, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "review"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := r.Config(t)
	hex := strings.TrimPrefix(s.ID, "sha256:")
	file := filepath.Join(cfg.NektonDir, "objects", "scope", hex+".nekton.jsonl")
	received, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// It arrives under a name of the sender's choosing: the contents say which scope it is.
	sent := filepath.Join(t.TempDir(), "review.jsonl")
	if err := os.WriteFile(sent, received, 0o644); err != nil {
		t.Fatal(err)
	}

	tracked := r.TrackedFiles(t)
	for name, req := range map[string]ScopeReadRequest{"file": {File: sent}, "data": {Data: received}} {
		res, err := c.ScopeRead(ctx, req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.ScopeID != s.ID || res.Verdict == nil || res.Line == "" || res.Verdict.Scope != s.ID {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if got := r.TrackedFiles(t); len(got) != len(tracked) {
		t.Errorf("reading a scope changed what the repository tracks: %v", got)
	}
	// What the cockpit's registry holds is what it held.
	after, _ := os.ReadFile(file)
	if string(after) != string(received) {
		t.Error("the repository's own scope file changed")
	}
}

func TestScopeRead_Refusals(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	ctx := context.Background()

	_, err := c.ScopeRead(ctx, ScopeReadRequest{})
	wantScopeRefusal(t, err, "argument")
	_, err = c.ScopeRead(ctx, ScopeReadRequest{File: "x", Data: []byte("y")})
	wantScopeRefusal(t, err, "argument")
	_, err = c.ScopeRead(ctx, ScopeReadRequest{Data: []byte("not json\n\n")})
	wantScopeRefusal(t, err, "scope.empty")
	// A record that is not a scope seed.
	_, err = c.ScopeRead(ctx, ScopeReadRequest{Data: []byte(`{"claimId":"sha256:` + strings.Repeat("a", 64) + `"}` + "\n")})
	wantScopeRefusal(t, err, "scope.notscope")
	// A file that cannot be read is an I/O failure, not a refusal.
	_, err = c.ScopeRead(ctx, ScopeReadRequest{File: filepath.Join(t.TempDir(), "missing")})
	var ref *Refusal
	if err == nil || errors.As(err, &ref) {
		t.Errorf("a missing file is a plain error, got %v", err)
	}
}
