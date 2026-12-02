package executor

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// A real child printing a mebibyte on each stream is read to the end (it does not block on a full
// pipe) and only the first OutputLimit bytes are kept; what fits is not flagged.
func TestCapture_ARealChildPrintingMoreThanTheLimitIsBounded(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes int
		want  bool
	}{{"over", 1 << 20, true}, {"under", 1000, false}, {"exact", OutputLimit, false}} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errc Capture
			c := exec.Command("sh", "-c", "head -c $N /dev/zero | tr '\\0' x; head -c $N /dev/zero | tr '\\0' y >&2")
			c.Env = append(c.Environ(), "N="+strconv.Itoa(tc.bytes))
			c.Stdout, c.Stderr = &out, &errc
			if err := c.Run(); err != nil {
				t.Fatalf("the child failed for printing a lot: %v", err)
			}
			want := min(tc.bytes, OutputLimit)
			if len(out.String()) != want || len(errc.String()) != want {
				t.Fatalf("kept %d and %d bytes, want %d", len(out.String()), len(errc.String()), want)
			}
			if out.Truncated() != tc.want || errc.Truncated() != tc.want {
				t.Fatalf("truncated = %v, %v; want %v", out.Truncated(), errc.Truncated(), tc.want)
			}
			if !strings.HasPrefix(out.String(), "xxx") || !strings.HasPrefix(errc.String(), "yyy") {
				t.Fatal("not the first bytes")
			}
		})
	}
}

// An executor of another module that did not cap is bounded by the core all the same.
func TestResult_BoundedCutsWhatAnExecutorDidNotCap(t *testing.T) {
	r := Result{Stdout: strings.Repeat("a", OutputLimit+1), Stderr: "small"}.Bounded()
	if len(r.Stdout) != OutputLimit || !r.StdoutTruncated || r.Stderr != "small" || r.StderrTruncated {
		t.Fatalf("got %d bytes, flags %v %v", len(r.Stdout), r.StdoutTruncated, r.StderrTruncated)
	}
}
