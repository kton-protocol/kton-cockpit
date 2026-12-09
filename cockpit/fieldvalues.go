package cockpit

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// FieldValues are the string values each field has had in the claims of each predicate given: per
// predicate, per field, the distinct non-empty values, sorted. A claim counts as ask "by" on the predicate
// axis counts it, verified into a trust tier here (SPEC §9.1); a predicate whose ask would refuse is left
// out, as are fields no claim gave a string. It is what `cockpit say` offers as the values used so far.
//
// The configuration is loaded and the union opened once for all predicates (say's overview did one full
// read of every federation source per field of every template; cockpit-runtime, 76 s on ai1).
//
// Like Ask, it reads past a federation source it cannot read and names each such source in unread, once
// (SPEC §9.8): the values are those of the own registry and the sources it read.
func (c *Cockpit) FieldValues(ctx context.Context, predicates []string) (values map[string]map[string][]string, unread []binaries.UnreadSource, err error) {
	tr := trace.From(ctx)
	ctx, past := binaries.ReadPast(ctx)
	defer func() { unread = past() }()
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, nil, Refuse("binding", "SPEC §5", "%v", err)
	}
	if !cfg.Raw.Verbs.Ask {
		return nil, nil, Refuse("verb.disabled", "SPEC §6", "ask is disabled by this repo's cockpit.config.json")
	}
	tr.Mark("open (configuration)")
	r := c.reader(cfg)
	out := map[string]map[string][]string{}
	asked := map[string]bool{}
	for _, p := range predicates {
		if asked[p] || p == "" {
			continue
		}
		asked[p] = true
		// The first predicate's time includes opening the union, which its read does.
		start := time.Now()
		ans, err := askClaims(ctx, cfg, r, AskRequest{Query: "by", Axis: "predicate", Ref: p}, &AskFilter{})
		tr.Detail(p, time.Since(start))
		if err != nil {
			continue
		}
		seen := map[string]map[string]bool{}
		for _, cl := range ans.Claims {
			m, ok := cl.Object.(map[string]any)
			if !ok {
				continue
			}
			for f, v := range m {
				if s, ok := v.(string); ok && s != "" {
					if seen[f] == nil {
						seen[f] = map[string]bool{}
					}
					seen[f][s] = true
				}
			}
		}
		fields := map[string][]string{}
		for f, vs := range seen {
			fields[f] = slices.Sorted(maps.Keys(vs))
		}
		out[p] = fields
	}
	return out, nil, nil
}
