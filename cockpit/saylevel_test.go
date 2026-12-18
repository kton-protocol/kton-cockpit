package cockpit

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// gradeTemplate is a repository template with a field of its own named level, which is not a reproduction.
const gradeTemplate = `{"name": "grade", "target": "either", "predicate": "https://example.org/v/grade",
  "fields": {"level": {"type": "string", "required": true}}}`

// gradeRepo admits gradeTemplate.
func gradeRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Write(t, filepath.Join(config.Dir, "templates", "grade.json"), gradeTemplate)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "grade")
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

// The answer's level is the one say measured in a reproduction, never a field the caller gave: a claim
// whose template has a field named level is signed with it, and the answer carries no level (SPEC §8.2).
func TestSay_ALevelFieldOfAnotherTemplateIsNotTheReproductionLevel(t *testing.T) {
	gradeRepo(t)
	out, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:item", Template: "grade",
		Fields: map[string]string{"level": "L1"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.ClaimID == "" {
		t.Fatalf("want the grade claim signed: %+v", out)
	}
	if out.Level != "" {
		t.Fatalf("the answer's level is %q, taken from the claim's own field; want none, since nothing was reproduced", out.Level)
	}
}
