package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// addSources puts more federation sources into r's configuration, each given as its JSON object.
func addSources(t *testing.T, r *testrepo.Repo, blocks ...map[string]string) {
	t.Helper()
	cfg := r.Config(t)
	for _, b := range blocks {
		var spec source.Spec
		raw, _ := json.Marshal(b)
		if err := json.Unmarshal(raw, &spec); err != nil {
			t.Fatal(err)
		}
		cfg.Raw.Federation.Sources = append(cfg.Raw.Federation.Sources, spec)
	}
	r.WriteConfig(t, cfg.Raw)
}

// unreadable are three sources no read can read: a branch the remote lacks, a directory holding no registry,
// and a remote that is not there.
func unreadable(t *testing.T, a *testrepo.Repo) []map[string]string {
	return []map[string]string{
		{"name": "no-branch", "remote": a.Origin, "branch": "nobody"},
		{"name": "no-registry", "kind": "dir", "path": filepath.Join(t.TempDir(), "empty")},
		{"name": "no-remote", "remote": filepath.Join(t.TempDir(), "gone.git"), "branch": "user-a"},
	}
}

// wantUnread checks the answer names exactly these sources, once each, as source.unreadable with a reason
// containing what is given, and stderr carries one line for each.
func wantUnread(t *testing.T, got []binaries.UnreadSource, stderr string, want map[string]string) {
	t.Helper()
	var names []string
	for _, u := range got {
		names = append(names, u.Name)
		if u.Code != binaries.SourceUnreadable {
			t.Errorf("source %s is named with code %q, want %s", u.Name, u.Code, binaries.SourceUnreadable)
		}
		if w, ok := want[u.Name]; ok && !strings.Contains(u.Reason, w) {
			t.Errorf("source %s: reason %q does not say %q", u.Name, u.Reason, w)
		}
		if line := "source " + u.Name + " can't be read: "; strings.Count(stderr, line) != 1 {
			t.Errorf("stderr says %q %d times, want once:\n%s", line, strings.Count(stderr, line), stderr)
		}
	}
	var wantNames []string
	for n := range want {
		wantNames = append(wantNames, n)
	}
	slices.Sort(names)
	slices.Sort(wantNames)
	if !slices.Equal(names, wantNames) {
		t.Fatalf("unread sources %v, want %v (stderr:\n%s)", names, wantNames, stderr)
	}
}

// A read over several sources does not fail because one cannot be read (ui-design, 09.12.): user-b reads
// user-a's branch, and three sources that cannot be read. `ask about <run2>` still gives user-a's claim, exits
// 0, and names each of the three once with why, in the JSON and on stderr, in both forms of ask (SPEC §9.8).
func TestFederation_ASourceThatCannotBeReadIsNamedAndTheRestAnswers(t *testing.T) {
	a, steps, claim, _ := userABranch(t)
	b := userB(t, a, "user-a")
	addSources(t, b, unreadable(t, a)...)
	want := map[string]string{"no-branch": "no branch nobody", "no-registry": "no registry", "no-remote": "git fetch"}

	req := `{"query":"about","ref":"` + steps["run2"] + `"}`
	out, errOut, code := b.CockpitSplit(t, "ask", req)
	if code != 0 {
		t.Fatalf("ask exited %d with one source readable:\n%s%s", code, out, errOut)
	}
	var res struct {
		Included      []string                `json:"included"`
		UnreadSources []binaries.UnreadSource `json:"unreadSources"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !slices.Contains(res.Included, claim) {
		t.Fatalf("user-a's claim %s is not in the answer past the unreadable sources: %s", claim, out)
	}
	wantUnread(t, res.UnreadSources, errOut, want)

	// The shell form: the answer on stdout, the same lines on stderr, exit 0.
	out, errOut, code = b.CockpitSplit(t, "ask", "about", steps["run2"])
	if code != 0 || !strings.Contains(out, claim[:len("sha256:")+16]) {
		t.Fatalf("ask about exited %d without user-a's claim:\n%s%s", code, out, errOut)
	}
	for n := range want {
		if !strings.Contains(errOut, "source "+n+" can't be read: ") {
			t.Errorf("the shell form does not name %s on stderr:\n%s", n, errOut)
		}
	}
}

// No source can be read: the answer is the own registry's, every source is named, exit 0.
func TestFederation_NoSourceReadableAnswersFromTheOwnAndNamesEach(t *testing.T) {
	a, _, _, _ := userABranch(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	b := testrepo.New(t)
	addSources(t, b, unreadable(t, a)...)
	b.Write(t, "b.txt", "user-b's own\n")
	pub, code := b.Cockpit(t, "publish", `{"cmd":"sh -c 'echo own > b.txt'","inputs":[],"outputs":["b.txt"]}`)
	if code != 0 {
		t.Fatalf("publish exited %d:\n%s", code, pub)
	}
	var p struct {
		FotonID      string            `json:"fotonId"`
		OutputHashes map[string]string `json:"outputHashes"`
	}
	if err := json.Unmarshal([]byte(pub), &p); err != nil {
		t.Fatalf("%v\n%s", err, pub)
	}

	out, errOut, code := b.CockpitSplit(t, "ask", `{"query":"producer","ref":"`+p.OutputHashes["b.txt"]+`"}`)
	if code != 0 {
		t.Fatalf("ask exited %d with no source readable:\n%s%s", code, out, errOut)
	}
	var res struct {
		Included      []string                `json:"included"`
		UnreadSources []binaries.UnreadSource `json:"unreadSources"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !slices.Contains(res.Included, p.FotonID) {
		t.Fatalf("the own registry's record %s is not in the answer: %s", p.FotonID, out)
	}
	wantUnread(t, res.UnreadSources, errOut, map[string]string{"no-branch": "no branch nobody", "no-registry": "no registry", "no-remote": "git fetch"})
}

// The own registry is never gone past: one that cannot be read fails the ask, however many sources could not
// be read either.
func TestFederation_AnOwnRegistryThatCannotBeReadStillFails(t *testing.T) {
	a, _, _, _ := userABranch(t)
	b := userB(t, a, "user-a")
	addSources(t, b, unreadable(t, a)...)
	cfg := b.Config(t)
	subject := "sha256:" + strings.Repeat("ab", 32)
	if _, err := binaries.New(cfg).Annotate(context.Background(), subject, "working-on",
		map[string]string{"step": "a", "by-session": testrepo.SessionID}, cfg.NektonKey, nil); err != nil {
		t.Fatal(err)
	}
	var store string
	filepath.WalkDir(cfg.NektonDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".nekton.jsonl") {
			if b, _ := os.ReadFile(p); len(b) > 0 {
				store = p
			}
		}
		return nil
	})
	if store == "" {
		t.Fatal("no nekton store file with a record")
	}
	f, err := os.OpenFile(store, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"half a line` + "\n")
	f.Close()

	out, errOut, code := b.CockpitSplit(t, "ask", `{"query":"about","ref":"`+subject+`"}`)
	if code == 0 {
		t.Fatalf("ask over an own registry that cannot be read exited 0:\n%s%s", out, errOut)
	}
	if strings.Contains(out, `"unreadSources"`) || strings.Contains(out, `"filterApplied"`) {
		t.Fatalf("ask over an own registry that cannot be read answered:\n%s", out)
	}
	if !strings.Contains(errOut, binaries.Own) {
		t.Errorf("the failure does not name the own registry:\n%s", errOut)
	}
}
