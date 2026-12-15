package cockpit

import (
	"context"
	"errors"
	"fmt"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
	"slices"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/show"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// SayBatchRequest is many claims said in one write (SPEC §8.9). Each is a SayRequest, with the same
// fields and the same checks as one say.
type SayBatchRequest struct {
	Claims []SayRequest `json:"claims" jsonschema:"the claims, in order; each is what say takes"`
	// UnlessSaid sets unlessSaid on every claim of the batch (SPEC §8.10).
	UnlessSaid bool `json:"unlessSaid,omitempty" jsonschema:"optional: unlessSaid for every claim: a claim this key already said in this repository's registry, and has not replaced, is not signed"`
}

// SayBatchResult answers a batch: the claims in the order asked.
type SayBatchResult struct {
	Claims []SayResult `json:"claims"`
	// Pending is set when the claims are signed and stored but their commit met the repository's lock
	// (store.busy): they exist, and the next write commits them. A caller must not say them again.
	Pending *Pending `json:"pending,omitempty"`
	// Repeated counts the claims unlessSaid found to say again what their signer said before and has not
	// replaced (SPEC §8.10), each with its repeatOf; Skipped those it did not sign, which are the same
	// claims.
	Repeated int `json:"repeated,omitempty"`
	Skipped  int `json:"skipped,omitempty"`
}

// maxBatch bounds one batch, so a mistaken caller cannot hold the claims lock without end.
const maxBatch = 100000

// SayBatch says many claims in one write: every claim is checked before any is signed, all are signed
// with the template set and keys read once, stored through one open of the store, committed once and
// confirmed once. Claims into one scope chain one after another in the order given, and replace:
// previous sees the earlier claims of the batch. A refusal names the claim (by its position, from 1)
// and nothing is written.
func (c *Cockpit) SayBatch(ctx context.Context, in SayBatchRequest) (*SayBatchResult, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, Refuse("binding", "SPEC §5", "%v", err)
	}
	if !cfg.Raw.Verbs.Say {
		return nil, Refuse("verb.disabled", "SPEC §6", "say is disabled by this repo's cockpit.config.json")
	}
	if err := recordhook.Preflight(cfg); err != nil {
		return nil, ModuleAbsentRefusal(err)
	}
	switch {
	case len(in.Claims) == 0:
		return nil, Refuse("argument", "SPEC §8.9", "a batch needs at least one claim")
	case len(in.Claims) > maxBatch:
		return nil, Refuse("argument", "SPEC §8.9", "a batch holds at most %d claims, this one %d: split it", maxBatch, len(in.Claims))
	}
	r := binaries.New(cfg)
	preps, err := prepareBatch(ctx, cfg, r, in.Claims)
	if err != nil {
		return nil, err
	}
	rd, err := readyBatch(ctx, cfg, r, preps)
	if err != nil {
		return nil, err
	}
	return sayBatch(ctx, cfg, r, preps, rd, in.UnlessSaid, nil)
}

// atClaim names the claim (by its position, from 1) a refusal of a batch is about.
func atClaim(i int, err error) error {
	var ref *Refusal
	if errors.As(err, &ref) {
		cp := *ref
		cp.Reason = fmt.Sprintf("claim %d: %s", i+1, ref.Reason)
		return &cp
	}
	return Refuse("kernel", "", "claim %d: %v", i+1, err)
}

// prepareBatch checks every claim of a batch, before anything is signed or read under the lock.
func prepareBatch(ctx context.Context, cfg *config.Config, r *binaries.Runner, claims []SayRequest) ([]*preparedSay, error) {
	preps := make([]*preparedSay, len(claims))
	for i, one := range claims {
		if one.Template == "reproduces" {
			return nil, atClaim(i, Refuse("argument", "SPEC §8.9", "reproduces runs a reproduction per claim and is said one at a time"))
		}
		p, err := prepareSay(ctx, cfg, r, one)
		if err != nil {
			return nil, atClaim(i, err)
		}
		preps[i] = p
	}
	return preps, nil
}

// batchReady is what a batch decides once its claims are checked and before it takes the lock: the default
// scope, and the signer with every key it signs with open.
type batchReady struct {
	dflt   DefaultScope
	signer *binaries.ClaimSigner
}

