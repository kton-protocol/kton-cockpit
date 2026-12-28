package watch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWatched_WithoutAListEverythingIsRecorded_WithOneOnlyItsFolders(t *testing.T) {
	store := t.TempDir()
	hash := filepath.Join(t.TempDir(), "watched")
	w := OpenWatched(store, hash)
	if !w.Covers("/anywhere/x") || w.State().Set || !w.Wanted(&Session{ID: "x", Closed: true}) {
		t.Fatal("without a list everything is recorded, as before")
	}
	if err := w.SetFolder("/w/a/", true); err != nil {
		t.Fatal(err)
	}
	w.SetFolder("/w/b", true)
	w.SetFolder("/w/b", false)
	if !w.Covers("/w/a") || !w.Covers("/w/a/sub/f.R") || w.Covers("/w/ab") || w.Covers("/w/b/x") {
		t.Fatalf("covers: %+v", w.State())
	}
	if b, _ := os.ReadFile(hash); string(b) != "/w/a\n" {
		t.Fatalf("the shim's prefix file: %q", b)
	}
	w.SetKeep("s1", true)
	re := OpenWatched(store, "")
	if st := re.State(); !st.Set || len(st.Folders) != 1 || !re.Kept("s1") || re.Kept("s2") {
		t.Fatalf("read again: %+v", st)
	}
}

// A session that ran outside every watched folder is not stored, and once it has ended its log goes;
// one inside is stored as before. Keep and Delete act on what is stored.
func TestService_RecordsOnlyWatchedFoldersAndKeepsOrDeletesOnRequest(t *testing.T) {
	dir, store := t.TempDir(), t.TempDir()
	sv := &Service{Dir: dir, Store: store, Idle: time.Minute, Logf: t.Logf, NewClassifier: func() *Classifier {
		return &Classifier{System: DefaultSystem, Temp: DefaultTemp}
	}}
	if err := sv.Load(); err != nil {
		t.Fatal(err)
	}
	sv.Watched.SetFolder("/in", true)
	logOf := func(id, cwd string) string {
		p := filepath.Join(dir, id+".tsv")
		os.WriteFile(p, []byte("#ktontrace v3\thash=/in\n"+
			"1\t4194305\t1\texec\t-\t"+cwd+"\t0\t0\t0\tRscript\\x20x.R\n"+
			"2\t4194305\t1\topen\tr\t"+cwd+"/a.csv\t0\t0\t0\tsha256=aaa\n"+
			"3\t4194305\t1\tEND\t-\t-\t0\t0\t0\t-\n"), 0o644)
		return p
	}
	inLog, outLog := logOf("in-1", "/in/p"), logOf("out-1", "/out/p")
	sv.Poll(time.Now())
	ss := sv.Sessions()
	if len(ss) != 1 || ss[0].ID != "in-1" {
		t.Fatalf("only the watched folder's session stays: %+v", ss)
	}
	if _, err := os.Stat(outLog); !os.IsNotExist(err) {
		t.Fatal("the log of a session outside every watched folder is deleted once it ended")
	}
	if _, err := os.Stat(filepath.Join(store, "out-1.json")); !os.IsNotExist(err) {
		t.Fatal("nothing is stored for it")
	}
	sv.Watched.SetKeep("in-1", true)
	if ss := sv.Sessions(); !ss[0].Kept {
		t.Fatalf("kept: %+v", ss)
	}
	if err := sv.DeleteSession("in-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(inLog); !os.IsNotExist(err) || len(sv.Sessions()) != 0 || sv.Watched.Kept("in-1") {
		t.Fatal("Delete removes the session, its log and its keep")
	}
	if _, err := os.Stat(filepath.Join(store, "in-1.json")); !os.IsNotExist(err) {
		t.Fatal("Delete removes the stored observations")
	}
}

// A terminal opened at home that went into the project: its first command ran outside every watched folder, and what it
// did in the project is in its log only. The log and the session stay; one that never named the project goes.
func TestService_KeepsATerminalThatWentIntoAWatchedFolder(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link")
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	line := func(op, mode, path, extra string) string {
		return "2\t4194306\t4194305\t" + op + "\t" + mode + "\t" + path + "\t0\t0\t0\t" + extra + "\n"
	}
	for name, c := range map[string]struct {
		line string
		kept bool
	}{
		"wrote a file there":             {line("open", "w", "/in/p/a.csv", "new=1"), true},
		"ran a program there":            {line("exec", "q", "/in/p", "wc"), true},
		"in the folder itself":           {line("exec", "q", "/in", "wc"), true},
		"named it at the line's end":     {line("spawn", "q", "/bin/x", "argv=x /in"), true},
		"the folder is a link":           {line("open", "w", real+"/a.csv", "new=1"), true},
		"worked at home only":            {line("open", "w", "/home/a.csv", "new=1"), false},
		"a folder that begins the same":  {line("open", "w", "/in-2/a.csv", "new=1"), false},
		"that one, and then the project": {line("spawn", "q", "/bin/x", "argv=x /in-2/a '/in/a b'"), true},
	} {
		t.Run(name, func(t *testing.T) {
			dir, store := t.TempDir(), t.TempDir()
			sv := &Service{Dir: dir, Store: store, Idle: time.Minute, Logf: t.Logf, NewClassifier: func() *Classifier {
				return &Classifier{System: DefaultSystem, Temp: DefaultTemp}
			}}
			if err := sv.Load(); err != nil {
				t.Fatal(err)
			}
			sv.Watched.SetFolder("/in", true)
			sv.Watched.SetFolder(link, true)
			log := filepath.Join(dir, "terminal-1.tsv")
			os.WriteFile(log, []byte("#ktontrace v3\thash=/in:/in/p:"+link+"\n1\t4194305\t1\texec\tq\t/home\t0\t0\t0\tbash\n"+c.line+
				"3\t4194305\t1\tEND\t-\t-\t0\t0\t0\t-\n"), 0o644)
			for range 2 {
				sv.Poll(time.Now())
			}
			_, err := os.Stat(log)
			_, stored := os.Stat(filepath.Join(store, "terminal-1.json"))
			if (err == nil) != c.kept || (stored == nil) != c.kept || (len(sv.Sessions()) == 1) != c.kept {
				t.Errorf("log %v, stored %v, %d sessions; want kept: %v", err, stored, len(sv.Sessions()), c.kept)
			}
		})
	}
}

