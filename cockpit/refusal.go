package cockpit

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

// Refusal is the cockpit declining to act, with a reason. It is returned as an error.
//
// Code is stable and meant for programs: a caller in Go, R or TypeScript branches on it rather than
// on the wording of Reason, which is meant for people and may be improved. Clause names the part of
// the specification the refusal enforces, when there is one ("SPEC §7.3"); it is empty for a failure
// underneath the cockpit — a kernel call, a commit — that the cockpit reports rather than decides.
//
// The codes in use:
//
//	binding                   the repository is not the one this configuration belongs to (SPEC §5)
//	binding.branch-mismatch   repo.branch names another branch than the one checked out, or HEAD is detached;
//	                          branch: {written, checkout} says which, checkout "" when detached (SPEC §5.2)
//	verb.disabled             the configuration turns this verb off (SPEC §6)
//	argument                  the request is incomplete, contradictory or names an unknown query
//	path.denied               publish would touch a path it never touches (SPEC §7.3)
//	env-ref                   the named execution environment is malformed or contradicts the run (SPEC §7.5)
//	execution.not-configured  the request needs a run this repository does not do (SPEC §10)
//	execution.failed          the command failed in its container (SPEC §10)
//	execution.no-output       the run did not produce what was declared (SPEC §10)
//	output-dir.not-empty      outputDir held files before the run (SPEC §10)
//	corpus.uncorroborated     a basis lacks the reproductions this repository requires (SPEC §8.4)
//	template.not-allowed      the claim template is outside the configured ceiling (SPEC §8.1)
//	template.collision        two allowed packages bring the template name; neither is offered under it (SPEC §8.1)
//	query.collision           two allowed packages bring the query name; neither is offered under it (SPEC §8.1)
//	reproduction.not-met      the reproduction precondition failed (SPEC §8.2)
//	reproduces.norecord       a run folder's RUN.md names no record it reproduces (ReproducesFromRun, SPEC §8.2)
//	reproduces.nomatch        no output of the run folder has bytes the record it reproduces names, and no differs claim can be filled (ReproducesFromRun, SPEC §8.2)
//	reproduces.nonormalizer   a reproduction reached L1 and no normaliser is known, or the reproduces template has no normalizer field (SPEC §8.2)
//	run.unrecorded            a run folder has not run, or no record of its own run made its outputs (RunFoton)
//	scope.unknown             the claim scope is not configured or not ingested
//	filter.invalid            an ask filter names something that does not exist (SPEC §9.2)
//	scope                     a scope could not be read or judged (SPEC §9.6)
//	module.off                a linked module is off in this repository; the reason names the configuration line that turns it on (SPEC §6.4)
//	module.absent             the configuration admits packages or modules and this binary links no module that brings their templates (SPEC §8.1), or a word needs the index module and this binary does not link it (ADR-012); the reason names the presets that hold the module and `cockpit build --with` (ADR-033 section 7, SPEC §5.8)
//	identity.as               the request names an identity this checkout has no key for, or not a key name (SPEC §8.7, SPEC §12.8)
//	identity.locked           the signing key is encrypted and no passphrase was given, or it was wrong (ADR-021)
//	claim.not-registered      a signed claim is not in this repository's registry when queried back
//	claim.unconfirmed         the registry holds the claim, but the federation could not confirm it (SPEC §8.5)
//	push.unsupported, push.value, push.commit, push.range, push.moved, push.rejected
//	                          PushCommit (the action push.commit) declined to push one commit (SPEC §12.7, ADR-029)
//	foton.unknown             no foton of that id is in what this repository could read of its union; the reason names each source it could not read (SPEC §12.3)
//	trust.untrusted           the record is signed by no key of the trust tiers; the reason names the signer and the trust command (SPEC §12.3)
//	fetch.unverified          no locator of a file yields bytes that hash to the record (SPEC §12.3)
//	fetch.exists              a fetch would replace a different file the caller did not name (SPEC §12.3)
//	status.unsupported        the backend cannot say what its store holds of a path (SPEC §12.1)
//	material, anchor, union   attaching evidence, anchoring or publishing the union failed
//	kernel, store, io         a kernel call, the backend's commit/push, or the file system failed
//
// Not a refusal, but a code of the same kind: source.unreadable names a federation source an answer read
// past because it could not be read (AskResult.UnreadSources, Foton.UnreadSources, SPEC §9.8).
//
// Stored, Waiting, Hanging and Refused are set only by a refusal that came AFTER a claim was stored
// (SPEC §6): a refusal with none of them set means nothing was stored, and a caller may say again.
// With one set, the claim is in this repository's registry, and saying it again would make a
// duplicate or a fork.
type Refusal struct {
	Code   string `json:"code"`
	Clause string `json:"clause,omitempty"`
	Reason string `json:"reason"`
	// Stored are the ids of the claims that ARE stored in this repository's registry.
	Stored []string `json:"stored,omitempty"`
	// Waiting are the stored claims the registry holds waiting (deferred): the predecessor or seed
	// they chain onto is not resolvable here now. Known only where the refusal read the registry.
	Waiting []string `json:"waiting,omitempty"`
	// Hanging (a batch) are the stored claims that chain onto a claim the substrate refused.
	Hanging []string `json:"hanging,omitempty"`
	// Refused (a batch) is the claim, by its position from 1, the substrate refused while storing.
	Refused string `json:"refused,omitempty"`
	// Branch is set by binding.branch-mismatch: the branch the configuration names (written) and the
	// one checked out (checkout, "" on a detached HEAD), for a frontend to show without reading Reason.
	Branch *backend.BranchMismatch `json:"branch,omitempty"`
	// Foton is set by a publish whose claims about its foton were refused after the foton was stored
	// (SPEC §7.9): that foton is stored and committed (or pending); publish it again and it is the same record.
	Foton string `json:"foton,omitempty"`
}

