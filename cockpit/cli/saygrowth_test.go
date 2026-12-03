package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gitmick/ktonpkg/scope"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// TestScale_SayGrowth times a say, and a batch of 200, as the repository's own history grows (coordination
// fc81aa89, MH 03.12.: "how does it look after 1 month, 1 year, 2 years"). The shape is a lane's: a package
// template said into the lane's scope, through the built binary, one process per call as a lane runs it.
// It measures, it does not judge: run it with COCKPIT_SAY_SCALE=1 (COCKPIT_SAY_SCALE_SIZES, default
// 200,1000,5000,20000 claims of history) and read the log; the slope per 1,000 claims is the number to watch.
// The history goes into the scope the lane says into; with COCKPIT_SAY_SCALE_SHAPE=rotated it goes into an
// earlier scope instead (a day scope closed before, coordination's PLAN-scope-rotation), so the say's own
// scope stays short and only the store as a whole grows.
func TestScale_SayGrowth(t *testing.T) {
	if os.Getenv("COCKPIT_SAY_SCALE") == "" {
		t.Skip("a timing run: set COCKPIT_SAY_SCALE=1")
	}
	sizes := []int{200, 1000, 5000, 20000}
	if s := os.Getenv("COCKPIT_SAY_SCALE_SIZES"); s != "" {
		sizes = nil
		for _, f := range strings.Split(s, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(f))
			if err != nil {
				t.Fatal(err)
			}
			sizes = append(sizes, n)
		}
	}
	const batch = 200
	r := laneRepo(t)
	cfg := r.Config(t)
	into := "lane"
	if os.Getenv("COCKPIT_SAY_SCALE_SHAPE") == "rotated" {
		into = "past"
	}

	held := 0
	type point struct {
		history     int
		say, batch_ time.Duration
	}
	var points []point
	for _, size := range sizes {
		if size > held {
			fillHistory(t, r, cfg, into, size-held)
			held = size
		}
		var says []time.Duration
		for i := 0; i < 3; i++ {
			says = append(says, timedSay(t, r, fmt.Sprintf("urn:scale:%d-%d", size, i)))
		}
		sort.Slice(says, func(i, j int) bool { return says[i] < says[j] })
		held += 3
		b := timedBatch(t, r, size, batch)
		held += batch
		points = append(points, point{size, says[1], b})
		t.Logf("history %6d claims: say %7.3f s (median of 3), batch of %d %7.2f s (%.1f ms a claim)",
			size, says[1].Seconds(), batch, b.Seconds(), b.Seconds()*1000/batch)
	}
	if len(points) > 1 {
		first, last := points[0], points[len(points)-1]
		k := float64(last.history-first.history) / 1000
		t.Logf("slope per 1,000 claims of history: say %+.3f s, batch of %d %+.2f s",
			(last.say-first.say).Seconds()/k, batch, (last.batch_-first.batch_).Seconds()/k)
	}
}