// readyBatch resolves the default scope, opens every key the batch signs with and builds the signer: each can
// refuse, and none writes anything.
func readyBatch(ctx context.Context, cfg *config.Config, r *binaries.Runner, preps []*preparedSay) (batchReady, error) {
	var rd batchReady
	var err error
	// A claim that names no scope goes into its branch's scope when the rule is on (ADR-031): the branch is
	// read once for the batch, and no branch refuses it before anything is signed.
	for _, p := range preps {
		if p.in.Scope == "" {
			if rd.dflt, err = DefaultScopeOf(ctx, cfg); err != nil {
				return rd, err
			}
			break
		}
	}
	// Every key the batch signs with is opened before the lock and before any claim is signed: one
	// passphrase question per key, and a wrong answer refuses the whole batch with nothing written.
	var signKeys []string
	for _, p := range preps {
		if !slices.Contains(signKeys, p.signKey) {
			signKeys = append(signKeys, p.signKey)
		}
	}
	if err := UnlockKeys(r, signKeys...); err != nil {
		return rd, err
	}
	if rd.signer, err = r.NewClaimSigner(); err != nil {
		return rd, Refuse("vocabulary", "SPEC §8.1", "%v", err)
	}
	return rd, nil
}

// batchCommit makes a batch's paths durable, said being the claims signed in the order asked: a batch's own
// commit (nil: "claims: N said in one batch"), or a publish's foton commit the claims join. It answers what
// persistStrictWarned and PendingIfBusy answer.
type batchCommit func(ctx context.Context, paths []string, said []saidText) (*Pending, string, error)

