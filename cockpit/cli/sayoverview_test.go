package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// overviewOut runs the say overview in process and returns what it printed. The output is read while
// it is written: an overview larger than a pipe's buffer would otherwise never finish.
func overviewOut(t testing.TB, cfg *config.Config) string {
	t.Helper()
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string)
	go func() {
		b, _ := io.ReadAll(rd)
		got <- string(b)
	}()
	orig := os.Stdout
	os.Stdout = wr
	sayOverview(context.Background(), cfg)
	os.Stdout = orig
	if err := wr.Close(); err != nil {
		t.Fatal(err)
	}
	return <-got
}

// manyFieldTemplates writes n templates of four string fields each into r and allows them, with the
// repository's own working-on; their names are returned.
func manyFieldTemplates(t *testing.T, r *testrepo.Repo, n int) []string {
	t.Helper()
	var names []string
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("t%02d", i)
		r.Write(t, filepath.Join(config.Dir, "templates", name+".json"), fmt.Sprintf(`{
  "name": %q,
  "target": "either",
  "predicate": "https://example.org/v/%s",
  "fields": {"f0": {"type": "string"}, "f1": {"type": "string"}, "f2": {"type": "string"}, "f3": {"type": "string"}}
}
`, name, name))
		names = append(names, name)
	}
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, names...)
	r.WriteConfig(t, raw)
	return names
}

// The overview reads the union once, however many templates and fields it lists: it was one full read
// of every federation source per field of every template (76 s on ai1 with ~11,000 claims;
// cockpit-runtime). The values it offers are the same.
func TestSayOverview_ReadsTheUnionOnceForEveryField(t *testing.T) {
	r := testrepo.NewLocal(t)
	r.Use(t)
	manyFieldTemplates(t, r, 3)
	r.Write(t, "work/out.csv", "a\n2\n")
	for _, step := range []string{"cleaning", "checking"} {
		if out, code := r.Cockpit(t, "say", "working-on", "work/out.csv", "step="+step); code != 0 {
			t.Fatalf("say step=%s exited %d:\n%s", step, code, out)
		}
	}
	if out, code := r.Cockpit(t, "say", "t01", "work/out.csv", "f2=zeta", "f0=alpha"); code != 0 {
		t.Fatalf("say t01 exited %d:\n%s", code, out)
	}
	cfg := r.Config(t)

	before := binaries.UnionOpens.Load()
	out := overviewOut(t, cfg)
	if n := binaries.UnionOpens.Load() - before; n != 1 {
		t.Errorf("the overview of 4 templates with 14 fields opened the union %d times, want once", n)
	}
	for _, want := range []string{
		"                 step=<string> (required)\n                   used so far: checking · cleaning\n",
		"                 f0=<string>\n                   used so far: alpha\n                 f1=<string>\n                 f2=<string>\n                   used so far: zeta\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the overview lacks\n%s\nin\n%s", want, out)
		}
	}
	// The other templates' fields have no claims and offer nothing.
	if strings.Count(out, "used so far:") != 3 {
		t.Errorf("want three 'used so far' lines:\n%s", out)
	}
}

// Timing of the overview over 2,000 claims in three dir federation sources and 10 templates × 4
// fields: a measurement, not an assertion. COCKPIT_OVERVIEW_TIMING=1 runs it.
func TestSayOverview_Timing(t *testing.T) {
	if os.Getenv("COCKPIT_OVERVIEW_TIMING") == "" {
		t.Skip("a measurement: COCKPIT_OVERVIEW_TIMING=1 runs it")
	}
	const claims, sources, templates = 2000, 3, 10
	r := testrepo.NewLocal(t)
	names := manyFieldTemplates(t, r, templates)
	raw := r.Config(t).Raw
	for s := 0; s < sources; s++ {
		src := testrepo.NewLocal(t)
		manyFieldTemplates(t, src, templates)
		var in cockpit.SayBatchRequest
		for i := s; i < claims; i += sources {
			h := sha256.Sum256([]byte(fmt.Sprint(i)))
			fields := map[string]string{}
			for f := 0; f < 4; f++ {
				fields[fmt.Sprintf("f%d", f)] = fmt.Sprintf("v%d", (i+f)%7)
			}
			in.Claims = append(in.Claims, cockpit.SayRequest{Subject: "sha256:" + hex.EncodeToString(h[:]), Template: names[i%templates], Fields: fields})
		}
		if _, err := cockpit.New(cockpit.Start{Dir: src.Root}).SayBatch(context.Background(), in); err != nil {
			t.Fatalf("source %d: %v", s, err)
		}
		// Its keys are trusted here, so its claims verify into tier self.
		pubs, _ := filepath.Glob(filepath.Join(src.Root, config.Dir, "keys", "self", "*.pub"))
		for _, p := range pubs {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			r.Write(t, filepath.Join(config.Dir, "keys", "self", fmt.Sprintf("src%d-%s", s, filepath.Base(p))), string(b))
		}
		b, _ := json.Marshal(map[string]string{"name": fmt.Sprintf("src%d", s), "kind": "dir", "path": src.Root})
		var spec source.Spec
		if err := json.Unmarshal(b, &spec); err != nil {
			t.Fatal(err)
		}
		raw.Federation.Sources = append(raw.Federation.Sources, spec)
	}
	r.WriteConfig(t, raw)
	r.Use(t)
	cfg := r.Config(t)

	var out string
	var best time.Duration
	for i := 0; i < 3; i++ {
		before := binaries.UnionOpens.Load()
		start := time.Now()
		out = overviewOut(t, cfg)
		d := time.Since(start)
		if best == 0 || d < best {
			best = d
		}
		t.Logf("run %d: %v, %d union read(s)", i+1, d, binaries.UnionOpens.Load()-before)
	}
	if n := strings.Count(out, "used so far:"); n != templates*4 {
		t.Errorf("want %d 'used so far' lines, got %d:\n%s", templates*4, n, out)
	}
	if p := os.Getenv("COCKPIT_OVERVIEW_OUT"); p != "" {
		if err := os.WriteFile(p, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("best of 3: %v (%d claims, %d sources, %d templates × 4 fields)", best, claims, sources, templates)
}
