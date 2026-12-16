package recordermod

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeReviewer struct {
	calls []string
}

func (f *fakeReviewer) HandOver(_ context.Context, _, foton string, to []string, comment string) (string, error) {
	f.calls = append(f.calls, "hand-over "+foton+" to="+strings.Join(to, ",")+" comment="+comment)
	return "handed over step-1 for review: review-1", nil
}

func (f *fakeReviewer) Decide(_ context.Context, _, foton string, approve bool, comment string) (string, error) {
	v := "refuse"
	if approve {
		v = "approve"
	}
	f.calls = append(f.calls, v+" "+foton+" comment="+comment)
	return v + "d step-1", nil
}

// Without a backend's Reviewer (git), every review act is refused and names the git way.
func TestReview_RefusedOnGitWithTheGitWay(t *testing.T) {
	SetReviewer(nil)
	for _, args := range [][]string{
		{"--hand-over", "sha256:run1"},
		{"--approve", "sha256:run1"},
		{"--refuse", "sha256:run1", "--comment", "not yet"},
	} {
		err := cmdReview(context.Background(), args)
		if err == nil {
			t.Fatalf("%v: accepted on git", args)
		}
		if !strings.Contains(err.Error(), "main") || !strings.Contains(err.Error(), "review") {
			t.Fatalf("%v: the refusal does not name the git way: %v", args, err)
		}
	}
}

// The verb's own rules hold before any backend is asked.
func TestReview_ArgumentsChecked(t *testing.T) {
	f := &fakeReviewer{}
	SetReviewer(f)
	t.Cleanup(func() { SetReviewer(nil) })
	for _, args := range [][]string{
		{},
		{"--refuse", "sha256:run1"},
		{"--approve", "sha256:run1", "--to", "user-b"},
		{"--approve", "sha256:run1", "--refuse", "sha256:run1"},
		{"--hand-over"},
		{"--what", "x"},
	} {
		if err := cmdReview(context.Background(), args); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("the backend was asked: %v", f.calls)
	}
}

// The story prints the backend's review rounds oldest first, whatever order the backend gives.
func TestReview_LinesOldestFirst(t *testing.T) {
	t1 := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	rs := []ReviewWord{
		{When: t1.Add(2 * time.Hour), By: "user-b", Verdict: "approved", Comment: "fine now"},
		{When: t1, By: "user-a", Verdict: "handed-over"},
		{When: t1.Add(time.Hour), By: "user-b", Verdict: "refused", Comment: "OFV too high"},
	}
	got := sortedReviews(rs)
	var lines []string
	for _, r := range got {
		lines = append(lines, reviewLine(r))
	}
	j := strings.Join(lines, "\n")
	if !(strings.Index(j, "handed over") < strings.Index(j, "refused") && strings.Index(j, "refused") < strings.Index(j, "approved")) {
		t.Fatalf("not oldest first:\n%s", j)
	}
	if !strings.Contains(j, "by user-b: OFV too high") {
		t.Fatalf("the comment or reviewer is missing:\n%s", j)
	}
}