// refuseStored is refuse for a refusal after the claims were stored: it sets Stored and says them in
// the reason too, so a text reader (the command line, an MCP tool error) sees what is stored.
func refuseStored(stored, waiting []string, code, clause, format string, args ...any) error {
	err := Refuse(code, clause, format, args...)
	var r *Refusal
	if errors.As(err, &r) {
		r.markStored(stored, waiting)
	}
	return err
}

// markStored sets the stored fields and appends them to the reason (ids are hashes, safe to print).
func (r *Refusal) markStored(stored, waiting []string) {
	r.Stored, r.Waiting = stored, waiting
	r.noteStored()
}

func (r *Refusal) noteStored() {
	if len(r.Stored) == 0 {
		return
	}
	r.Reason += "; stored in this repository's registry (do not say again): " + strings.Join(r.Stored, ", ")
	if len(r.Waiting) > 0 {
		r.Reason += "; waiting: " + strings.Join(r.Waiting, ", ")
	}
	if len(r.Hanging) > 0 {
		r.Reason += "; hanging: " + strings.Join(r.Hanging, ", ")
	}
}

// Error is the reason alone, exactly as a person reads it.
func (r *Refusal) Error() string { return r.Reason }

// Refuse is the refusal the core and its modules return: a locked key is identity.locked and a missing
// module module.absent wherever it surfaced.
func Refuse(code, clause, format string, args ...any) error {
	// A key that is locked is identity.locked wherever it surfaced, whatever the call that wanted it
	// meant to report (a kernel call, a scope's seed): the caller names no code for it, and the
	// program that reads codes needs one answer (ADR-021).
	for _, a := range args {
		if err, ok := a.(error); ok {
			if r := LockedRefusal(err); r != nil {
				return r
			}
			if r := ModuleAbsentRefusal(err); r != nil {
				return r
			}
			if r := BranchRefusal(err, fmt.Sprintf(format, args...)); r != nil {
				return r
			}
		}
	}
	return &Refusal{Code: code, Clause: clause, Reason: fmt.Sprintf(format, args...)}
}

