package binaries

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"kton.dev/plankton/core"
)

// statDir is a registry directory with a numbering and two object files, each with a modification time a
// test can move: a plankton-like record file and a nekton-like line file.
func statDir(t *testing.T) (dir, rec, lines string) {
	t.Helper()
	dir = t.TempDir()
	rec = filepath.Join(dir, "objects", "sha256", "aa.json")
	lines = filepath.Join(dir, "objects", "x.nekton.jsonl")
	if err := os.MkdirAll(filepath.Dir(rec), 0o755); err != nil {
		t.Fatal(err)
	}
	statWrite(t, filepath.Join(dir, ".seq"), `{"epoch":"e1","next":3}`)
	statWrite(t, rec, `{"fotonId":"sha256:aa"}`)
	statWrite(t, lines, `{"claimId":"sha256:bb"}`+"\n")
	return dir, rec, lines
}

func statWrite(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	// A fixed, distinct time per content, so the test does not depend on the file system's clock.
	statSettle(t, path, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}

func statSettle(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func statOfDir(t *testing.T, dir string) Stat {
	t.Helper()
	s, err := ReadStat(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A Stat moves with every change that adds, removes or rewrites a record, and with the numbering: the
// index skips a registry by its Stat alone (no record parsed), so each of these has to move it.
func TestStat_MovesWithEveryChangeToTheRecords(t *testing.T) {
	later := time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC)
	for _, c := range []struct {
		name   string
		change func(t *testing.T, dir, rec, lines string)
	}{
		{"a line appended", func(t *testing.T, dir, rec, lines string) {
			f, err := os.OpenFile(lines, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			f.WriteString(`{"claimId":"sha256:cc"}` + "\n")
			f.Close()
			statSettle(t, lines, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) // even with the old time: the size moved
		}},
		{"a file rewritten with the same size", func(t *testing.T, dir, rec, lines string) {
			if err := os.WriteFile(rec, []byte(`{"fotonId":"sha256:ab"}`), 0o644); err != nil {
				t.Fatal(err)
			}
			statSettle(t, rec, later)
		}},
		{"a file touched", func(t *testing.T, dir, rec, lines string) { statSettle(t, rec, later) }},
		{"a new file", func(t *testing.T, dir, rec, lines string) {
			statWrite(t, filepath.Join(dir, "objects", "sha256", "dd.json"), `{"fotonId":"sha256:dd"}`)
		}},
		{"a file under a dot name", func(t *testing.T, dir, rec, lines string) {
			statWrite(t, filepath.Join(dir, "objects", ".hidden"), `x`)
		}},
		{"a file removed", func(t *testing.T, dir, rec, lines string) {
			if err := os.Remove(rec); err != nil {
				t.Fatal(err)
			}
		}},
		{"a record numbered", func(t *testing.T, dir, rec, lines string) {
			statWrite(t, filepath.Join(dir, ".seq"), `{"epoch":"e1","next":4}`)
		}},
		{"a new epoch", func(t *testing.T, dir, rec, lines string) {
			statWrite(t, filepath.Join(dir, ".seq"), `{"epoch":"e2","next":3}`)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, rec, lines := statDir(t)
			before := statOfDir(t, dir)
			if again := statOfDir(t, dir); again != before {
				t.Fatalf("nothing changed, yet the stat moved: %+v, %+v", before, again)
			}
			c.change(t, dir, rec, lines)
			if after := statOfDir(t, dir); after == before {
				t.Fatalf("the stat did not move: %+v", after)
			}
		})
	}
}

// A Stat is the stat part of the kernel's full position, field for field: the index compares a Stat read
// now with the Stat of the position it stored, and the two must agree when nothing moved.
func TestStat_IsTheStatPartOfTheFullPosition(t *testing.T) {
	dir, _, _ := statDir(t)
	full, err := core.ReadPosition(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := statOfDir(t, dir); got != StatOf(full) {
		t.Fatalf("stat %+v, full position's %+v", got, StatOf(full))
	}
	if s, err := ReadStat(filepath.Join(dir, "none")); err != nil || s.MaxSeq != 0 || s.Epoch != "" {
		t.Fatalf("a registry not there yet: want an empty stat, got %+v %v", s, err)
	}
}

// What a Stat does not see is what the kernel's position leaves out of Objects as well: a file replaced
// by other bytes of the same size and the same modification time (the same content or tampering, which
// verification catches). This test pins the limit SPEC §index states, so a change to it shows.
func TestStat_ASameSizeSameTimeRewriteIsTheKernelsStatedLimit(t *testing.T) {
	dir, rec, _ := statDir(t)
	before := statOfDir(t, dir)
	statWrite(t, rec, `{"fotonId":"sha256:ab"}`) // same size, and write() sets the same time
	if after := statOfDir(t, dir); after != before {
		t.Fatalf("the stat moved where the kernel's Objects does not: %+v, %+v", before, after)
	}
}
