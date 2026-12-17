package cockpit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// This package does not link the packages module (cockpit/workflowmod imports the cockpit, so a test here
// cannot), which is exactly a binary without it: what needs it refuses module.absent (ADR-015), and
// everything that reads or writes records still answers (PRINCIPLES.md, principle 1).

func absentPackages(err error) bool {
	var r *Refusal
	return errors.As(err, &r) && r.Code == "module.absent" && r.Clause == "ADR-015"
}

// ask {query: "ray"} and publish {kind: "ray"} are the ray module's aliases (ADR-036 section 6): without it
// they refuse module.absent naming the ray module.
func TestRayAbsent_TheRayAliasesRefuseModuleAbsent(t *testing.T) {
	ctx := context.Background()
	r := describesRepo(t)
	pub := publishOne(t, r)
	c := New(Start{})
	absentRay := func(err error) bool {
		var r *Refusal
		return errors.As(err, &r) && r.Code == "module.absent" && r.Clause == "ADR-036" && strings.Contains(r.Reason, "ray module")
	}
	if _, err := c.Ask(ctx, AskRequest{Query: "ray", Refs: []string{pub.FotonID}}); !absentRay(err) {
		t.Errorf("ask {query: ray}: want module.absent, got %v", err)
	}
	if _, err := c.Publish(ctx, PublishRequest{Kind: "ray", Ray: &RayPublish{Refs: []string{"data/out.csv"}, Dir: "packages/x"}}); !absentRay(err) {
		t.Errorf("publish {kind: ray}: want module.absent, got %v", err)
	}
}

func TestPackagesAbsent_RecordsAreStillReadAndWritten(t *testing.T) {
	ctx := context.Background()
	r := describesRepo(t)
	pub := publishOne(t, r)
	claim := sayValue(t, pub.FotonID, "describes", "a step")
	c := New(Start{})
	for _, in := range []AskRequest{
		{Query: "record", Ref: pub.FotonID},
		{Query: "about", Ref: pub.FotonID},
		{Query: "producer", Ref: "data/out.csv"},
		{Query: "feed"},
	} {
		out, err := c.Ask(ctx, in)
		if err != nil {
			t.Fatalf("ask %s without the packages module: %v", in.Query, err)
		}
		if in.Query == "about" && len(out.Claims) == 0 {
			t.Errorf("about answered nothing, want the claim %s", claim)
		}
	}
}

// A reproduction of a run that names an environment class asks the packages module for the class's
// normaliser. Without the module, a repository that has installed packages refuses module.absent rather
// than judge at another level; one without any falls back to reproduction.normalizer, and viaFrom says so.
func reproducesWithoutThePackagesModule(t *testing.T, installed bool) (*SayResult, error) {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Reproduction.RequiredLevel = "L1"
	r.WriteConfig(t, raw)
	r.Use(t)
	c := New(Start{})
	publish := func(in, out, cmd, class string) *PublishResult {
		res, err := c.Publish(context.Background(), PublishRequest{Inputs: []string{in}, Outputs: []string{out}, Cmd: cmd, EnvRef: nonmemImage, Environment: class})
		if err != nil {
			t.Fatalf("publish %s: %v", cmd, err)
		}
		return res
	}
	r.Write(t, "norm/run.lst", "run 1\ntime: 10:00\nOFV 1\n")
	r.Write(t, "norm/run.norm", "run 1\nOFV 1\n")
	norm := publish("norm/run.lst", "norm/run.norm", "sh normalize.sh norm/run.lst norm/run.norm", "")
	r.Write(t, "norm/run.lst", "run 1\ntime: 11:30\nOFV 1\n") // the same normaliser applied to the re-run's bytes
	publish("norm/run.lst", "norm/run.norm", "sh normalize.sh norm/run.lst norm/run.norm", "")
	raw.Reproduction.Normalizer = norm.FotonID
	r.WriteConfig(t, raw)
	r.Write(t, "data/model.ctl", "$PROBLEM x\n")
	r.Write(t, "data/run.lst", "run 1\ntime: 10:00\nOFV 1\n")
	subject := publish("data/model.ctl", "data/run.lst", "nmfe75 data/model.ctl data/run.lst", "sha256:"+strings.Repeat("5", 64))
	r.Write(t, "data/rerun.lst", "run 1\ntime: 11:30\nOFV 1\n")
	if installed {
		if err := os.MkdirAll(filepath.Join(r.Root, ".kton", "packages"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return c.Say(context.Background(), SayRequest{Subject: subject.FotonID, Template: "reproduces",
		SubjectOutputHash: subject.OutputHashes["data/run.lst"], ReproducedOutput: "data/rerun.lst", ReproducedFotonID: subject.FotonID})
}

func TestPackagesAbsent_SayFallsBackToTheConfiguredNormalizerWhenNothingIsInstalled(t *testing.T) {
	out, err := reproducesWithoutThePackagesModule(t, false)
	if err != nil {
		t.Fatalf("say reproduces: %v", err)
	}
	if out.Level != "L1" || out.ViaFrom != "reproduction.normalizer" {
		t.Errorf("want L1 via reproduction.normalizer, got %q via %q from %q", out.Level, out.Via, out.ViaFrom)
	}
}

func TestPackagesAbsent_SayRefusesWhereInstalledPackagesCouldCarryTheNormalizer(t *testing.T) {
	if _, err := reproducesWithoutThePackagesModule(t, true); !absentPackages(err) {
		t.Errorf("say reproduces with packages installed and no module: want module.absent, got %v", err)
	}
}
