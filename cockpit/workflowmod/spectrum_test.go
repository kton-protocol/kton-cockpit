package workflowmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

const nonmemImage = "oci://example.org/nonmem@sha256:4444444444444444444444444444444444444444444444444444444444444444"

// A reproduction with no normaliser named is judged through the one that comes with the environment
// class of the run being reproduced: the spectrum's normaliser, found in an installed package. Bytes
// that differ only where the normaliser strips reach L1, and the answer says where its via came
// from (SPEC §8.2).
func TestSay_ReproducesThroughTheNormaliserOfTheRunsEnvironment(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Reproduction.RequiredLevel = "L1"
	r.WriteConfig(t, raw)
	r.Use(t)
	ctx := context.Background()

	// Two applications of one normaliser: the recorded run's .lst and the re-run's, both to the
	// same normalised bytes. The first application stands for the potential (plankton takes a
	// normaliser foton id as well as its ref).
	recorded, rerun := "run 1\ntime: 10:00\nOFV 123.4\n", "run 1\ntime: 11:30\nOFV 123.4\n"
	apply := func(raw string) cockpit.PublishResult {
		r.Write(t, "norm/run.lst", raw)
		r.Write(t, "norm/run.norm", "run 1\nOFV 123.4\n")
		return mustPublish(t, cockpit.PublishRequest{Inputs: []string{"norm/run.lst"}, Outputs: []string{"norm/run.norm"},
			Cmd: "sh normalize-nonmem.sh norm/run.lst norm/run.norm", EnvRef: nonmemImage})
	}
	first := apply(recorded)
	apply(rerun)

	spec := ktonpkg.Spectrum{Spectrum: "nonmem-7.5", Normalizer: first.FotonID,
		Members: []ktonpkg.SpectrumMember{{Name: "THEO-101", Output: "sha256:" + strings.Repeat("7", 64)}}}
	class, err := spec.ID()
	if err != nil {
		t.Fatal(err)
	}
	installSpectrum(t, spec)

	r.Write(t, "data/model.ctl", "$PROBLEM theo\n")
	r.Write(t, "data/run.lst", recorded)
	subject := mustPublish(t, cockpit.PublishRequest{Inputs: []string{"data/model.ctl"}, Outputs: []string{"data/run.lst"},
		Cmd: "nmfe75 data/model.ctl data/run.lst", EnvRef: nonmemImage, Environment: class})
	r.Write(t, "data/rerun.lst", rerun)

	req := cockpit.SayRequest{Subject: subject.FotonID, Template: "reproduces",
		SubjectOutputHash: subject.OutputHashes["data/run.lst"], ReproducedOutput: "data/rerun.lst", ReproducedFotonID: subject.FotonID}

	// A reproduces template from before the normalizer field: the L1 claim would name no normaliser, which
	// a conforming reader rejects (kton SPEC §9), so say refuses it rather than sign it.
	tmpl := filepath.Join(config.Dir, "templates", "reproduces.json")
	current, err := os.ReadFile(filepath.Join(r.Root, tmpl))
	mustNil(t, err)
	r.Write(t, tmpl, `{"name": "reproduces", "target": "foton", "predicate": "https://kton.dev/v/reproduces",
  "fields": {"level": {"type": "enum", "required": true, "values": ["L0", "L1", "L2"]}, "reproducedBy": {"type": "ref", "required": true}}}`)
	_, err = cockpit.New(cockpit.Start{}).Say(ctx, req)
	if ref := (*cockpit.Refusal)(nil); !errors.As(err, &ref) || ref.Code != "reproduces.nonormalizer" {
		t.Fatalf("an L1 reproduction through a template with no normalizer field: want reproduces.nonormalizer, got %v", err)
	}
	r.Write(t, tmpl, string(current))

	out, err := cockpit.New(cockpit.Start{}).Say(ctx, req)
	if err != nil {
		t.Fatalf("say reproduces through the spectrum's normaliser: %v", err)
	}
	if out.Level != "L1" || out.Via != first.FotonID || !strings.HasPrefix(out.ViaFrom, "spectrum "+class) {
		t.Fatalf("want L1 via the spectrum's normaliser, got level %q via %q from %q", out.Level, out.Via, out.ViaFrom)
	}
	// The claim names the normaliser it was compared under (kton SPEC §9), and a reader takes it as well-formed.
	about, err := cockpit.New(cockpit.Start{}).Ask(ctx, cockpit.AskRequest{Query: "about", Ref: subject.FotonID})
	if err != nil {
		t.Fatal(err)
	}
	var signed bool
	for _, c := range about.Claims {
		if obj, _ := c.Object.(map[string]any); c.ID == out.ClaimID && obj["normalizer"] == first.FotonID {
			signed = true
		}
	}
	for _, rec := range about.Records {
		if rec.IllFormed != "" {
			t.Errorf("%s is flagged ill-formed: %s", rec.ID, rec.IllFormed)
		}
	}
	if !signed {
		t.Fatalf("the L1 claim %s does not name its normalizer %s: %+v", out.ClaimID, first.FotonID, about.Claims)
	}

	// Without the package, there is no normaliser for that class and the bytes differ.
	t.Run("without the spectrum", func(t *testing.T) {
		r2 := testrepo.New(t)
		r2.WriteConfig(t, raw)
		r2.Use(t)
		r2.Write(t, "data/model.ctl", "$PROBLEM theo\n")
		r2.Write(t, "data/run.lst", recorded)
		s := mustPublish(t, cockpit.PublishRequest{Inputs: []string{"data/model.ctl"}, Outputs: []string{"data/run.lst"},
			Cmd: "nmfe75 data/model.ctl data/run.lst", EnvRef: nonmemImage, Environment: class})
		r2.Write(t, "data/rerun.lst", rerun)
		_, err := cockpit.New(cockpit.Start{}).Say(ctx, cockpit.SayRequest{Subject: s.FotonID, Template: "reproduces",
			SubjectOutputHash: s.OutputHashes["data/run.lst"], ReproducedOutput: "data/rerun.lst", ReproducedFotonID: s.FotonID})
		if err == nil || !strings.Contains(err.Error(), "do not match") {
			t.Fatalf("with no spectrum installed, differing bytes must not reproduce: %v", err)
		}
	})
}

