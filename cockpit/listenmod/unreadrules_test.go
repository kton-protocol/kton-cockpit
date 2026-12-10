package listenmod

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A pass runs on every rule or on none (SPEC §12.7). Theirs holds a rule from before the cursor and says a claim
// it matches after it. When the read of the rules goes past theirs (SPEC §9.8: gone at the rule read, back for the
// feed read), the pass refuses source.unreadable, runs nothing and moves no cursor, and the next pass, theirs
// readable, runs their rule on their claim. Without the refusal the pass would run without their rule while
// the feed moved the cursor past their claim, and that run would be lost.
func TestListen_RulesReadPastASourceRefuseThePass(t *testing.T) {
	theirs := newFixture(t)
	theirs.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	f := newFixture(t)

	pubs, _ := filepath.Glob(filepath.Join(theirs.r.Root, ".kton", "keys", "self", "*.pub"))
	for _, p := range pubs {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.r.Root, ".kton", "keys", "self", "theirs-"+filepath.Base(p)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ours := f.r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.r.Root})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	ours.Federation.Sources = []source.Spec{spec}
	ours.Listen.Rules = []string{"rules", theirs.scope}
	f.r.WriteConfig(t, ours)

	cursor := f.now(t)
	theirs.r.Use(t)
	theirs.describe(t, "from theirs, after the cursor")
	f.r.Use(t)

	// Gone for the rule read, back right after it.
	kton, away := filepath.Join(theirs.r.Root, ".kton"), filepath.Join(theirs.r.Root, ".kton-away")
	if err := os.Rename(kton, away); err != nil {
		t.Fatal(err)
	}
	flipped := false
	was := rulesAsked
	rulesAsked = func() {
		if !flipped {
			flipped = true
			if err := os.Rename(away, kton); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(func() { rulesAsked = was })

	res, err := New(f.c, cursor).Pass(context.Background(), cursor)
	if err == nil {
		t.Errorf("a pass whose rules were read past a source ran: %+v", res)
		cursor = res.Cursor
	} else if code := refusal(t, err); code != binaries.SourceUnreadable || !strings.Contains(err.Error(), "source theirs can't be read") {
		t.Errorf("want %s naming theirs, got %s: %v", binaries.SourceUnreadable, code, err)
	}
	if !flipped {
		t.Fatal("the rules were not read through the ask")
	}
	if len(f.runs) != 0 {
		t.Errorf("the refused pass ran %d workflow(s)", len(f.runs))
	}

	again, err := New(f.c, cursor).Pass(context.Background(), cursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Ran) != 1 || len(f.runs) != 1 {
		t.Fatalf("the next pass, the source back, must run their rule on their claim: %+v (runs %d)", again, len(f.runs))
	}
}

// A pass whose rules were read whole reads the feed past a source that cannot be read (SPEC §9.8, SPEC §9.10):
// it runs on what it read, names the source in unreadSources and in listen run's lines, and the cursor keeps the
// source's place, so its claim runs in the pass that can read it, once.
func TestListen_AFeedReadPastASourceIsSaidAndItsClaimsComeLater(t *testing.T) {
	theirs := newFixture(t)
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	pubs, _ := filepath.Glob(filepath.Join(theirs.r.Root, ".kton", "keys", "self", "*.pub"))
	for _, p := range pubs {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.r.Root, ".kton", "keys", "self", "theirs-"+filepath.Base(p)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ours := f.r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.r.Root})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	ours.Federation.Sources = []source.Spec{spec}
	f.r.WriteConfig(t, ours)

	cursor := f.now(t)
	l := New(f.c, cursor)
	first, err := l.Pass(context.Background(), cursor) // the rules are read here, the source readable
	if err != nil || len(first.UnreadSources) != 0 {
		t.Fatalf("first pass: %+v %v", first, err)
	}
	theirs.r.Use(t)
	theirs.describe(t, "from theirs, while it is away")
	f.r.Use(t)
	kton, away := filepath.Join(theirs.r.Root, ".kton"), filepath.Join(theirs.r.Root, ".kton-away")
	if err := os.Rename(kton, away); err != nil {
		t.Fatal(err)
	}
	f.describe(t, "ours")
	past, err := l.Pass(context.Background(), first.Cursor)
	if err != nil {
		t.Fatalf("a pass past a source the feed cannot read: %v", err)
	}
	if len(past.Ran) != 1 || len(f.runs) != 1 {
		t.Fatalf("want ours' claim run alone: %+v (runs %d)", past, len(f.runs))
	}
	if len(past.UnreadSources) != 1 || past.UnreadSources[0].Name != "theirs" {
		t.Fatalf("want theirs named unread: %+v", past.UnreadSources)
	}
	if lines := pullLines(past); len(lines) != 1 || !strings.Contains(lines[0], "source theirs can't be read: ") {
		t.Errorf("listen run's lines do not name theirs: %q", lines)
	}

	if err := os.Rename(away, kton); err != nil {
		t.Fatal(err)
	}
	back, err := l.Pass(context.Background(), past.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Ran) != 1 || len(f.runs) != 2 || len(back.UnreadSources) != 0 {
		t.Fatalf("theirs back: want its claim run once: %+v (runs %d)", back, len(f.runs))
	}
	if again, err := l.Pass(context.Background(), back.Cursor); err != nil || len(again.Ran) != 0 || len(f.runs) != 2 {
		t.Fatalf("nothing new: want nothing run: %+v %v (runs %d)", again, err, len(f.runs))
	}
}
