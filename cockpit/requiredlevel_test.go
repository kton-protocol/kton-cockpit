package cockpit

import (
	"context"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// reproduction.requiredLevel is "L0" or "L1" (SPEC §8.2). Any other word is refused when the configuration
// is read: the say path restricts only on "L0", so "l0" or "L2" used to let every level through unnoticed.
func TestConfig_RequiredLevelIsL0OrL1(t *testing.T) {
	for _, level := range []string{"l0", "L2", "strict"} {
		r := testrepo.New(t)
		raw := testrepo.DefaultConfig()
		raw.Reproduction.RequiredLevel = level
		r.WriteConfig(t, raw)
		r.Use(t)
		result, _, err := Ask(context.Background(), nil, AskRequest{Query: "producer", Ref: unknownHash})
		if err != nil {
			t.Fatalf("%s: a Go error, not a refusal: %v", level, err)
		}
		if !result.IsError || !strings.Contains(errText(result), "reproduction.requiredLevel") {
			t.Errorf("%s: accepted, or refused without naming the key: %s", level, errText(result))
		}
	}
	for _, level := range []string{"L0", "L1", ""} {
		r := testrepo.New(t)
		raw := testrepo.DefaultConfig()
		raw.Reproduction.RequiredLevel = level
		r.WriteConfig(t, raw)
		r.Use(t)
		result, _, _ := Ask(context.Background(), nil, AskRequest{Query: "producer", Ref: unknownHash})
		if result.IsError && strings.Contains(errText(result), "requiredLevel") {
			t.Errorf("%q: refused: %s", level, errText(result))
		}
	}
}