func mustPublish(t *testing.T, in cockpit.PublishRequest) cockpit.PublishResult {
	t.Helper()
	out, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), in)
	if err != nil {
		t.Fatalf("publish %s: %v", in.Cmd, err)
	}
	return *out
}

// installSpectrum builds a sealed tool package carrying spec and installs it into the current repo.
func installSpectrum(t *testing.T, spec ktonpkg.Spectrum) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	mustNil(t, err)
	dir := filepath.Join(t.TempDir(), "nonmem-spectrum")
	p, err := scope.Create(dir, "nonmem-spectrum", key, scope.Options{})
	mustNil(t, err)
	rev, err := p.NewRevision("v1")
	mustNil(t, err)
	mustNil(t, rev.SetProfile(scope.ProfileTool))
	raw, err := json.Marshal(spec)
	mustNil(t, err)
	h, err := p.PutBlob(raw)
	mustNil(t, err)
	sid, err := spec.ID()
	mustNil(t, err)
	_, err = rev.Claim(h, scope.PartOf, map[string]any{"value": map[string]any{"role": scope.RoleSpectrum, "spectrum": sid}})
	mustNil(t, err)
	_, err = rev.Seal()
	mustNil(t, err)
	if _, err := Install(context.Background(), cockpit.New(cockpit.Start{}), InstallRequest{Path: dir}); err != nil {
		t.Fatalf("install the spectrum package: %v", err)
	}
}

func mustNil(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
