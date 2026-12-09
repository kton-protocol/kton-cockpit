package recordermod

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// goneSource gives r a federation source of kind dir whose path does not exist: every answer goes past it.
func goneSource(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	raw := r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "gone", "kind": "dir", "path": filepath.Join(t.TempDir(), "not-there")})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = append(raw.Federation.Sources, spec)
	r.WriteConfig(t, raw)
}

// kton-review on #567: a story asked while a federation source cannot be read names it, in --json and in text.
func TestStoryNamesASourceItCouldNotRead(t *testing.T) {
	r := testrepo.New(t)
	goneSource(t, r)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "data/x.csv", "x\n")
	unread.by = nil
	defer func() { unread.by = nil }()
	out := capture(t, func() error { return cmdStory(context.Background(), []string{"--json", "data/x.csv"}) })
	var s struct {
		NotRead []unreadSource `json:"notRead"`
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(s.NotRead) != 1 || s.NotRead[0].Name != "gone" {
		t.Errorf("story --json names %+v, want the source gone:\n%s", s.NotRead, out)
	}
	unread.by = nil
	if text := capture(t, func() error { return cmdStory(context.Background(), []string{"data/x.csv"}) }); !strings.Contains(text, "not read: federation source gone") {
		t.Errorf("story text does not name the source:\n%s", text)
	}
}

// A check-out whose reads went past an unreadable source says so before it writes anything.
func TestCheckoutSaysASourceItCouldNotReadBeforeWriting(t *testing.T) {
	r := testrepo.New(t)
	goneSource(t, r)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "data/out.csv", "out\n")
	root := author(t, r, []string{"data/in.csv"}, []string{"data/out.csv"}, "make out")
	unread.by = nil
	defer func() { unread.by = nil }()
	c, err := cockpit.Open(context.Background(), cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// Since kton-cockpit #570 the core reads past the source: the check-out goes on and names it before
	// anything it writes.
	out := capture(t, func() error { return checkout(context.Background(), c, root, &opts{}) })
	i := strings.Index(out, "not read: federation source gone")
	if i < 0 {
		t.Fatalf("checkout does not name the source:\n%s", out)
	}
	for _, w := range []string{"written ", "replaced ", "unchanged ", "checked out "} {
		if j := strings.Index(out, w); j >= 0 && j < i {
			t.Errorf("checkout said %q before naming the unread source:\n%s", strings.TrimSpace(w), out)
		}
	}
}

func capture(t *testing.T, f func() error) string {
	t.Helper()
	rd, wr, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = wr
	err := f()
	os.Stdout = old
	wr.Close()
	b, _ := io.ReadAll(rd)
	if err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return string(b)
}

// Foton's own read goes past the source too (kton-cockpit #570), and fotonOf notes it with no ask at all.
func TestFotonOfNotesASourceItsReadWentPast(t *testing.T) {
	r := testrepo.New(t)
	goneSource(t, r)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "data/out.csv", "out\n")
	root := author(t, r, nil, []string{"data/out.csv"}, "make out")
	unread.by = nil
	defer func() { unread.by = nil }()
	c, err := cockpit.Open(context.Background(), cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := fotonOf(context.Background(), c, root); err != nil {
		t.Fatal(err)
	}
	if got := notRead(); len(got) != 1 || got[0].Name != "gone" {
		t.Errorf("notRead after Foton alone: %+v", got)
	}
}
