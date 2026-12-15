package recordermod

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// With claims.defaultScope "branch" (ADR-031), a plain say lands in the branch's scope, and the story says
// where: "branch <b>", in --json and in the text.
func TestTheStorySaysTheBranchTheClaimsWereSaidIn(t *testing.T) {
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.DefaultScope = "branch"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "models/run2.lst", "run2\n")
	ctx := context.Background()
	id := author(t, r, nil, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: id, Template: "describes", Fields: map[string]string{"value": "run1 with IIV on V"}}); err != nil {
		t.Fatalf("say: %v", err)
	}
	c.Close()
	bo, err := exec.Command("git", "-C", r.Root, "branch", "--show-current").Output()
	if err != nil {
		t.Fatal(err)
	}
	b := strings.TrimSpace(string(bo))
	var s story
	out := capture(t, func() error { return cmdStory(ctx, []string{"--json", "models/run2.lst"}) })
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(s.Steps) != 1 || len(s.Steps[0].Scopes) != 1 || s.Steps[0].Scopes[0] != "branch "+b {
		t.Fatalf("story steps %+v, want said in branch %s", s.Steps, b)
	}
	text := capture(t, func() error { return cmdStory(ctx, []string{"models/run2.lst"}) })
	if !strings.Contains(text, "said in    branch "+b+"\n") {
		t.Fatalf("text:\n%s", text)
	}
}

// Two keys' branch/<b> scopes are one branch; another label is shown as a scope; an unknown id by its short id.
func TestScopeShownGroupsBranchScopes(t *testing.T) {
	root := t.TempDir()
	seed := func(hex, label string) string {
		pl := base64.StdEncoding.EncodeToString([]byte(`{"predicate":{"genesis":true,"scope":"` + label + `"}}`))
		id := "sha256:" + hex
		p := filepath.Join(root, ".kton", "nekton", "objects", "scope", hex+".nekton.jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"claimId":"`+id+`","envelope":{"payload":"`+pl+`"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := seed(repeat("a", 64), "branch/user-a"), seed(repeat("b", 64), "branch/user-a")
	q := seed(repeat("c", 64), "qc")
	if scopeShown(root, a) != "branch user-a" || scopeShown(root, b) != scopeShown(root, a) {
		t.Errorf("two keys' scopes of one branch: %q, %q", scopeShown(root, a), scopeShown(root, b))
	}
	if got := scopeShown(root, q); got != "scope qc" {
		t.Errorf("another label: %q", got)
	}
	if got := scopeShown(root, "sha256:"+repeat("d", 64)); got != "scope "+short("sha256:"+repeat("d", 64)) {
		t.Errorf("not here: %q", got)
	}
}
