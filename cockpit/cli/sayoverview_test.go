package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
