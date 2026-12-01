//go:build docker

package cockpit

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// With the oxigraph index up, a say still reads the scope's head from the kernel's scope files and chains
// onto the right prev, and so it does once the daemon is gone: the index is not consulted (security round 11).
func TestSay_TheHeadComesFromTheKernelWhetherOrNotTheIndexIsUp(t *testing.T) {
	ours, _, scope := indexedScopedRepo(t)
	cfg := ours.Config(t)
	if _, err := oxigraph.Ensure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	pub := publishOne(t, ours)

	first, trace := sayTraced(t, pub.FotonID)
	if !strings.Contains(trace, "the scope's head (kernel, scope files)") || strings.Contains(trace, "(index)") {
		t.Fatalf("want the head read from the kernel's scope files:\n%s", trace)
	}
	if first.Chain.Prev != scope {
		t.Fatalf("the first claim chained onto %s, want the seed %s", first.Chain.Prev, scope)
	}
	second, trace := sayTraced(t, pub.FotonID)
	if !strings.Contains(trace, "the scope's head (kernel, scope files)") || strings.Contains(trace, "(index)") {
		t.Fatalf("want the head read from the kernel's scope files:\n%s", trace)
	}
	if second.Chain.Prev != first.ClaimID {
		t.Fatalf("the second claim chained onto %s, want the first, %s", second.Chain.Prev, first.ClaimID)
	}

	if err := oxigraph.Stop(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	third, trace := sayTraced(t, pub.FotonID)
	if !strings.Contains(trace, "(kernel, scope files)") {
		t.Fatalf("the daemon is stopped: want the kernel's scope files read all the same:\n%s", trace)
	}
	if third.Chain.Prev != second.ClaimID {
		t.Fatalf("after the fallback the claim chained onto %s, want %s", third.Chain.Prev, second.ClaimID)
	}
	if tip, length, branched := ours.ScopeHead(t, scope); tip != third.ClaimID || length != 3 || branched {
		t.Fatalf("tip %s length %d branched %v, want %s, 3, not branched", tip, length, branched, third.ClaimID)
	}
}

// kton-review: a teammate's registry (a federation source) gets a claim into the scope after the view
// was built. The next say of ours chains onto it, not onto our own last claim: the head read applied that
// registry's delta first, so the scope does not branch.
func TestSay_ATeammatesClaimSinceTheViewWasBuiltIsTheHeadWeChainOnto(t *testing.T) {
	ours, theirs, scope := indexedScopedRepo(t)
	cfg := ours.Config(t)
	if _, err := oxigraph.Ensure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	pub := publishOne(t, ours)

	first, trace := sayTraced(t, pub.FotonID) // builds the view
	if !strings.Contains(trace, "(kernel, scope files)") {
		t.Fatalf("want the head read from the kernel:\n%s", trace)
	}
	// The teammate says into the scope, onto our claim, in their registry.
	theirClaim := theirs.ChainClaimDirectly(t, pub.FotonID, scope, first.ClaimID, "theirs")
	// The head read is what a say chains onto (resolveChain); the say itself is not run, because a claim
	// chained onto a record only a source holds waits in our registry and the say's confirmation of it
	// (reads the own registry) says it did not register, with or without the index.
	chain, head, viaKernel, cerr := resolveChain(context.Background(), binaries.New(cfg), cfg, "review")
	if cerr != "" {
		t.Fatal(cerr)
	}
	if !viaKernel {
		t.Fatal("want the head read from the kernel's scope files")
	}
	if chain.Prev != theirClaim || head.Branched || head.ChainLength != 2 || !slices.Equal(head.Heads, []string{theirClaim}) {
		t.Fatalf("chained onto %s (heads %v, length %d, branched %v), want the teammate's %s (ours before it: %s)",
			chain.Prev, head.Heads, head.ChainLength, head.Branched, theirClaim, first.ClaimID)
	}
}

// The daemon is UP but the configured scope's seed is in no registry. The kernel's scope files do not know
// the scope either, so the say reads the union and refuses exactly as the union path does.
func TestSay_AScopeNoRegistryHoldsFallsBackToTheUnionWithTheDaemonUp(t *testing.T) {
	ours, _, _ := indexedScopedRepo(t)
	cfg := ours.Config(t)
	if _, err := oxigraph.Ensure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	pub := publishOne(t, ours)

	nobody := "sha256:" + strings.Repeat("ab", 32) // a seed no registry holds
	raw := cfg.Raw
	raw.Claims.Scopes = map[string]string{"review": nobody}
	ours.WriteConfig(t, raw)

	msg, trace := sayRefusedTraced(t, pub.FotonID)
	if !strings.Contains(msg, "cannot report its head") {
		t.Fatalf("want the union path's refusal:\n%s", msg)
	}
	if !strings.Contains(trace, "(reads the union)") {
		t.Fatalf("want the head read from the union:\n%s", trace)
	}
}

// indexUpdate runs a SPARQL update against the index daemon as any local user can: the daemon listens on
// 127.0.0.1 and asks for nothing.
func indexUpdate(t *testing.T, d *oxigraph.Daemon, update string) {
	t.Helper()
	resp, err := http.PostForm(d.URL+"/update", url.Values{"update": {update}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("the index refused the update: %s", resp.Status)
	}
}

// indexedFirstTwo says two claims into the scope with the daemon up, then has the index read them (an ask
// patches the view), and returns what the attacker needs: the daemon and the view's chain graph.
func indexedFirstTwo(t *testing.T) (ours *testrepo.Repo, pub PublishResult, scope string, first, second SayResult, d *oxigraph.Daemon, graph string) {
	t.Helper()
	ours, _, scope = indexedScopedRepo(t)
	cfg := ours.Config(t)
	var err error
	if d, err = oxigraph.Ensure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	pub = publishOne(t, ours)
	first, _ = sayTraced(t, pub.FotonID)
	second, _ = sayTraced(t, pub.FotonID)
	keys, err := binaries.TrustKeys(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oxigraph.Free(context.Background(), d, cfg, keys, `SELECT * WHERE { ?s ?p ?o } LIMIT 1`, oxigraph.DatasetClaims, time.Minute); err != nil {
		t.Fatal(err)
	}
	slot, err := oxigraph.SlotFor(context.Background(), cfg, keys)
	if err != nil {
		t.Fatal(err)
	}
	return ours, pub, scope, first, second, d, "urn:kton:view:" + slot + ":chain"
}

// indexHolds says whether the chain graph holds any triple about the claim.
func indexHolds(t *testing.T, d *oxigraph.Daemon, graph, claim string) bool {
	t.Helper()
	q := fmt.Sprintf(`ASK { GRAPH <%s> { <https://kton.dev/o/%s> ?p ?o } }`, graph, strings.TrimPrefix(claim, "sha256:"))
	resp, err := http.PostForm(d.URL+"/query", url.Values{"query": {q}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 512)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return strings.Contains(b.String(), "true")
}

// A2 (kton-review security round 11): any local user deletes the head's row from the index's chain graph.
// The next say chains onto the TRUE head, the claim just said, not onto the older one the index now
// reports: the scope does not fork.
func TestSay_AHeadRowDeletedFromTheIndexDoesNotForkTheScope(t *testing.T) {
	ours, pub, scope, first, second, d, graph := indexedFirstTwo(t)
	if !indexHolds(t, d, graph, second.ClaimID) {
		t.Fatalf("the premise: the view's chain graph should hold the head %s", second.ClaimID)
	}
	indexUpdate(t, d, fmt.Sprintf(`DELETE WHERE { GRAPH <%s> { <https://kton.dev/o/%s> ?p ?o } }`,
		graph, strings.TrimPrefix(second.ClaimID, "sha256:")))
	if indexHolds(t, d, graph, second.ClaimID) {
		t.Fatal("the premise: the head's row should be gone from the index")
	}

	third, trace := sayTraced(t, pub.FotonID)
	if third.Chain.Prev != second.ClaimID {
		t.Fatalf("the claim chained onto %s, want the true head %s (the older one is %s)", third.Chain.Prev, second.ClaimID, first.ClaimID)
	}
	if !strings.Contains(trace, "(kernel, scope files)") {
		t.Fatalf("want the head read from the kernel:\n%s", trace)
	}
	if tip, length, branched := ours.ScopeHead(t, scope); tip != third.ClaimID || length != 3 || branched {
		t.Fatalf("tip %s length %d branched %v, want %s, 3, not branched", tip, length, branched, third.ClaimID)
	}
}

// A1: any local user inserts a forged head row (a claim id nobody said) into the index's chain graph. A say
// ignores it and chains onto the true head: nothing is signed onto the fake id.
func TestSay_AForgedHeadRowInTheIndexIsNotSignedOnto(t *testing.T) {
	ours, pub, scope, _, second, d, graph := indexedFirstTwo(t)
	fake := strings.Repeat("cd", 32)
	indexUpdate(t, d, fmt.Sprintf(`INSERT DATA { GRAPH <%[1]s> {
  <https://kton.dev/o/%[2]s> <https://kton.dev/v/scope> <https://kton.dev/o/%[3]s> ;
                             <https://kton.dev/v/prev> <https://kton.dev/o/%[4]s> . } }`,
		graph, fake, strings.TrimPrefix(scope, "sha256:"), strings.TrimPrefix(second.ClaimID, "sha256:")))
	if !indexHolds(t, d, graph, "sha256:"+fake) {
		t.Fatal("the premise: the forged row should be in the index")
	}

	third, _ := sayTraced(t, pub.FotonID)
	if third.Chain.Prev == "sha256:"+fake {
		t.Fatalf("the say signed onto the forged head %s", fake)
	}
	if third.Chain.Prev != second.ClaimID {
		t.Fatalf("the claim chained onto %s, want the true head %s", third.Chain.Prev, second.ClaimID)
	}
	if tip, length, branched := ours.ScopeHead(t, scope); tip != third.ClaimID || length != 3 || branched {
		t.Fatalf("tip %s length %d branched %v, want %s, 3, not branched", tip, length, branched, third.ClaimID)
	}
}
