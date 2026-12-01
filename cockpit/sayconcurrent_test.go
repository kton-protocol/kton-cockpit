package cockpit

import (
	"context"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
	"os/exec"
	"sync"
	"testing"
)

// Claims said at the same time into one scope chain one after another: each takes the head the one
// before it wrote, so the scope keeps one head (qm-dev-provenance, 20.11.: five cockpit_say calls to
// one MCP process without waiting gave five claims on the same prev).
func TestScope_ConcurrentSaysChainOneAfterAnother(t *testing.T) {
	r, scope := scopedRepo(t)
	pub := publishOne(t, r)
	const n = 5
	var wg sync.WaitGroup
	errs := make([]string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, _, err := Say(context.Background(), nil, SayRequest{Subject: pub.FotonID, Template: "working-on",
				Scope: "review", Fields: map[string]string{"step": "analysis", "by-session": string(rune('a' + i))}})
			switch {
			case err != nil:
				errs[i] = err.Error()
			case res.IsError:
				errs[i] = errText(res)
			}
		}(i)
	}
	wg.Wait()
	for i, e := range errs {
		if e != "" {
			t.Errorf("say %d: %s", i, e)
		}
	}
	if _, length, branched := r.ScopeHead(t, scope); branched || length != n {
		t.Errorf("concurrent says: want one chain of %d, got length %d, branched %v", n, length, branched)
	}
}

// The same across processes that do not share a temp directory (sandboxed sessions, PrivateTmp,
// containers): the lock is the checkout's own, not the temp directory's (kton-review X1 on #183).
func TestScope_ConcurrentSayProcessesWithTheirOwnTempDirChainOneAfterAnother(t *testing.T) {
	r, scope := scopedRepo(t)
	pub := publishOne(t, r)
	r.Cockpit(t, "--version") // builds the binary once, before the processes race to
	const n = 5
	var wg sync.WaitGroup
	outs := make([]string, n)
	codes := make([]int, n)
	for i := 0; i < n; i++ {
		cmd := r.CockpitCommand(t, "say", "working-on", pub.FotonID, "step=analysis", "by-session=p"+string(rune('a'+i)), "--scope", "review")
		cmd.Env = append(cmd.Env, "TMPDIR="+t.TempDir())
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out, err := cmd.CombinedOutput()
			outs[i] = string(out)
			if ee, ok := err.(*exec.ExitError); ok {
				codes[i] = ee.ExitCode()
			} else if err != nil {
				codes[i] = -1
			}
		}(i)
	}
	wg.Wait()
	for i := range outs {
		if codes[i] != 0 {
			t.Errorf("say process %d (exit %d):\n%s", i, codes[i], outs[i])
		}
	}
	if _, length, branched := r.ScopeHead(t, scope); branched || length != n {
		t.Errorf("concurrent say processes: want one chain of %d, got length %d, branched %v", n, length, branched)
	}
}

// A seal writes into the parent scope as say does, so seals and says into the parent at the same time
// chain one after another there too (kton-review M1, T18 on #183).
func TestScope_ConcurrentSealsAndSaysKeepTheParentUnbranched(t *testing.T) {
	r := testrepo.New(t)
	parent := r.SeedScope(t, "lab-commons")
	child := r.SeedScopeUnder(t, "review-2026-09", parent)
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = map[string]string{"commons": parent, "review": child}
	r.WriteConfig(t, raw)
	r.Use(t)
	pub := publishOne(t, r)
	sayInScope(t, pub.FotonID, "review")
	r.Cockpit(t, "--version") // builds the binary once, before the processes race to

	var cmds []*exec.Cmd
	for i := 0; i < 3; i++ {
		cmds = append(cmds, r.CockpitCommand(t, "scope", "seal", "review"))
		cmds = append(cmds, r.CockpitCommand(t, "say", "working-on", pub.FotonID, "step=analysis", "by-session=c"+string(rune('a'+i)), "--scope", "commons"))
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	outs := make([]string, len(cmds))
	fails := make([]bool, len(cmds))
	for i, cmd := range cmds {
		wg.Add(1)
		go func(i int, cmd *exec.Cmd) {
			defer wg.Done()
			<-start
			out, err := cmd.CombinedOutput()
			outs[i], fails[i] = string(out), err != nil
		}(i, cmd)
	}
	close(start)
	wg.Wait()
	for i := range cmds {
		if fails[i] {
			t.Errorf("%v:\n%s", cmds[i].Args[1:], outs[i])
		}
	}
	if _, length, branched := r.ScopeHead(t, parent); branched || length != len(cmds) {
		t.Errorf("seals and says into the parent at once: want one chain of %d, got length %d, branched %v", len(cmds), length, branched)
	}
}
