package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// refWarnRepo is a repository allowing a template with two ref fields.
func refWarnRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/cites.json", `{"name": "cites", "target": "either",
  "predicate": "https://example.org/cites", "fields": {"cites": {"type": "ref", "required": true}, "also": {"type": "ref"}}}`)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "cites")
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

const (
	refWarnSubject = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	refWarnNothing = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// say prints on stderr one line per ref field whose id names nothing it can see, and the claim is signed
// and stored (SPEC §8): a single say, once per field per claim in a batch, and nothing for a ref to a claim
// the registry holds.
func TestShellSay_ARefToNothingIsOneLineOnStderr(t *testing.T) {
	r := refWarnRepo(t)
	stdout, stderr, code := r.CockpitSplit(t, "say", "cites", refWarnSubject, "cites=https://example.org/paper/1", "--json")
	var first struct {
		ClaimID  string   `json:"claimId"`
		Warnings []string `json:"warnings"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &first) != nil || strings.Contains(stderr, "warning:") {
		t.Fatalf("an IRI (exit %d): %s\n%s", code, stdout, stderr)
	}
	if _, stderr, code := r.CockpitSplit(t, "say", "cites", refWarnSubject, "cites="+first.ClaimID); code != 0 || strings.Contains(stderr, "warning:") {
		t.Errorf("a ref to a claim the registry holds (exit %d): want no warning: %s", code, stderr)
	}

	stdout, stderr, code = r.CockpitSplit(t, "say", "cites", refWarnSubject, "cites="+refWarnNothing, "also="+refWarnNothing, "--json")
	var one struct {
		ClaimID  string   `json:"claimId"`
		Warnings []string `json:"warnings"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &one) != nil || !strings.HasPrefix(one.ClaimID, "sha256:") {
		t.Fatalf("say with a ref to nothing (exit %d): %s\n%s", code, stdout, stderr)
	}
	if len(one.Warnings) != 2 || strings.Count(stderr, "warning: field ") != 2 ||
		!strings.Contains(stderr, "warning: "+one.Warnings[0]+"\n") || !strings.Contains(stderr, "warning: "+one.Warnings[1]+"\n") {
		t.Errorf("want the answer's two warnings as two stderr lines: %q\n%s", one.Warnings, stderr)
	}
	if out, code := r.Cockpit(t, "ask", "about", refWarnSubject, "--json"); code != 0 || !strings.Contains(out, one.ClaimID) {
		t.Errorf("the claim citing nothing is stored (exit %d): %s", code, out)
	}

	file := filepath.Join(t.TempDir(), "claims.jsonl")
	line := func(cites string) string {
		return `{"template": "cites", "subject": "` + refWarnSubject + `", "fields": {"cites": "` + cites + `"}}`
	}
	os.WriteFile(file, []byte(line(first.ClaimID)+"\n"+line(refWarnNothing)+"\n"+line(refWarnNothing)+"\n"), 0o644)
	stdout, stderr, code = r.CockpitSplit(t, "say", "--batch", file)
	var batch struct {
		Claims []struct {
			ClaimID  string   `json:"claimId"`
			Warnings []string `json:"warnings"`
		} `json:"claims"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &batch) != nil || len(batch.Claims) != 3 {
		t.Fatalf("say --batch (exit %d): %s\n%s", code, stdout, stderr)
	}
	if strings.Count(stderr, "warning: ") != 2 || !strings.Contains(stderr, "warning: claim 2: field cites: "+refWarnNothing) ||
		!strings.Contains(stderr, "warning: claim 3: field cites: "+refWarnNothing) || len(batch.Claims[0].Warnings) != 0 {
		t.Errorf("a batch: want one line for claim 2 and one for claim 3:\n%s", stderr)
	}
}

// serve's say and say/batch and MCP's cockpit_say answer with the same warnings: the core's answer, as it is.
func TestServeAndMCP_ARefToNothingIsInTheAnswer(t *testing.T) {
	r := refWarnRepo(t)
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root})
	params := map[string]any{"template": "cites", "subject": refWarnSubject, "fields": map[string]string{"cites": refWarnNothing}}
	var one struct {
		ClaimID  string   `json:"claimId"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(c.ok("say", params), &one); err != nil || len(one.Warnings) != 1 || !strings.HasPrefix(one.Warnings[0], "field cites: "+refWarnNothing) {
		t.Errorf("serve say: %v %+v", err, one)
	}
	var batch struct {
		Claims []struct {
			Warnings []string `json:"warnings"`
		} `json:"claims"`
	}
	if err := json.Unmarshal(c.ok("say/batch", map[string]any{"claims": []any{params}}), &batch); err != nil || len(batch.Claims) != 1 || len(batch.Claims[0].Warnings) != 1 {
		t.Errorf("serve say/batch: %v %+v", err, batch)
	}

	cs := connect(t, mcpOptions{})
	out, why := callTool(t, cs, "cockpit_say", params)
	if why != "" {
		t.Fatalf("cockpit_say: %s", why)
	}
	ws, _ := out["warnings"].([]any)
	if len(ws) != 1 || !strings.HasPrefix(ws[0].(string), "field cites: "+refWarnNothing) {
		t.Errorf("cockpit_say: want the warning in the answer: %v", out)
	}
}

// ask about prints every id whole, the claim's, its subject's and a ref field's: sha256: and 64 hex digits, never
// a short form ending in … that a person completes by hand (userinterface's dry run on v0.5.27). ask record prints its
// files' hashes whole too.
func TestShellAsk_AboutPrintsEveryIDWhole(t *testing.T) {
	r := refWarnRepo(t)
	r.Write(t, "data/out.csv", "id\n2\n")
	stdout, stderr, code := r.CockpitSplit(t, "publish", `{"outputs": ["data/out.csv"], "cmd": "make out"}`)
	var pub struct {
		FotonID      string            `json:"fotonId"`
		OutputHashes map[string]string `json:"outputHashes"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &pub) != nil || pub.FotonID == "" {
		t.Fatalf("publish (exit %d): %s\n%s", code, stdout, stderr)
	}
	stdout, stderr, code = r.CockpitSplit(t, "say", "cites", refWarnSubject, "cites="+pub.FotonID, "--json")
	var said struct {
		ClaimID string `json:"claimId"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &said) != nil {
		t.Fatalf("say (exit %d): %s\n%s", code, stdout, stderr)
	}
	about, code := r.Cockpit(t, "ask", "about", refWarnSubject)
	if code != 0 {
		t.Fatalf("ask about (exit %d): %s", code, about)
	}
	for _, id := range []string{said.ClaimID, refWarnSubject, "cites=" + pub.FotonID} {
		if !strings.Contains(about, id) {
			t.Errorf("ask about prints %s whole:\n%s", id, about)
		}
	}
	record, code := r.Cockpit(t, "ask", "record", pub.FotonID)
	if code != 0 || !strings.Contains(record, pub.OutputHashes["data/out.csv"]) {
		t.Errorf("ask record prints its output's hash whole (exit %d):\n%s", code, record)
	}
	if strings.Contains(about+record, "…") {
		t.Errorf("no id is cut short:\n%s\n%s", about, record)
	}
}