// sayBatch signs, stores, keeps, commits and confirms checked claims (SayBatch after its checks). commit nil
// commits them in a commit of their own.
func sayBatch(ctx context.Context, cfg *config.Config, r *binaries.Runner, preps []*preparedSay, rd batchReady,
	unlessSaid bool, commit batchCommit) (*SayBatchResult, error) {
	var err error
	in := SayBatchRequest{UnlessSaid: unlessSaid}
	at := atClaim
	dflt, signer := rd.dflt, rd.signer

	unlock, err := r.LockClaims()
	if err != nil {
		return nil, Refuse("store", "", "%v", err)
	}
	locked := true
	release := func() {
		if locked {
			locked = false
			unlock()
		}
	}
	defer release()

	// Each scope's head is read once; within the batch a scope's next claim chains onto the one before. A
	// name is resolved once per signing key (an installation's scope, and a branch's, follow the key that
	// signs), and claims of two names or keys that resolve to one scope chain in one line.
	type scopeState struct {
		chain  *binaries.Chain
		head   *binaries.ScopeHead
		said   bool // a claim of the batch went into it already
		length int  // the chain's length with the batch's claims so far
		seeded bool // the batch opened it (the default scope of its branch)
	}
	scopes := map[string]*scopeState{}         // by scope id
	scopeIDs := map[[2]string]string{}         // (name, signing key) to scope id
	scopeOfClaim := make([]string, len(preps)) // the scope id each claim joins, "" for none
	// The newest claim of the batch per (template, subject, signer), for replace: previous.
	ownInBatch := map[[3]string]string{}
	var envs []core.Envelope
	var signedAt []int // the position of each claim in envs
	out := &SayBatchResult{Claims: make([]SayResult, len(preps))}
	reps := newRepeats(ctx, r)
	// The repeat lookup runs only for a claim that asks for it (SPEC §8.10); the batch notes its own claims
	// for it only then.
	anyUnless := in.UnlessSaid
	for _, p := range preps {
		anyUnless = anyUnless || p.in.UnlessSaid
	}
	// The keys a head's signer is named by (headSignerOf), read once for the batch. A tier that cannot be read
	// verifies no signer: headSigner "".
	trusted, _ := binaries.TrustKeys(cfg, "")
	for i, p := range preps {
		var chain *binaries.Chain
		unless := p.in.UnlessSaid || in.UnlessSaid
		// A head that moved refuses the claim, but only once it is known to be no repeat: a retried batch
		// whose claims carry the expectHead of the first try is answered as repeats, not scope.moved
		// (SPEC §8.10). The repeat is found on the head the scope has; its statement key holds no prev.
		var moved error
		byDefault := p.in.Scope == "" && dflt.Name != ""
		if byDefault {
			p.in.Scope = dflt.Name
		}
		if p.in.Scope != "" {
			k := [2]string{p.in.Scope, p.signKey}
			if byDefault {
				k[0] = "\x00" + k[0] // the default's lookup, never a configured name's
			}
			id, seeded := scopeIDs[k], false
			if id == "" {
				var why string
				if byDefault {
					if id, seeded, err = findOrSeedScope(ctx, r, cfg, p.in.Scope, p.signKey); err != nil {
						return nil, at(i, err)
					}
				} else {
					keys := []string{p.signKey}
					if p.signKey != cfg.NektonKey {
						keys = append(keys, cfg.NektonKey)
					}
					if id, why = scopeNamed(ctx, r, cfg, p.in.Scope, keys...); why != "" {
						return nil, at(i, Refuse("scope.unknown", "", "%s", why))
					}
				}
				scopeIDs[k] = id
			}
			st := scopes[id]
			if st == nil {
				ch, head, _, cerr := chainOnto(ctx, r, id)
				if cerr != "" {
					return nil, at(i, Refuse("scope.unknown", "", "%s", cerr))
				}
				st = &scopeState{chain: ch, head: head, length: head.ChainLength}
				scopes[id] = st
			}
			st.seeded = st.seeded || seeded
			scopeOfClaim[i] = id
			if p.in.ExpectHead != "" {
				want, ok := core.NormalizeContentHash(p.in.ExpectHead)
				// The first claim of a scope in the batch names a head the scope has; each later one names the
				// claim of the batch before it, which is then the scope's only head.
				switch {
				case !ok:
					return nil, at(i, Refuse("argument", "SPEC §8.5", "expectHead is a claim id (sha256:<hex>), not %q", p.in.ExpectHead))
				case !st.said && !slices.Contains(st.head.Heads, want):
					moved = Refuse("scope.moved", "SPEC §8.5", "the head of scope %s is no longer %s but %s: read what was written since, then say again",
						p.in.Scope, want, strings.Join(st.head.Heads, ", "))
				case st.said && want != st.chain.Prev:
					moved = Refuse("scope.moved", "SPEC §8.5", "in this batch the head of scope %s is %s, the claim before, not %s",
						p.in.Scope, st.chain.Prev, want)
				default:
					st.chain.Prev = want
				}
			}
			if moved != nil && !unless {
				return nil, at(i, moved)
			}
			chain = &binaries.Chain{Scope: st.chain.Scope, Prev: st.chain.Prev}
		} else if p.in.ExpectHead != "" {
			return nil, at(i, Refuse("argument", "SPEC §8.5", "expectHead needs scope: it is a head of the scope the claim joins"))
		}

		sets := p.sets
		key := [3]string{p.in.Template, p.in.Subject, p.signKey}
		if sets["replaces"] == "" && signer.ReplacesPrevious(p.in.Template) {
			prev := ownInBatch[key]
			if prev == "" {
				if prev, err = previousOwn(ctx, cfg, r, p.in.Template, p.in.Subject, p.signKey); err != nil {
					return nil, at(i, Refuse("kernel", "", "finding the claim this one replaces: %v", err))
				}
			}
			if prev != "" {
				sets = cloneSets(sets)
				sets["replaces"] = prev
				out.Claims[i].Replaces = prev
			}
		}
		u, err := signer.Build(ctx, p.in.Subject, p.in.Template, sets, p.signKey, chain, p.expect)
		var changed *binaries.TemplateChanged
		if errors.As(err, &changed) {
			return nil, at(i, Refuse("template.changed", "SPEC §8", "%s", changed.Reason))
		} else if col := (*binaries.TemplateCollision)(nil); errors.As(err, &col) {
			return nil, at(i, Refuse("template.collision", "SPEC §8.1", "%s", col.Reason))
		} else if err != nil {
			return nil, at(i, err)
		}
		// unlessSaid: a repeat (SPEC §8.10), of a claim the store holds or of one the batch signed before this
		// one, is not signed: nothing of it is stored, its scope's head stays, and it replaces nothing.
		if unless {
			repeatOf, err := reps.of(u, p.in.Template, p.in.Subject, p.signKey)
			if err != nil {
				return nil, at(i, Refuse("kernel", "SPEC §8.10", "finding whether this key said the claim before: %v", err))
			}
			if repeatOf != "" {
				out.Repeated++
				out.Skipped++
				out.Claims[i] = SayResult{ClaimID: repeatOf, RepeatOf: repeatOf, Skipped: true, Confirmation: notSaidAgain(repeatOf),
					Subject: p.in.Subject, ResolvedFrom: p.resolvedFrom}
				continue
			}
		}
		if moved != nil {
			return nil, at(i, moved)
		}
		env, id, err := u.Sign()
		if err != nil {
			return nil, at(i, err)
		}
		if anyUnless {
			reps.signed(u, id, p.in.Template, p.in.Subject, p.signKey, sets["replaces"])
		}
		envs = append(envs, env)
		signedAt = append(signedAt, i)
		ownInBatch[key] = id
		if chain != nil {
			st := scopes[scopeOfClaim[i]]
			// Length is how many claims the scope held before this one, as say answers it.
			out.Claims[i].Chain = &ChainPosition{Scope: chain.Scope, Prev: chain.Prev, Length: st.length}
			if byDefault {
				// The batch's first claim in a scope it opened says so, once.
				out.Claims[i].Chain.Branch, out.Claims[i].Chain.Seeded = dflt.Branch, st.seeded && !st.said
			}
			if !st.said {
				// Who signed the head the batch chains onto, once per scope: later claims of the scope chain
				// onto the batch's own.
				var other bool
				out.Claims[i].Chain.HeadSigner, other = headSignerOf(st.head, chain.Scope, chain.Prev, p.signKey, trusted)
				if other {
					out.Claims[i].Chain.Warning = otherWriterWarning(p.in.Scope, chain.Prev, out.Claims[i].Chain.HeadSigner,
						declaredSignerOf(st.head, chain.Prev), "")
				}
			}
			st.chain.Prev, st.said = id, true
			st.length++
		}
		out.Claims[i].ClaimID, out.Claims[i].Subject, out.Claims[i].ResolvedFrom = id, p.in.Subject, p.resolvedFrom
	}

	// Every claim a repeat unlessSaid kept: nothing to store, commit or confirm (SPEC §8.10).
	if len(envs) == 0 {
		return out, nil
	}
	// Nothing is stored before this point. The store is append-only: a refusal from here on leaves the
	// claims before it stored, and says how many. ids, like envs, are the claims signed, without the
	// repeats unlessSaid kept.
	ids := make([]string, len(signedAt))
	for k, i := range signedAt {
		ids[k] = out.Claims[i].ClaimID
	}
	n, err := r.AddClaims(envs)
	release()
	var refused *binaries.AddRefused
	if errors.As(err, &refused) {
		scopeOf := make([]string, len(signedAt))
		for k, i := range signedAt {
			scopeOf[k] = scopeOfClaim[i]
		}
		return nil, batchRefusal(refused, scopeOf, ids, signedAt)
	} else if err != nil {
		var failed *binaries.AddFailed
		var some []string
		if errors.As(err, &failed) {
			for _, k := range failed.Stored {
				some = append(some, ids[k])
			}
		}
		if len(some) > 0 {
			return nil, refuseStored(some, nil, "kernel", "", "%v (%d claim(s) are stored, not committed)", err, n)
		}
		return nil, Refuse("kernel", "", "%v (%d claim(s) are stored, not committed)", err, n)
	}
	// From here on every claim is stored, and a refusal says so (SPEC §8.9). The rest runs to its end
	// whatever the caller cancels: stored claims are committed, never left half done (SPEC §6).
	stored := ids
	ctx = AfterStored(ctx)
	// Each claim carries what one say's claim carries: the configured evidence, and its anchor when the
	// repository anchors (kton-review A1 on #188), so no form of say is laxer than another (SPEC §6).
	for i := range out.Claims {
		if out.Claims[i].Skipped {
			continue
		}
		e, err := runHooks(ctx, cfg, r, out.Claims[i].ClaimID, recordhook.Claim)
		if err != nil {
			f := recordhook.FailureOf("hook", err)
			return nil, at(i, refuseStored(stored, nil, f.Code, f.Clause, "%v", err))
		}
		if e.RekorUUID != "" {
			out.Claims[i].RekorLogIndex, out.Claims[i].RekorUUID = e.RekorLogIndex, e.RekorUUID
		}
	}

	registryPaths := []string{config.Rel("nekton")}
	// The own registry, opened once for the whole batch after its claims and their evidence are stored: the
	// keeping of every claim's files and the read-back below read this one open (coordination fc81aa89: it
	// was opened once per claim).
	own, ownErr := r.OwnClaims()
	// Each signed claim's ref fields as given, looked up once for the batch: in the own registries through the
	// open above, and what they do not hold in the federation sources beside the commit and push (SPEC §8).
	refs := make([][]sayRef, len(preps))
	for i, p := range preps {
		if !out.Claims[i].Skipped {
			refs[i] = refsOf(r, p.in.Template, p.sets)
		}
	}
	refsFound := lookUpRefs(ctx, cfg, r, refs...)
	// Each claim's files kept with it, as say keeps one's (B11).
	if set, err := r.Templates(); err == nil {
		anyShared, anyRecord := false, false
		for i, p := range preps {
			if out.Claims[i].Skipped {
				continue
			}
			var paths []string
			want := map[string]string{}
			if p.resolvedFrom != "" {
				paths = append(paths, p.resolvedFrom)
				want[p.resolvedFrom] = p.in.Subject
			}
			paths = append(paths, fileFieldPaths(set, p.in.Template, p.sets)...)
			kept, shared := keepSigned(ctx, cfg, paths, want, signedHashes(own, out.Claims[i].ClaimID))
			out.Claims[i].Kept = kept
			anyShared = anyShared || shared
			anyRecord = recordKept(ctx, cfg, out.Claims[i].ClaimID, kept, want) || anyRecord
		}
		if anyShared || dirExists(cfg.BlobsDir) { // an earlier say's pending store too (kton-review F1 on #442)
			registryPaths = append(registryPaths, config.Rel("blobs"))
		}
		if anyRecord || dirExists(cfg.KeptDir) {
			registryPaths = append(registryPaths, config.Rel("kept"))
		}
	}
	if cfg.Raw.Union.Publish {
		written, uerr := show.WriteUnion(ctx, cfg)
		if uerr != nil {
			return nil, refuseStored(stored, nil, "union", "", "the claims were registered but publishing the union failed: %v", uerr)
		}
		registryPaths = append(registryPaths, written...)
	}
	said := make([]saidText, 0, len(signedAt))
	for _, i := range signedAt {
		said = append(said, saidText{Template: preps[i].in.Template, Subject: preps[i].in.Subject,
			Text: claimText(r, preps[i].in.Template, preps[i].in.Fields)})
	}
	if commit == nil {
		commit = func(ctx context.Context, paths []string, said []saidText) (*Pending, string, error) {
			_, warning, recordsPending, perr := persistStrictWarned(ctx, cfg, paths, batchMessage(len(said), said))
			pending, err := PendingIfBusy(perr, fmt.Sprintf("the %d claims", len(said)))
			if pending == nil && err == nil {
				pending = recordsPending // what the plankton branch still lacks (ADR-034)
			}
			return pending, warning, err
		}
	}
	pending, persistWarning, err := commit(ctx, registryPaths, said)
	if err != nil {
		return nil, refuseStored(stored, nil, StoreCode(err), "", "git commit/push of the claim registry failed: %v", err)
	}
	out.Pending = pending // store.busy, else what the plankton branch still lacks (ADR-034): commit answers which

	// Confirmed by querying them back, once per subject, as say does for one: in this repository's own
	// registry, where they were written, opened once (T12).
	if ownErr != nil {
		// Tried once more: a store that could not be opened before the commit is read back now or refused.
		if own, ownErr = r.OwnClaims(); ownErr != nil {
			return nil, refuseStored(stored, nil, "kernel", "", "the claims were recorded but this repository's claim registry cannot be read back: %v", ownErr)
		}
	}
	bySubject := map[string]map[string]bool{}
	waiting := map[int]string{} // claims the own registry holds deferred, by position, and the scope each waits in
	var waitingIDs []string
	for i := range out.Claims {
		if out.Claims[i].Skipped {
			continue
		}
		subj := out.Claims[i].Subject
		if bySubject[subj] == nil {
			claims, err := binaries.ClaimsAbout(own, subj)
			if err != nil {
				return nil, refuseStored(stored, nil, "kernel", "", "the claims were recorded but the confirmation query (nekton about) failed: %v", err)
			}
			bySubject[subj] = map[string]bool{}
			for _, cl := range claims {
				bySubject[subj][cl.ID] = true
			}
		}
		if bySubject[subj][out.Claims[i].ClaimID] {
			out.Claims[i].Confirmation = "registered: nekton reports " + out.Claims[i].ClaimID + " about " + subj
			continue
		}
		// A claim chained onto a predecessor only a federation source holds is held deferred by the own
		// registry, which waits for it (the same case as one say, SPEC §8.5): the union decides, below.
		if _, scope, ok := own.DeferredClaim(out.Claims[i].ClaimID); ok {
			waiting[i] = scope
			waitingIDs = append(waitingIDs, out.Claims[i].ClaimID)
			continue
		}
		return nil, refuseStored(slices.DeleteFunc(slices.Clone(stored), func(id string) bool { return id == out.Claims[i].ClaimID }), nil,
			"claim.not-registered", "", "claim %d (%s) was signed but nekton does not report it about %s, and the registry does not hold it deferred either — it did not register",
			i+1, out.Claims[i].ClaimID, subj)
	}
	if len(waitingIDs) > 0 {
		// The union is opened once for the whole batch, and only when some claim waits.
		held, uerr := binaries.New(cfg).UnionResolves(ctx, waitingIDs...)
		for i := range out.Claims {
			scope, ok := waiting[i]
			if !ok {
				continue
			}
			id := out.Claims[i].ClaimID
			if uerr != nil || !held[id] {
				why := "no registry of the federation holds it"
				if uerr != nil {
					why = fmt.Sprintf("the federation could not be read: %v", uerr)
				}
				return nil, refuseStored(stored, waitingIDs, "claim.unconfirmed", "SPEC §8.5", "claim %d (%s) was signed and is stored in this repository's registry, but it waits for its predecessor in scope %s and %s — it is not confirmed; it resolves once the federation is readable again",
					i+1, id, scope, why)
			}
			out.Claims[i].WaitingOn = scope
			if ch := out.Claims[i].Chain; ch != nil && ch.Warning != "" {
				var declared string
				if st := scopes[scopeOfClaim[i]]; st != nil {
					declared = declaredSignerOf(st.head, ch.Prev)
				}
				ch.Warning = otherWriterWarning(preps[i].in.Scope, ch.Prev, ch.HeadSigner, declared, scope)
			}
			out.Claims[i].Confirmation = fmt.Sprintf("registered: %s is held in this repository's registry waiting for its predecessor in scope %s, which the federation holds, and the union of the registries resolves it", id, scope)
		}
	}
	refsFound.wait()
	for i := range out.Claims {
		out.Claims[i].Warnings = refsFound.warnings(refs[i])
		if i == 0 && persistWarning != "" {
			// One write, one warning: on the batch's first claim.
			out.Claims[i].Warnings = append(out.Claims[i].Warnings, persistWarning)
		}
	}
	return out, nil
}

