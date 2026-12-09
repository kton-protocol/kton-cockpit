// Package pushmod is the module push (ADR-029, SPEC §12.7): one rule action, push.commit, that pushes exactly
// the commit a trusted claim names, from where the remote stands. It is how a checkout that commits without
// pushing (persist.share false) shares, and only when a listen rule asks. It brings no template and no word,
// has no command, and is usable only when claims.allowedModules names push. The core never imports it;
// cockpit/defaults does.
package pushmod

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/gitrange"
)

// Name is the module's name, as claims.allowedModules names it.
const Name = "push"

func init() {
	module.Register(module.Module{
		Name: Name,
		Actions: map[string]module.RuleAction{"commit": {
			Usage: "value <since>..<commit>, both full commit hashes (a rule's value range:FROM..TO, or range:@remote..@head resolved when the rule matches): push exactly that commit to the bound remote's branch, only while it is at since",
			Run:   pushCommit,
		}},
	})
}

// pushCommit is the action: the value is <since>..<commit>, two full commit hashes (gitrange.Hashes, the form a
// rule's range:FROM..TO joins), and the push is the core's PushCommit. It answers done, with what it pushed as Detail, or the refusal as its error.
func pushCommit(ctx context.Context, dir string, in module.ActionInput) (module.ActionResult, error) {
	since, commit, err := gitrange.Hashes(in.Value)
	if err != nil {
		return module.ActionResult{}, cockpit.Refuse("push.value", "SPEC §12.7", "the value is not <since>..<commit> of two full commit hashes: %v", err)
	}
	res, err := cockpit.New(cockpit.Start{Dir: dir}).PushCommit(ctx, since, commit)
	if err != nil {
		return module.ActionResult{}, err
	}
	return module.ActionResult{State: module.ActionDone, Detail: res}, nil
}