// LockedRefusal is the identity.locked refusal for an error that holds a locked key (an encrypted
// signing key without its passphrase, or with a wrong one), nil for any other error. The reason names
// the key file, its keyid and the ways to unlock it; it never holds a passphrase.
func LockedRefusal(err error) *Refusal {
	var l *keyload.LockedError
	if errors.As(err, &l) {
		return &Refusal{Code: "identity.locked", Clause: "ADR-021", Reason: l.Error()}
	}
	return nil
}

// ModuleAbsentRefusal is the module.absent refusal for an error that says the configuration admits packages
// or modules while this binary links no module that brings their templates, nil for any other error. A
// binary gets the packages module by importing cockpit/defaults (SPEC §8.1). A record hook's refusal before
// anything is written is answered with its own code: module.absent, or records.unsupported (persist.records in a
// backend without a second ref, SPEC §12.1).
func ModuleAbsentRefusal(err error) *Refusal {
	var a *binaries.ModuleAbsentError
	if errors.As(err, &a) {
		return &Refusal{Code: "module.absent", Clause: "SPEC §8.1", Reason: a.Error()}
	}
	var m *recordhook.Failure
	if errors.As(err, &m) && (m.Code == "module.absent" || m.Code == "records.unsupported") {
		return &Refusal{Code: m.Code, Clause: m.Clause, Reason: m.Error()}
	}
	return nil
}

// BranchRefusal is the binding.branch-mismatch refusal for an error that holds a backend.BranchMismatch
// (repo.branch names a branch that is not checked out), nil for any other error. reason is the text
// the caller would have refused with, so the wording stays what it was; the branches are in Branch.
func BranchRefusal(err error, reason string) *Refusal {
	var b *backend.BranchMismatch
	if !errors.As(err, &b) {
		return nil
	}
	return &Refusal{Code: "binding.branch-mismatch", Clause: "SPEC §5.2", Reason: reason,
		Branch: &backend.BranchMismatch{Written: b.Written, Checkout: b.Checkout}}
}

// BindingRefusal is the refusal for a configuration that failed to load or bind: binding.branch-mismatch
// when the checkout is on another branch than repo.branch, else binding (SPEC §5). The reason is err's text.
func BindingRefusal(err error) *Refusal {
	if r := BranchRefusal(err, err.Error()); r != nil {
		return r
	}
	return &Refusal{Code: "binding", Clause: "SPEC §5", Reason: err.Error()}
}

// UnlockKeys opens the signing keys a call will need before it takes a lock, starts a child or writes
// anything: a person is asked once, at the start, and a missing or wrong passphrase refuses the call
// before any step has run (ADR-021 section 4). The keys stay open in r for the rest of the call.
func UnlockKeys(r *binaries.Runner, paths ...string) error {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := r.SigningKey(p); err != nil {
			// Only a locked key is refused here. A key that is missing or malformed is reported by
			// the call that signs with it, as it always was.
			if lr := LockedRefusal(err); lr != nil {
				return lr
			}
		}
	}
	return nil
}

// storeCode is the refusal code for a failed write to the store: store.busy when another git held
// the repository's lock past the wait, so a caller can try again, else store (SPEC §12.1).
func StoreCode(err error) string {
	if errors.Is(err, gitops.ErrBusy) {
		return "store.busy"
	}
	return "store"
}

// Pending is a write that is done but not yet committed: the record is signed and stored, and only
// the git commit met another git's lock past the wait. It is not refused, since the record exists
// and a retry would sign a second one (kton-review B1 on #152); the next write commits it with its own.
type Pending struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// PendingIfBusy turns a store.busy after signing into Pending; any other error stays an error.
func PendingIfBusy(err error, what string) (*Pending, error) {
	if err == nil || !errors.Is(err, gitops.ErrBusy) {
		return nil, err
	}
	return &Pending{Code: "store.busy", Reason: what + " is signed and stored, but not committed: another git held the repository's lock. The next write commits it; do not sign it again."}, nil
}
