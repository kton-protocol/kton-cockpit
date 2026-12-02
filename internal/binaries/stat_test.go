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

// pastTheTick sets RacyWindow to 0 for the test and waits past any ctime tick, so the change that follows
// gets a later ctime than the files had; Racy has its own test.
func pastTheTick(t *testing.T) {
	t.Helper()
	was := RacyWindow
	RacyWindow = 0
	t.Cleanup(func() { RacyWindow = was })
	time.Sleep(30 * time.Millisecond)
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
			pastTheTick(t)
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

// A registry not there yet, or one without objects/ or a numbering, is an empty Stat, not an error.
func TestStat_ARegistryNotThereYetIsEmpty(t *testing.T) {
	s, err := ReadStat(filepath.Join(t.TempDir(), "none"))
	if err != nil || s.MaxSeq != 0 || s.Epoch != "" {
		t.Fatalf("want an empty stat, got %+v %v", s, err)
	}
}

// kton-review F1 on #322: a file overwritten with other bytes of the same size and its modification time
// set back (touch -d) keeps the path, size and mtime the kernel's Objects compares, so a stat of those
// alone stayed put and a lost record stayed in the index. The write and the utimes move the file's ctime,
// which no unprivileged call sets back, and the Stat carries it. Where there is no ctime the Stat is the
// full position, whose Held reads the bytes: it moves there too.
func TestStat_ASameSizeSameTimeRewriteMovesIt(t *testing.T) {
	if !haveCtime {
		t.Skip("no ctime here: the Stat is the full position, whose Held moves only with a proven key")
	}
	dir, rec, _ := statDir(t)
	pastTheTick(t)
	before := statOfDir(t, dir)
	statWrite(t, rec, `{"fotonId":"sha256:ab"}`) // same size, and statWrite sets the same time
	if after := statOfDir(t, dir); after == before {
		t.Fatalf("the stat did not move: %+v", after)
	}
}

// The full-position Stat, where no ctime is to be had, moves as well: there Held reads the bytes.
func TestStat_WithoutACtimeItIsTheFullPosition(t *testing.T) {
	dir, rec, _ := statDir(t)
	before, err := fullStat(dir)
	if err != nil {
		t.Fatal(err)
	}
	statWrite(t, rec, `{"fotonId":"sha256:ab"}`)
	// Here the record proves no key either way, so its Held is the same: a file whose proven key changes
	// is what moves Held. Objects alone does not move (same size and time); this pins the fallback's shape.
	after, err := fullStat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if after.Epoch != before.Epoch || after.MaxSeq != before.MaxSeq {
		t.Fatalf("the numbering moved: %+v %+v", before, after)
	}
	full, _ := core.ReadPosition(dir)
	if after.Files != core.HashBytes([]byte(full.Objects+"\x00"+full.Held)) {
		t.Fatalf("the fallback is not the full position: %+v", after)
	}
}

// A Stat read while a file's ctime is within RacyWindow is Racy: a second write in the same ctime tick
// would leave it equal. ReadStat waits the window out and reads again, so what it returns is not Racy.
func TestStat_ReadRightAfterAWriteIsRacy(t *testing.T) {
	if !haveCtime {
		t.Skip("no ctime here: the Stat is the full position")
	}
	was := RacyWindow
	RacyWindow = time.Second // well past the time this test takes to read it once
	t.Cleanup(func() { RacyWindow = was })
	dir, _, _ := statDir(t)
	if s, _, err := readStat(dir); err != nil || !s.Racy {
		t.Fatalf("read right after a write: want Racy, got %+v %v", s, err)
	}
	RacyWindow = 50 * time.Millisecond
	start := time.Now()
	if s := statOfDir(t, dir); s.Racy {
		t.Fatalf("ReadStat: want the window waited out, got Racy %+v", s)
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("ReadStat waited %v, more than the window", el)
	}
}
