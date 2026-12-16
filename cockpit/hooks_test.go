package cockpit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

// A binary that links neither the material nor the anchor module still says: a configuration that asks for
// neither is not refused, and the record is written (SPEC §11).
func TestRecordHooks_WithoutTheModulesSayWorksWhereNothingIsAsked(t *testing.T) {
	r, scope := scopedRepo(t)
	defer without()()
	if _, err := New(Start{}).Say(context.Background(), working("review", 1)); err != nil {
		t.Fatalf("say with no module linked and none asked for: %v", err)
	}
	if _, length, _ := r.ScopeHead(t, scope); length != 1 {
		t.Errorf("the claim is not stored: scope length %d", length)
	}
}

// Where the configuration asks for anchoring, evidence or the records push and the module is not linked, say, say
// batch and publish refuse with module.absent before anything is written, never skip it (SPEC §11, SPEC §12.1).
func TestRecordHooks_WhereTheConfigurationAsksForAMissingModuleIsModuleAbsent(t *testing.T) {
	for name, set := range map[string]func(*config.Raw){
		"anchor.enabled": func(c *config.Raw) { c.Anchor = config.Anchor{Enabled: true} },
		// mainline (ADR-034): this test binary does not link cockpit/mainlinemod
		"persist.records": func(c *config.Raw) { c.Persist.Records = &config.PersistRecords{} },
		"material.attach": func(c *config.Raw) {
			c.Material.Attach = []config.Attachment{{Scheme: "x509-cert", MediaType: "application/pkix-cert", File: "cert.der"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, scope := scopedRepo(t)
			raw := r.Config(t).Raw
			set(&raw)
			if err := os.WriteFile(filepath.Join(r.Root, "cert.der"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			r.WriteConfig(t, raw)
			defer without()()
			c := New(Start{})
			_, errSay := c.Say(context.Background(), working("review", 1))
			_, errBatch := c.SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{working("review", 2)}})
			_, errPublish := c.Publish(context.Background(), PublishRequest{})
			for what, err := range map[string]error{"say": errSay, "say batch": errBatch, "publish": errPublish} {
				var ref *Refusal
				if !errors.As(err, &ref) || ref.Code != "module.absent" {
					t.Errorf("%s: want module.absent, got %v", what, err)
					continue
				}
				if !strings.Contains(ref.Reason, "is not in this build") || !strings.Contains(ref.Reason, "cockpit build --with") {
					t.Errorf("%s: the reason does not say how a binary links the module: %s", what, ref.Reason)
				}
			}
			if _, length, _ := r.ScopeHead(t, scope); length != 0 {
				t.Errorf("a refused say wrote %d claim(s)", length)
			}
		})
	}
}

// without unlinks the modules, as a binary that links none has them, and returns the function that links them again.
func without() func() {
	m, a, p := recordhook.Register(recordhook.Material, nil), recordhook.Register(recordhook.Anchor, nil), recordhook.RegisterPersisted(nil)
	return func() {
		recordhook.Register(recordhook.Material, m)
		recordhook.Register(recordhook.Anchor, a)
		recordhook.RegisterPersisted(p)
	}
}

// A hook that returns a plain error, not a recordhook.Failure, refuses after the claim is stored and
// names what was stored; it never crashes serve or MCP (kton-review F1 on #305).
func TestRecordHooks_AHookWithAPlainErrorRefusesWithTheStoredFields(t *testing.T) {
	r, scope := scopedRepo(t)
	defer without()()
	prev := recordhook.Register(recordhook.Anchor, func(context.Context, *config.Config, *binaries.Runner, string, recordhook.Kind) (*recordhook.Result, error) {
		return nil, errors.New("plain")
	})
	defer recordhook.Register(recordhook.Anchor, prev)
	_, err := New(Start{}).Say(context.Background(), working("review", 1))
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != recordhook.Anchor {
		t.Fatalf("want a refusal coded %q, got %v", recordhook.Anchor, err)
	}
	if ref.Stored == nil {
		t.Errorf("the claim was stored before the hook ran; the refusal must say so: %+v", ref)
	}
	if _, length, _ := r.ScopeHead(t, scope); length != 1 {
		t.Errorf("scope length %d, want the stored claim", length)
	}
}
