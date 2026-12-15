package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// `publish --claim TEMPLATE --set FIELD=VALUE`: claims about the new record, committed with it, their text in
// the commit message; a --set before any --claim, or without "=", is refused before anything is written
// (SPEC §7.9).
func TestShellPublish_TakesClaimsWithSet(t *testing.T) {
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	r.Write(t, "data/in.csv", "a\n1\n")
	r.Write(t, "work/out.csv", "a\n2\n")
	head := r.HeadSHA(t)
	for _, bad := range [][]string{{"--set", "value=x", "--claim", "describes"}, {"--claim", "describes", "--set", "value"}} {
		args := append(append([]string{"publish", "--in", "data/in.csv", "--out", "work/out.csv"}, bad...), "--", "iq", "check")
		if out, code := r.Cockpit(t, args...); code == 0 || !strings.Contains(out, "--set") {
			t.Errorf("%v: want refused naming --set (exit %d):\n%s", bad, code, out)
		}
	}
	if got := r.HeadSHA(t); got != head {
		t.Fatalf("a refused publish committed: %s", got)
	}
	out, _, code := r.CockpitSplit(t, "publish", "--in", "data/in.csv", "--out", "work/out.csv",
		"--claim", "describes", "--set", "value=checked the counts", "--claim", "rationale", "--set", "value=the audit asks",
		"--json", "--", "iq", "check")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var got struct {
		FotonID string `json:"fotonId"`
		Claims  []struct {
			ClaimID string `json:"claimId"`
			Subject string `json:"subject"`
		} `json:"claims"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if len(got.Claims) != 2 || got.Claims[0].Subject != got.FotonID || got.Claims[1].Subject != got.FotonID {
		t.Errorf("claims %+v about %s", got.Claims, got.FotonID)
	}
	if msg, want := r.Git(t, "log", "-1", "--format=%B"), "kton: checked the counts\n\nrationale of this step:\n  the audit asks"; msg != want {
		t.Errorf("message:\n%s\nwant:\n%s", msg, want)
	}

	// --heading heads the step; every claim is then a block.
	r.Write(t, "work/out.csv", "a\n3\n")
	if out, code := r.Cockpit(t, "publish", "--in", "data/in.csv", "--out", "work/out.csv", "--heading", "count again",
		"--claim", "describes", "--set", "value=counted twice", "--", "iq", "check"); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if msg, want := r.Git(t, "log", "-1", "--format=%B"), "kton: count again\n\ndescribes of this step:\n  counted twice"; msg != want {
		t.Errorf("message:\n%s\nwant:\n%s", msg, want)
	}
}
