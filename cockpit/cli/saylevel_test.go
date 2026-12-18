package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// say prints a level only for a reproduction it measured: a claim with a field of its own named level
// prints no "level … (measured here, not stated)" line (SPEC §8.2).
func TestShellSay_ALevelFieldIsNotPrintedAsMeasured(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, filepath.Join(config.Dir, "templates", "grade.json"), `{"name": "grade", "target": "either",
  "predicate": "https://example.org/v/grade", "fields": {"level": {"type": "string", "required": true}}}`)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "grade")
	r.WriteConfig(t, raw)
	out, code := r.Cockpit(t, "say", "grade", "urn:example:item", "level=L1")
	if code != 0 {
		t.Fatalf("say grade: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "says     grade about urn:example:item") {
		t.Fatalf("want the grade claim said:\n%s", out)
	}
	if strings.Contains(out, "measured here") || strings.Contains(out, "level    ") {
		t.Fatalf("a field named level was printed as a measured reproduction level:\n%s", out)
	}
}