// A log that cannot be read is not deleted for what it may hold.
func TestWatched_ALogThatCannotBeReadCountsAsNamingAFolder(t *testing.T) {
	w := OpenWatched(t.TempDir(), "")
	w.SetFolder("/in", true)
	if !w.Names(t.TempDir()) { // a folder opens, and reading it fails
		t.Error("an unreadable log counts as one to delete")
	}
	cut := filepath.Join(t.TempDir(), "cut.tsv")
	os.WriteFile(cut, []byte("#ktontrace v3\n1\t2\t1\texec\tq\t/in"), 0o644)
	if !w.Names(cut) {
		t.Error("a last line cut off after the folder's name")
	}
	if w.Names(filepath.Join(t.TempDir(), "gone.tsv")) {
		t.Error("a log that is gone names nothing")
	}
}

// record off stops recording a folder; what was recorded there before stays, whether its session had ended, was still
// open, or ended while ktonwatch did not run, and also when ktonwatch starts again and reads the logs anew.
func TestService_AFolderTakenOffTheListKeepsItsRecordings(t *testing.T) {
	const ended = "3\t4194305\t1\tEND\t-\t-\t0\t0\t0\t-\n"
	for name, c := range map[string]struct {
		header              string // the folders watched when the log began
		early, late         bool   // whether ktonwatch saw it before record off, open; whether it ended before
		kept, stopsMeantime bool
	}{
		"ended before, and stored":                        {"/in:/other", true, false, true, false},
		"still open at record off":                        {"/other:/in", true, true, true, false},
		"ended while ktonwatch did not run":               {"/in:/other", false, false, true, true},
		"begun before record on, stored, then record off": {"/other", true, false, true, false},
		"begun after record off":                          {"/other", false, false, false, false},
		"begun when no folder was recorded":               {"", false, false, false, false},
		"in a folder that begins like a recorded one":     {"/i:/in-2:/other", false, false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir, store := t.TempDir(), t.TempDir()
			start := func() *Service {
				sv := &Service{Dir: dir, Store: store, Idle: time.Minute, Logf: t.Logf, NewClassifier: func() *Classifier {
					return &Classifier{System: DefaultSystem, Temp: DefaultTemp}
				}}
				if err := sv.Load(); err != nil {
					t.Fatal(err)
				}
				return sv
			}
			log := filepath.Join(dir, "terminal-1.tsv")
			write := func(end string) {
				os.WriteFile(log, []byte("#ktontrace v3\thash="+c.header+"\n1\t4194305\t1\texec\tq\t/in\t0\t0\t0\tx\n"+
					"2\t4194305\t1\tspawn\tq\t/bin/ls\t0\t0\t0\targv=ls .\n2\t4194305\t1\topen\tw\t/in/a.csv\t0\t0\t0\tnew=1\n"+end), 0o644)
			}
			sv := start()
			sv.Watched.SetFolder("/in", true)
			sv.Watched.SetFolder("/other", true)
			if c.early {
				if c.late {
					write("")
				} else {
					write(ended)
				}
				sv.Poll(time.Now())
			}
			sv.Watched.SetFolder("/in", false)
			if !c.early {
				write(ended)
			}
			if c.late {
				f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				f.WriteString(ended)
				f.Close()
			}
			if !c.stopsMeantime {
				sv.Poll(time.Now())
			}
			for range 3 {
				_, err := os.Stat(log)
				if c.stopsMeantime {
					c.stopsMeantime = false // nobody has looked yet
				} else if (err == nil) != c.kept {
					t.Fatalf("the log: %v, want kept: %v", err, c.kept)
				}
				sv = start()
				sv.Poll(time.Now())
			}
		})
	}
}

// A list the shim would not read to its end is refused, and the one before stays; taking off is always possible.
func TestWatched_AListTooLongForTheShimIsRefused(t *testing.T) {
	hash := filepath.Join(t.TempDir(), "watched")
	w := OpenWatched(t.TempDir(), hash)
	if err := w.SetFolder("/"+strings.Repeat("a", MaxFolderList-4), true); err != nil { // with /b, a colon and the line's end: one too long
		t.Fatal(err)
	}
	if err := w.SetFolder("/b", true); err == nil || !strings.Contains(err.Error(), "full") || w.Covers("/b") {
		t.Errorf("one byte too long: %v, %v", err, w.Covers("/b"))
	}
	if err := w.SetFolder("/", true); err != nil {
		t.Errorf("a list that just fits: %v", err)
	}
	if fi, err := os.Stat(hash); err != nil || fi.Size() != MaxFolderList {
		t.Errorf("the shim's file: %v, %v", fi, err)
	}
}