func cloneSets(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// batchRefusal says what a substrate refusal while storing a batch left behind. A claim of a scope
// after a refused one of that scope is stored but chains onto a claim the store does not hold, so it
// hangs: saying the refused claim again makes a new claim, which it does not chain onto. So the answer
// names the refused claims, the ones left hanging, and the ones stored and whole, and says to say the
// refused and the hanging ones again as a new batch, from the scope's current head (kton-review C1 on
// #189).
//
// scopeOf and ids are the claims stored, in the order stored; pos is each one's position in the batch
// (from 0), which the refusal names: a repeat unlessSaid kept is not among them (SPEC §8.10).
func batchRefusal(refused *binaries.AddRefused, scopeOf, ids []string, pos []int) error {
	isRefused := map[int]bool{}
	for _, x := range refused.Refused {
		isRefused[x.Index] = true
	}
	broken := map[string]bool{} // scopes with a refused claim so far
	var bad, hanging, hangingIDs, storedIDs []string
	whole := 0
	for i, scope := range scopeOf {
		if !isRefused[i] {
			storedIDs = append(storedIDs, ids[i])
		}
		switch {
		case isRefused[i]:
			bad = append(bad, fmt.Sprint(pos[i]+1))
			if scope != "" {
				broken[scope] = true
			}
		case scope != "" && broken[scope]:
			hanging = append(hanging, fmt.Sprint(pos[i]+1))
			hangingIDs = append(hangingIDs, ids[i])
		default:
			whole++
		}
	}
	reason := fmt.Sprintf("the store refused claim(s) %s, the first: %v", strings.Join(bad, ", "), refused.Refused[0].Err)
	if len(hanging) > 0 {
		reason += fmt.Sprintf("; claim(s) %s are stored but chain onto a refused claim and hang", strings.Join(hanging, ", "))
	}
	reason += fmt.Sprintf("; %d claim(s) are stored and whole, not committed yet (the next write commits them)", whole)
	if len(hanging) > 0 {
		reason += ". Say the refused and the hanging claims again, as a new batch from the scope's current head"
	} else {
		reason += ". Say the refused claims again"
	}
	err := Refuse("kernel", "SPEC §8.9", "%s", reason)
	var ref *Refusal
	if errors.As(err, &ref) {
		ref.Hanging, ref.Refused = hangingIDs, strings.Join(bad, ", ")
		ref.markStored(storedIDs, nil)
	}
	return err
}
