package pushmod

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The action's value is <since>..<commit>, split at the first "..": anything else is refused push.value
// before any repository is read (ADR-029 item 4).
func TestPush_TheValueIsSinceDotDotCommit(t *testing.T) {
	for _, v := range []string{"", "abc", "..abc", "abc..", "a..b..c", "main..HEAD", strings.Repeat("a", 40) + ".." + strings.Repeat("b", 12), strings.Repeat("a", 40) + ".." + strings.Repeat("b", 64)} {
		_, err := pushCommit(context.Background(), t.TempDir(), module.ActionInput{Value: v})
		var r *cockpit.Refusal
		if !errors.As(err, &r) || r.Code != "push.value" {
			t.Errorf("%q: want push.value, got %v", v, err)
		}
	}
	if a, m, ok := module.LookupAction("push.commit"); !ok || m.Name != Name || a.Run == nil || len(m.Commands) != 0 || m.Words != nil {
		t.Error("want the module push with the action commit, and no command and no words")
	}
}
