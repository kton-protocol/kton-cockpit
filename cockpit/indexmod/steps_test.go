package indexmod

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// The step words (ADR-037, accepted): packages/steps/ holds the sources, packages/steps@1/ the build sealed with the
// package key, which these tests install as the neutral package tests install theirs.

// stepsPredicates is every template of the package and the predicate it signs: the IRIs already signed are kept
// exactly, so old and new claims are one set (ADR-037 section 2).
var stepsPredicates = map[string]string{
	"based-on":        "https://kton.dev/v/pmx/based-on",
	"parent-step":     "https://kton.dev/v/pmx/parent-step",
	"final-model":     "https://kton.dev/v/pmx/final-model",
	"base-model":      "https://kton.dev/v/pmx/base-model",
	"key-step":        "https://kton.dev/v/pmx/key-step",
	"reference-model": "https://kton.dev/v/pmx/reference-model",
	"full-model":      "https://kton.dev/v/pmx/full-model",
	"describes":       "http://purl.org/dc/terms/description",
	"rationale":       "https://w3id.org/ep-plan#hasRationale",
	"reproduces":      "https://kton.dev/v/reproduces",
	"differs":         "https://kton.dev/v/pmx/differs",
	"reviews":         "https://kton.dev/v/pmx/reviews",
}

// sealedSteps is the shipped, sealed build packages/steps@1/ and its latest revision.
func sealedSteps(t *testing.T) (string, *scope.Revision) {
	t.Helper()
	dir := sealedNeutral(t, "steps")
	p, err := scope.Open(dir)
	need(t, err)
	if probs := p.Verify(); len(probs) > 0 {
		t.Fatalf("steps@1 fails ktonpkg's structural check: %v", probs)
	}
	rev, _, err := p.Sealed()
	need(t, err)
	return dir, rev
}

// The sealed build is a package that passes ktonpkg's check and brings every template and query as written;
// each template signs the predicate the list keeps, and the files name no IRI outside kton.dev and the
// standard vocabularies the core skeleton already signs under.
func TestStepsPackage_TheSourcesBuildAndKeepTheIRIsAlreadySigned(t *testing.T) {
	_, rev := sealedSteps(t)
	ts, err := rev.Templates()
	need(t, err)
	if len(ts) != len(stepsPredicates) {
		t.Errorf("steps brings %d templates, want %d: %v", len(ts), len(stepsPredicates), ts)
	}
	for name, want := range stepsPredicates {
		var tmpl struct{ Name, Predicate string }
		need(t, json.Unmarshal(ts[name], &tmpl))
		if tmpl.Name != name || tmpl.Predicate != want {
			t.Errorf("template %s: name %q predicate %q, want %s", name, tmpl.Name, tmpl.Predicate, want)
		}
	}
	qs, err := rev.Queries()
	need(t, err)
	if _, ok := qs["marks"]; !ok || len(qs) != 2 {
		t.Errorf("steps brings the queries %v, want marks and edges", qs)
	} else if _, ok := qs["edges"]; !ok {
		t.Errorf("steps brings no edges query")
	}

	allowed := []string{"https://kton.dev/", "http://www.w3.org/", "http://purl.org/dc/terms/", "https://w3id.org/ep-plan#"}
	iri := regexp.MustCompile(`(https?://[^\s"'<>)\]}]+|urn:[A-Za-z0-9:._-]+)`)
	root := neutralSource(t, "steps")
	need(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, "README.md") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range iri.FindAllString(string(b), -1) {
			ok := false
			for _, a := range allowed {
				ok = ok || strings.HasPrefix(m, a)
			}
			if !ok {
				t.Errorf("steps/%s names the IRI %s, outside %v", strings.TrimPrefix(p, root), m, allowed)
			}
		}
		return nil
	}))
}

// The templates the core skeleton and the recorder sign today are in the package byte for byte, so a template
// cannot read one way in a repository `cockpit init` made and another where the package is installed.
func TestStepsPackage_SharedTemplatesAreTheCoresAndTheRecordersByteForByte(t *testing.T) {
	src := filepath.Join(neutralSource(t, "steps"), "templates")
	for name, other := range map[string]string{
		"describes":  "../../cockpit/cli/skeleton/templates/describes.json",
		"rationale":  "../../cockpit/cli/skeleton/templates/rationale.json",
		"reproduces": "../../cockpit/cli/skeleton/templates/reproduces.json",
		"based-on":   "../../recorder/recordermod/templates/based-on.json",
	} {
		mine, err := os.ReadFile(filepath.Join(src, name+".json"))
		need(t, err)
		theirs, err := os.ReadFile(other)
		need(t, err)
		if string(mine) != string(theirs) {
			t.Errorf("packages/steps/templates/%s.json is not %s byte for byte", name, other)
		}
	}
}

