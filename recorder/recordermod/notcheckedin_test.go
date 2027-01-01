package recordermod

import (
	"context"
	"strings"
	"testing"
)

// Before its check-in kton knows nothing of a file. The story names the recorded step that made it, and the command that
// checks it in.
func TestTheStoryOfAFileNotCheckedInNamesItsStep(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n2\n"})
	rec("wc -l raw.txt > 'n 1.txt'")
	says := func(f string) string {
		t.Helper()
		return string(capture(t, func() error { return cmdStory(context.Background(), []string{f}) }))
	}
	if got := says("n 1.txt"); !strings.Contains(got, "made here by wc -l raw.txt > 'n 1.txt', and not checked in yet: cockpit recorder check-in 'n 1.txt'") || strings.Contains(got, "not known here") {
		t.Errorf("said %s", got)
	}
	r.Write(t, "n 1.txt", "3\n")
	if got := says("n 1.txt"); !strings.Contains(got, "not known here") || strings.Contains(got, "made here by") {
		t.Errorf("after an edit: said %s", got)
	}
}

// A result changed by hand: the refusal names the step that wrote it and both ways on. A file no step wrote gets the
// question whether it was recorded.
func TestTheRefusalOfAChangedResultNamesItsStepAndTheWaysOn(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n2\n", "mine.txt": "x\n"})
	rec("cat raw.txt > pk.txt")
	r.Write(t, "pk.txt", "1\n7\n")
	err := cmdCheckIn(context.Background(), []string{"pk.txt"})
	for _, want := range []string{"no recorded step made it as it is now: cat raw.txt > pk.txt wrote it", "writes a new file", "to drop it, run cat raw.txt > pk.txt again"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if err := cmdCheckIn(context.Background(), []string{"mine.txt"}); err == nil || !strings.Contains(err.Error(), "was it run here with recording on?") {
		t.Errorf("got %v", err)
	}
}
