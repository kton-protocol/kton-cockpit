package listenmod

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// Work registered with AfterPass runs after a pass that failed too, and the failed pass's error names the work
// that failed after it (SPEC §12.7).
func TestListen_AfterPassRunsAfterAFailedPassToo(t *testing.T) {
	freshAfterPass(t)
	r := testrepo.New(t)
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	seed := r.SeedScope(t, "rules")
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"rules": seed}
	raw.Listen.Rules = []string{"rules"}
	r.WriteConfig(t, raw)
	r.Use(t)
	installWords(t, c, false) // listen-rule without listen-ran: every pass refuses listen.template
	if _, err := c.Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:workflow:greet", Template: RuleTemplate,
		Scope: "rules", Fields: map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"}}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	AfterPass("sweep", time.Millisecond, func(context.Context) error { calls++; return errors.New("sweep broke") })
	var got error
	_ = Listen(context.Background(), c, ListenRequest{Once: true, PullEvery: -1}, func(_ *PassResult, err error) { got = err })
	if got == nil || refusal(t, got) != "listen.template" {
		t.Fatalf("want a pass refused with listen.template, got %v", got)
	}
	if calls != 1 {
		t.Fatalf("a failed pass called the work %d times, want 1", calls)
	}
	if !strings.Contains(got.Error(), "after the pass: sweep: sweep broke") {
		t.Fatalf("the failed pass error does not name the failed work: %v", got)
	}
}