// Installed beside the core skeleton, the package's describes, rationale and reproduces are not offered (one
// predicate, one template) and doctor names them; the skeleton's sign the same predicate. Where a repository
// holds no own describes, the package's signs. Every step word signs, and a required field is required.
func TestStepsPackage_InstallsBesideTheSkeletonAndSignsEveryStepWord(t *testing.T) {
	ctx := context.Background()
	dir, _ := sealedSteps(t)
	n := newNeutralRepo(t, "")
	need(t, os.Remove(filepath.Join(n.r.Root, ".kton", "templates", "rationale.json")))
	raw := n.r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes") // as `cockpit init` admits it
	n.r.WriteConfig(t, raw)
	if inst, err := workflowmod.Install(ctx, n.c, workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install steps --allow: %+v %v", inst, err)
	}
	clashes := strings.Join(binaries.New(n.r.Config(t)).TemplateClashes(), "\n")
	for _, name := range []string{"describes", "reproduces"} {
		if !strings.Contains(clashes, "the template "+name+" of the package steps") {
			t.Errorf("the package's %s beside the skeleton's: want it named as not offered, got %q", name, clashes)
		}
	}
	if strings.Contains(clashes, "rationale") {
		t.Errorf("the repository holds no rationale of its own: the package's is offered, got %q", clashes)
	}

	step := publishOne(t, n.r).FotonID
	n.say(t, "", "describes", step, map[string]string{"value": "fits the model"})
	n.say(t, "", "rationale", step, map[string]string{"value": "the residuals asked for it"})
	for _, c := range []struct {
		template string
		fields   map[string]string
	}{
		{"based-on", map[string]string{"based-on": step, "why": "same data"}},
		{"parent-step", map[string]string{"parent-step": step}},
		{"final-model", map[string]string{"value": "run 7"}},
		{"final-model", map[string]string{"cleared": "true"}},
		{"base-model", map[string]string{"value": "run 1", "why": "first that converged"}},
		{"key-step", map[string]string{"why": "covariate search"}},
		{"reference-model", map[string]string{"value": "run 3"}},
		{"full-model", map[string]string{"value": "run 5"}},
		// threads@1, installed here, also has a template named reviews: each is offered qualified.
		{"steps/reviews", map[string]string{"value": "checked"}},
		{"steps/reviews", map[string]string{"value": "checked", "why": "OFV and residuals as expected"}},
	} {
		n.say(t, "", c.template, step, c.fields)
	}
	var ref *cockpit.Refusal
	if _, err := n.c.Say(ctx, cockpit.SayRequest{Subject: step, Template: "reviews", Fields: map[string]string{"value": "checked"}}); !errors.As(err, &ref) ||
		ref.Code != "template.collision" || !strings.Contains(ref.Reason, "steps@") || !strings.Contains(ref.Reason, "threads@") {
		t.Errorf("say reviews with steps@1 and threads@1 allowed: want template.collision naming both, got %v", err)
	}
	for _, c := range []struct {
		template string
		fields   map[string]string
	}{
		{"based-on", map[string]string{"why": "no target"}},
		{"differs", map[string]string{"reproducedBy": step}},
		{"steps/reviews", map[string]string{"why": "no value"}},
	} {
		if _, err := n.c.Say(ctx, cockpit.SayRequest{Subject: step, Template: c.template, Fields: c.fields}); err == nil {
			t.Errorf("say %s without its required field: want it refused", c.template)
		}
	}
}

// Where steps@1 is the only package that brings reviews, the plain name is its: say reviews signs a review of the
// step under https://kton.dev/v/pmx/reviews, as a checkout that installs only steps@1 does (revision 2).
func TestStepsPackage_AloneItsReviewsIsThePlainName(t *testing.T) {
	ctx := context.Background()
	dir, _ := sealedSteps(t)
	r := testrepo.New(t)
	r.Use(t)
	c := cockpit.New(cockpit.Start{})
	if inst, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install steps --allow: %+v %v", inst, err)
	}
	step := publishOne(t, r).FotonID
	res, err := c.Say(ctx, cockpit.SayRequest{Subject: step, Template: "reviews", Fields: map[string]string{"value": "checked"}})
	if err != nil {
		t.Fatalf("say reviews: %v", err)
	}
	about, err := binaries.New(r.Config(t)).About(ctx, step)
	need(t, err)
	found := false
	for _, a := range about {
		found = found || (a.ID == res.ClaimID && a.Predicate == "https://kton.dev/v/pmx/reviews")
	}
	if !found {
		t.Errorf("the review %s is not about the step under https://kton.dev/v/pmx/reviews: %+v", res.ClaimID, about)
	}
}
