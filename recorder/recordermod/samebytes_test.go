package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// Two commands write the same bytes, each into a folder of its own, under the same file name. Publishing one of them
// does not stand for the other, and where one is published by another command, that step is named and no other.
func TestTheSameBytesInAnotherFolderAreAnotherStep(t *testing.T) {
	for _, first := range []string{"a/x.csv", "x.csv"} { // the second step runs in b and names its file x.csv, too
		t.Run(first, func(t *testing.T) { sameBytesTwice(t, first) })
	}
}

func sameBytesTwice(t *testing.T, first string) {
	r, _ := checkInRepo(t)
	for _, f := range []string{first, "b/x.csv"} {
		r.Write(t, f, "same\n")
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "the runs")
	l := &traceLog{root: r.Root}
	l.add(400, 1, "exec", "q", r.Root, "sh -c 'sed s/1/2/ data/raw/pk.csv > "+first+"'")
	l.read(400, 1, "data/raw/pk.csv", "id,dv\n1,5\n")
	l.write(400, 1, first, "same\n")
	l.add(500, 1, "exec", "q", filepath.Join(r.Root, "b"), "sh -c 'sed s/1/2/ ../data/raw/pk.csv > x.csv'")
	l.read(500, 1, "data/raw/pk.csv", "id,dv\n1,5\n")
	l.write(500, 1, "b/x.csv", "same\n")
	if err := os.WriteFile(filepath.Join(traceDir(r.Root), "trace-3.tsv"), []byte("#ktontrace v3\thash="+r.Root+"\n"+strings.Join(l.lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pub := func(in []string, out, cmd string) string {
		res, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{Inputs: in, Outputs: []string{out}, Cmd: cmd})
		if err != nil {
			t.Fatal(err)
		}
		return res.FotonID
	}
	a := pub([]string{"data/raw/pk.csv"}, first, "cockpit improve run a")
	if got := checkInJSON(t, "b/x.csv"); len(got.New) != 1 || len(got.CheckedIn) != 0 {
		t.Errorf("b/x.csv with %s published: new %+v, checked in %+v; want its own step as new", first, got.New, got.CheckedIn)
	}
	b := pub([]string{"data/raw/pk.csv"}, "b/x.csv", "cockpit improve run b")
	for file, want := range map[string]string{first: a, "b/x.csv": b} {
		got := checkInJSON(t, file)
		if len(got.New) != 0 || len(got.CheckedIn) != 1 || got.CheckedIn[0].ID != want || got.CheckedIn[0].Path != file {
			t.Errorf("%s with both published: new %+v, checked in %+v; want %s", file, got.New, got.CheckedIn, short(want))
		}
	}
}

// A published step names its files from the project's folder, or (one an improve tool ran) from the folder it ran in, and
// all of them from the same one.
func TestAPublishedStepsFileIsFoundByItsPath(t *testing.T) {
	for _, c := range []struct {
		from, named, path string
		want              bool
	}{
		{"", "a/x.csv", "a/x.csv", true},
		{"a", "x.csv", "a/x.csv", true},
		{"a", "../b/x.csv", "b/x.csv", true},
		{"", "a/x.csv", "b/x.csv", false},
		{"b", "x.csv", "a/x.csv", false},
		{"", "x.csv", "a/x.csv", false},
	} {
		if got := namesPath(c.from, c.named, c.path); got != c.want {
			t.Errorf("from %q, %s names %s: %v, want %v", c.from, c.named, c.path, got, c.want)
		}
	}
}