// laneRepo is a participant repository set up as a lane is: a package bringing the template, admitted, and
// a scope the lane says into.
func laneRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "templates", "requests.json"), []byte(`{"name": "requests", "target": "either",
  "predicate": "https://example.org/ln/requests", "fields": {"area": {"type": "string", "required": true},
  "title": {"type": "string", "required": true}, "text": {"type": "string", "required": true}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "lanes")
	if _, _, err := scope.BuildTemplates(pkg, "lanes", "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), cockpit.New(cockpit.Start{}), workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
	lane := r.SeedScope(t, "lane-scale")
	past := r.SeedScope(t, "lane-scale-yesterday")
	cfg := r.Config(t)
	raw := cfg.Raw
	raw.Claims.Scopes = map[string]string{"lane": lane, "past": past}
	r.WriteConfig(t, raw)
	commitAll(t, r.Root, "fixture: lane")
	return r
}

// fillHistory adds n claims of the lane's template to the scope named through the kernel's batch write, as many
// says before would have left them, and commits them.
func fillHistory(t *testing.T, r *testrepo.Repo, cfg *config.Config, name string, n int) {
	t.Helper()
	ctx := context.Background()
	b := binaries.New(cfg)
	lane := cfg.Raw.Claims.Scopes[name]
	head, ok := b.KernelHead(ctx, lane)
	if !ok {
		t.Fatal("no head for the lane scope")
	}
	s, err := b.NewClaimSigner()
	if err != nil {
		t.Fatal(err)
	}
	prev := head.Heads[0]
	envs := make([]core.Envelope, 0, n)
	for i := 0; i < n; i++ {
		env, id, err := s.Sign(ctx, fmt.Sprintf("urn:history:%d-%d", time.Now().UnixNano(), i), "requests",
			map[string]string{"area": "kton-cockpit", "title": fmt.Sprintf("history %d", i), "text": "a claim of the lane's past"},
			cfg.NektonKey, &binaries.Chain{Scope: lane, Prev: prev}, binaries.Expect{})
		if err != nil {
			t.Fatal(err)
		}
		envs = append(envs, env)
		prev = id
	}
	if _, err := b.AddClaims(envs); err != nil {
		t.Fatal(err)
	}
	commitAll(t, r.Root, fmt.Sprintf("history: %d claims", n))
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=fixture", "-c", "user.email=fixture@cockpit.local", "commit", "--quiet", "-m", msg}, {"push", "--quiet", "origin", "main"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func laneRequest(subject string, i int) map[string]any {
	return map[string]any{"subject": subject, "template": "requests", "scope": "lane",
		"fields": map[string]string{"area": "kton-cockpit", "title": fmt.Sprintf("now %d", i), "text": "said while timing"}}
}

func timedSay(t *testing.T, r *testrepo.Repo, subject string) time.Duration {
	t.Helper()
	req, _ := json.Marshal(laneRequest(subject, 0))
	cmd := r.CockpitCommand(t, "say", string(req))
	if os.Getenv("COCKPIT_SAY_SCALE_TRACE") != "" {
		cmd.Env = append(cmd.Env, "COCKPIT_TRACE=1")
	}
	start := time.Now()
	out, err := cmd.CombinedOutput()
	el := time.Since(start)
	if err != nil {
		t.Fatalf("say: %v\n%s", err, out)
	}
	if os.Getenv("COCKPIT_SAY_SCALE_TRACE") != "" {
		t.Logf("%s", out)
	}
	return el
}

func timedBatch(t *testing.T, r *testrepo.Repo, size, n int) time.Duration {
	t.Helper()
	var lines []string
	for i := 0; i < n; i++ {
		b, _ := json.Marshal(laneRequest(fmt.Sprintf("urn:scale:batch-%d-%d", size, i), i))
		lines = append(lines, string(b))
	}
	f := filepath.Join(t.TempDir(), "batch.jsonl")
	if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := r.CockpitCommand(t, "say", "--batch", f)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	el := time.Since(start)
	if err != nil {
		t.Fatalf("say --batch: %v\n%s", err, out)
	}
	return el
}

// The package templates are resolved once per call, not once per process: a package tampered with
// between two says refuses the second, as a say in a new process would, and the package put back is used
// again by the third (coordination fc81aa89).
func TestSay_APackageChangedBetweenCallsIsSeenByTheNext(t *testing.T) {
	r := laneRepo(t)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})
	say := func(i int) error {
		_, err := c.Say(ctx, cockpit.SayRequest{Subject: fmt.Sprintf("urn:example:%d", i), Template: "requests", Scope: "lane",
			Fields: map[string]string{"area": "kton-cockpit", "title": "t", "text": "x"}})
		return err
	}
	if err := say(1); err != nil {
		t.Fatal(err)
	}
	var blob string
	_ = filepath.WalkDir(filepath.Join(r.Root, ".kton", "packages"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && blob == "" && strings.Contains(p, string(filepath.Separator)+scope.BlobDir+string(filepath.Separator)) {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "example.org/ln/requests") {
				blob = p
			}
		}
		return nil
	})
	if blob == "" {
		t.Fatal("no template blob in the installed package")
	}
	good, err := os.ReadFile(blob)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, []byte(strings.Replace(string(good), "example.org", "evilxxx.org", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := say(2); err == nil {
		t.Fatal("a say after its package was tampered with signed with it")
	}
	if err := os.WriteFile(blob, good, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := say(3); err != nil {
		t.Fatalf("a say after the package was put back: %v", err)
	}
}
