package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// curieRefRepo is a repository allowing a template with a ref field, and an alias file declaring ex:.
func curieRefRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := refWarnRepo(t)
	r.Write(t, ".kton/aliases.json", `{"prefixes": {"ex": "https://example.org/thing/"}}`)
	return r
}

// A CURIE the alias file resolves is taken by a ref field in every form of say, and an undeclared prefix is
// refused naming it (SPEC §8): the command line, say --batch, serve's say and say/batch, and cockpit_say.
func TestSayForms_ARefFieldTakesACURIETheAliasFileResolves(t *testing.T) {
	r := curieRefRepo(t)
	stdout, stderr, code := r.CockpitSplit(t, "say", "cites", refWarnSubject, "cites=ex:paper-1", "--json")
	if code != 0 || !strings.Contains(stdout, `"claimId"`) {
		t.Errorf("say with a CURIE the alias file resolves (exit %d): %s\n%s", code, stdout, stderr)
	}
	if about, code := r.Cockpit(t, "ask", "about", refWarnSubject, "--json"); code != 0 || !strings.Contains(about, "https://example.org/thing/paper-1") {
		t.Errorf("the CURIE is signed as the IRI it resolves to (exit %d): %s", code, about)
	}
	stdout, _, code = r.CockpitSplit(t, "say", "cites", refWarnSubject, "cites=nope:thing", "--json")
	if code != 2 || !strings.Contains(stdout, `"argument"`) || !strings.Contains(stdout, `prefix \"nope\"`) || !strings.Contains(stdout, ".kton/aliases.json") {
		t.Errorf("say with an undeclared prefix (exit %d): want the argument refusal naming the prefix and the alias file: %s", code, stdout)
	}
	if out, code := r.Cockpit(t, "say", "cites", refWarnSubject, "cites=0123abcd"); code == 0 {
		t.Errorf("bare hex is still refused: %s", out)
	}

	file := filepath.Join(t.TempDir(), "claims.jsonl")
	line := func(cites string) string {
		return `{"template": "cites", "subject": "` + refWarnSubject + `", "fields": {"cites": "` + cites + `"}}`
	}
	os.WriteFile(file, []byte(line(refWarnSubject)+"\n"+line("ex:paper-2")+"\n"), 0o644)
	if stdout, stderr, code := r.CockpitSplit(t, "say", "--batch", file); code != 0 {
		t.Errorf("say --batch with a CURIE (exit %d): %s\n%s", code, stdout, stderr)
	}
	os.WriteFile(file, []byte(line("ex:paper-3")+"\n"+line("nope:thing")+"\n"), 0o644)
	if stdout, _, code := r.CockpitSplit(t, "say", "--batch", file); code == 0 || !strings.Contains(stdout, "claim 2") || !strings.Contains(stdout, `prefix \"nope\"`) {
		t.Errorf("say --batch with an undeclared prefix (exit %d): %s", code, stdout)
	}

	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root})
	params := func(cites string) map[string]any {
		return map[string]any{"template": "cites", "subject": refWarnSubject, "fields": map[string]string{"cites": cites}}
	}
	var one struct {
		ClaimID string `json:"claimId"`
	}
	if err := json.Unmarshal(c.ok("say", params("ex:paper-4")), &one); err != nil || one.ClaimID == "" {
		t.Errorf("serve say with a CURIE: %v %+v", err, one)
	}
	c.ok("say/batch", map[string]any{"claims": []any{params("ex:paper-5")}})
	if rep := c.call("say", params("nope:thing")); rep.refusalCode() != "argument" || !strings.Contains(rep.Error.Message+string(rep.Error.Data), "nope") {
		t.Errorf("serve say with an undeclared prefix: want an argument refusal naming it: %+v", rep.Error)
	}
	if rep := c.call("say/batch", map[string]any{"claims": []any{params("nope:thing")}}); rep.refusalCode() != "argument" {
		t.Errorf("serve say/batch with an undeclared prefix: want an argument refusal: %+v", rep.Error)
	}

	cs := connect(t, mcpOptions{})
	if _, why := callTool(t, cs, "cockpit_say", params("ex:paper-6")); why != "" {
		t.Errorf("cockpit_say with a CURIE: %s", why)
	}
	if _, why := callTool(t, cs, "cockpit_say", params("nope:thing")); !strings.Contains(why, `prefix "nope"`) {
		t.Errorf("cockpit_say with an undeclared prefix: want the refusal naming it, got %q", why)
	}
}
