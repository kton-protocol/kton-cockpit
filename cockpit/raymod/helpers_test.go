package raymod

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

func refusalOf(t *testing.T, err error) *cockpit.Refusal {
	t.Helper()
	var r *cockpit.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("expected a *Refusal, got %T: %v", err, err)
	}
	return r
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// publishOne runs a real publish of one input and one output and returns its result.
func publishOne(t *testing.T, r *testrepo.Repo) *cockpit.PublishResult {
	t.Helper()
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/analyse.py", "print('deterministic')\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	out, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs:  []string{"data/in.csv", "data/analyse.py"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "python data/analyse.py data/in.csv > data/out.csv",
	})
	if err != nil {
		t.Fatalf("publish failed: %v", err)
	}
	return out
}

const unknownHash = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

// rayOn turns the ray module on in r and names the given words (extract, install, export) in verbs, as an
// operator would (ADR-036 sections 2 and 4): with sources nil by claims.allowedModules, which a later
// WriteConfig keeps; otherwise by a ray section listing them.
func rayOn(t *testing.T, r *testrepo.Repo, sources []string, words ...string) {
	t.Helper()
	raw := r.Config(t).Raw
	if raw.Verbs.Modules == nil {
		raw.Verbs.Modules = map[string]bool{}
	}
	for _, w := range words {
		raw.Verbs.Modules["ray."+w] = true
	}
	if sources == nil {
		raw.Claims.AllowedModules = append(raw.Claims.AllowedModules, "ray")
	}
	r.WriteConfig(t, raw)
	if sources != nil {
		setSection(t, r, "ray", map[string]any{"sources": sources})
	}
}

// setSection writes the top-level key name of r's configuration (nil value: removes it).
func setSection(t *testing.T, r *testrepo.Repo, name string, value any) {
	t.Helper()
	p := config.ConfigPath(r.Root)
	b, err := os.ReadFile(p)
	must(t, err)
	var all map[string]any
	must(t, json.Unmarshal(b, &all))
	if value == nil {
		delete(all, name)
	} else {
		all[name] = value
	}
	b, err = json.MarshalIndent(all, "", "  ")
	must(t, err)
	must(t, os.WriteFile(p, b, 0o644))
}
