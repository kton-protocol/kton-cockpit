package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// ask --json carries a claim's scope label beside its scope id: branch/main for a claim the branch rule put
// there (SPEC §9.6). The text answer names no scope, and does not start to.
func TestShellAsk_JSONCarriesTheScopeLabel(t *testing.T) {
	r := ruleOnRepo(t)
	subj := "sha256:" + strings.Repeat("c", 64)
	if out, code := r.Cockpit(t, "say", "working-on", subj, "step=a"); code != 0 {
		t.Fatalf("say: exit %d\n%s", code, out)
	}
	stdout, stderr, code := r.CockpitSplit(t, "ask", "about", subj, "--json")
	var ans struct {
		Claims []struct {
			Scope      string `json:"scope"`
			ScopeLabel string `json:"scopeLabel"`
		} `json:"claims"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &ans) != nil {
		t.Fatalf("ask --json: exit %d\n%s\n%s", code, stdout, stderr)
	}
	if id := mainScopeOf(t, r); len(ans.Claims) != 1 || id == "" || ans.Claims[0].Scope != id || ans.Claims[0].ScopeLabel != "branch/main" {
		t.Errorf("want the claim in %s labelled branch/main, got %s", id, stdout)
	}
	if text, code := r.Cockpit(t, "ask", "about", subj); code != 0 || strings.Contains(text, "branch/main") {
		t.Errorf("the text answer names no scope: exit %d\n%s", code, text)
	}
}
