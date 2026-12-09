package watch

import (
	"context"
	"strings"
	"testing"
	"time"
)

// cockpit ask answers past a federation source it cannot read and names it in unreadSources (kton-cockpit
// #554); the recorder must carry that, so a partial answer does not look whole.
func TestAnAnswerPastAnUnreadSourceIsNoted(t *testing.T) {
	asked := 0
	pl := NewPlacer(func(ctx context.Context, dir string, q map[string]string) ([]byte, error) {
		asked++
		if q["query"] == "producer" {
			return []byte(`{"query":"producer","included":[],"unreadSources":[{"name":"user-a","code":"source.unreadable","reason":"git fetch failed"}]}`), nil
		}
		return []byte(`{"query":"` + q["query"] + `"}`), nil
	})
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	pl.Now = func() time.Time { return now }
	before := now
	if _, err := pl.ask(context.Background(), "/repo", map[string]string{"query": "record", "ref": "sha256:x"}); err != nil {
		t.Fatal(err)
	}
	if got := pl.unreadSince("/repo", before); len(got) != 0 {
		t.Fatalf("a whole answer noted %v", got)
	}
	if _, err := pl.ask(context.Background(), "/repo", map[string]string{"query": "producer", "ref": "sha256:x"}); err != nil {
		t.Fatal(err)
	}
	got := pl.unreadSince("/repo", before)
	if len(got) != 1 || got[0].Name != "user-a" || got[0].Code != "source.unreadable" {
		t.Fatalf("unread: %+v", got)
	}
	if g := NotReadGap(got[0]); !strings.Contains(g, "not read") || !strings.Contains(g, "user-a") || !strings.Contains(g, "git fetch failed") {
		t.Errorf("gap line: %q", g)
	}
	// Another repository's answers are not this one's.
	if o := pl.unreadSince("/other", before); len(o) != 0 {
		t.Errorf("another repo: %v", o)
	}
	// An answer older than the story is not the story's.
	if o := pl.unreadSince("/repo", now.Add(time.Second)); len(o) != 0 {
		t.Errorf("before the story: %v", o)
	}
	if asked != 2 {
		t.Errorf("asked %d times", asked)
	}
}

// StepsInKton, the story's in-kton marks, goes through the noting ask too.
func TestStepsInKtonNotesAnUnreadSource(t *testing.T) {
	pl := NewPlacer(func(ctx context.Context, dir string, q map[string]string) ([]byte, error) {
		return []byte(`{"unreadSources":[{"name":"persona-a","code":"source.unreadable"}]}`), nil
	})
	if _, err := pl.RecordInputs(context.Background(), "/repo", "sha256:r"); err != nil {
		t.Fatal(err)
	}
	if got := pl.unreadSince("/repo", time.Time{}); len(got) != 1 || got[0].Name != "persona-a" {
		t.Fatalf("unread: %+v", got)
	}
}
