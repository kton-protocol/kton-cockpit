package cockpit

import (
	"context"
	"errors"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// preparePublishClaims checks a publish's claims about its foton as a batch's claims are checked (SPEC §7.9),
// before anything runs or is written: say must be on, each claim passes say's checks about a stand-in for the
// foton, a named scope must be one this repository knows, the default scope and every key are resolved and
// opened, and each claim is built (not signed). Nothing is written.
func preparePublishClaims(ctx context.Context, cfg *config.Config, r *binaries.Runner, claims []PublishClaim) ([]*preparedSay, batchReady, error) {
	if len(claims) == 0 {
		return nil, batchReady{}, nil
	}
	if !cfg.Raw.Verbs.Say {
		return nil, batchReady{}, Refuse("verb.disabled", "SPEC §6", "publish was given claims, and say is disabled by this repo's cockpit.config.json")
	}
	if len(claims) > maxBatch {
		return nil, batchReady{}, Refuse("argument", "SPEC §8.9", "a publish carries at most %d claims, this one %d", maxBatch, len(claims))
	}
	reqs := make([]SayRequest, len(claims))
	for i, c := range claims {
		reqs[i] = c.sayRequest(newFoton)
	}
	preps, err := prepareBatch(ctx, cfg, r, reqs)
	if err != nil {
		return nil, batchReady{}, err
	}
	for i, p := range preps {
		if p.in.Scope == "" {
			continue
		}
		keys := []string{p.signKey}
		if p.signKey != cfg.NektonKey {
			keys = append(keys, cfg.NektonKey)
		}
		if _, why := scopeNamed(ctx, r, cfg, p.in.Scope, keys...); why != "" {
			return nil, batchReady{}, atClaim(i, Refuse("scope.unknown", "", "%s", why))
		}
	}
	rd, err := readyBatch(ctx, cfg, r, preps)
	if err != nil {
		return nil, batchReady{}, err
	}
	// Each claim is built once about the stand-in, unsigned and unstored, so what only building finds (a
	// required field left out, a value the template refuses, a template that is not the one expected) refuses
	// the publish now and not after its foton is stored. The claim signed later differs only in its subject,
	// its time and its place in a scope.
	for i, p := range preps {
		_, err := rd.signer.Build(ctx, p.in.Subject, p.in.Template, p.sets, p.signKey, nil, p.expect)
		var changed *binaries.TemplateChanged
		var col *binaries.TemplateCollision
		switch {
		case errors.As(err, &changed):
			return nil, batchReady{}, atClaim(i, Refuse("template.changed", "SPEC §8", "%s", changed.Reason))
		case errors.As(err, &col):
			return nil, batchReady{}, atClaim(i, Refuse("template.collision", "SPEC §8.1", "%s", col.Reason))
		case err != nil:
			return nil, batchReady{}, atClaim(i, err) // as a batch answers it
		}
	}
	return preps, rd, nil
}

// withFoton is a refusal of a publish's claims once its foton is stored: the foton is named (Foton), and the
// reason says it is stored and where it was committed, so a caller says the claims again rather than publishing again.
func withFoton(err error, fotonID, revision string) error {
	where := ""
	if revision != "" {
		where = ", committed as " + revision
	}
	var ref *Refusal
	if !errors.As(err, &ref) {
		ref = &Refusal{Code: "kernel", Reason: err.Error()}
	}
	cp := *ref
	cp.Foton = fotonID
	cp.Reason = fmt.Sprintf("the foton %s is signed and stored%s; its claims: %s — say them about it (say --batch), do not publish again", fotonID, where, ref.Reason)
	return &cp
}
