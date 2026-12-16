package watch

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// The NONMEM analyser: a control stream <run>.ctl or <run>.mod with a <run>.lst beside it that is not older
// is one run of nmfe on it, in the control stream's folder. Its inputs are what the tool shim's "nonmem"
// collector says a run reads (toolcall.Collect: the control stream, $DATA, $MSFI, and $INCLUDE followed into),
// so the recorder has one reader of those records, not another; its outputs are the listing, what NONMEM writes
// beside it, the $TABLE FILE= files and an $ESTIMATION MSFO= file, each only when it is there and not older
// than the control stream; never one of nmfe's work files in the run folder (FCON, FDATA, INTER, LINK.LNK,
// PRSIZES.f90, fort.*, …: Scratch), which only a list of what NONMEM writes leaves out. `; based_on:` lines in the control stream's header name its parent runs.
type nonmemAnalyser struct{}

func (nonmemAnalyser) Name() string     { return "nonmem" }
func (nonmemAnalyser) Language() string { return "NONMEM" }
func (nonmemAnalyser) Recognises(rel string) bool {
	return hasExt(rel, ".ctl", ".mod")
}

// nonmemOutputs: what NONMEM 7 writes beside the listing, by extension.
var nonmemOutputs = []string{"ext", "phi", "cov", "cor", "coi", "grd", "shk", "shm", "xml"}

func (a nonmemAnalyser) Propose(w Workspace) []HeuristicProposal {
	// one run per folder and name: of run1.ctl and run1.mod, the newer one not after the listing
	type run struct {
		ctl *heuristicFile
		lst *heuristicFile
	}
	var order []string
	runs := map[string]*run{}
	for i := range w.Files {
		f := &w.Files[i]
		if !a.Recognises(f.Path) || Scratch(f.Path) {
			continue // nmprd4p.mod is nmfe's work file, not a control stream
		}
		base := strings.TrimSuffix(f.Path, path.Ext(f.Path))
		lst := w.File(base + ".lst")
		if lst == nil {
			continue
		}
		r := runs[base]
		if r == nil {
			r = &run{lst: lst}
			runs[base] = r
			order = append(order, base)
		}
		switch {
		case r.ctl == nil:
			r.ctl = f
		case f.MTime <= lst.MTime && (r.ctl.MTime > lst.MTime || f.MTime > r.ctl.MTime):
			r.ctl = f
		}
	}
	var out []HeuristicProposal
	for _, base := range order {
		r := runs[base]
		dir, ctl := path.Split(r.ctl.Path)
		dir = strings.TrimSuffix(dir, "/")
		if dir == "" {
			dir = "."
		}
		lstName := path.Base(r.lst.Path)
		p := HeuristicProposal{Cmd: nmfeCmd(filepath.Join(w.Repo, filepath.FromSlash(r.lst.Path)), dir, ctl, lstName)}
		if r.lst.MTime < r.ctl.MTime {
			p.Inputs, p.Outputs = []string{r.ctl.Path}, []string{r.lst.Path}
			p.Refused = lstName + " is older than " + ctl + ": it came from another version of the control stream"
			out = append(out, p)
			continue
		}
		ins, err := toolcall.Collect("nonmem", w.Repo, dir, []string{ctl})
		if err != nil {
			p.Inputs, p.Outputs = []string{r.ctl.Path}, []string{r.lst.Path}
			p.Refused = err.Error()
			out = append(out, p)
			continue
		}
		p.Inputs = ins
		var outs proposalFiles
		outs.add(r.lst.Path)
		stem := strings.TrimSuffix(r.lst.Path, ".lst")
		for _, x := range nonmemOutputs {
			if f := w.File(stem + "." + x); f != nil && f.MTime >= r.ctl.MTime {
				outs.add(f.Path)
			}
		}
		abs := filepath.Join(w.Repo, filepath.FromSlash(r.ctl.Path))
		for _, name := range nonmemWrites(abs) {
			rel := path.Clean(path.Join(dir, name))
			if f := w.File(rel); f != nil && f.MTime >= r.ctl.MTime && !outs.has(rel) && !Scratch(rel) {
				outs.add(rel)
			}
		}
		p.Outputs = outs.list
		p.Note = lstName + " is not older than " + ctl
		if p.BasedOn = BasedOnNames(abs); len(p.BasedOn) > 0 {
			p.Note += "; based on " + strings.Join(p.BasedOn, ", ") + " (; based_on:)"
		}
		out = append(out, p)
	}
	return out
}

// nmfeCmd is the run as a command: nmfe of the version the listing names (nmfe75 when it names none), in the
// control stream's folder.
func nmfeCmd(lst, dir, ctl, lstName string) string {
	nmfe := "nmfe75"
	if v := nonmemVersion(lst); v != "" {
		nmfe = "nmfe" + v
	}
	cmd := nmfe + " " + ctl + " " + lstName
	if dir != "." {
		cmd = "cd " + toolcall.ShellJoin([]string{dir}) + " && " + cmd
	}
	return cmd
}

var nonmemVersionLine = regexp.MustCompile(`NONMEM\)?\s+VERSION\s+7\.(\d)`)

// nonmemVersion: "75" for a listing that says NONMEM VERSION 7.5.x in its first lines, "" otherwise.
func nonmemVersion(lst string) string {
	f, err := os.Open(lst)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 0; sc.Scan() && n < 100; n++ {
		if m := nonmemVersionLine.FindStringSubmatch(sc.Text()); m != nil {
			return "7" + m[1]
		}
	}
	return ""
}

var (
	tableFile = regexp.MustCompile(`(?i)\bFILE\s*=\s*("[^"]+"|'[^']+'|\S+)`)
	msfoFile  = regexp.MustCompile(`(?i)\bMSFO\s*=\s*("[^"]+"|'[^']+'|\S+)`)
)

// nonmemWrites are the files a control stream says NONMEM writes, as it names them (relative to the run's
// folder): FILE= of each $TABLE record and MSFO= of $ESTIMATION, a record running over lines until the next $.
func nonmemWrites(ctl string) []string {
	b, err := os.ReadFile(ctl)
	if err != nil {
		return nil
	}
	var out []string
	rec := ""
	for _, line := range strings.Split(string(b), "\n") {
		if i := strings.Index(line, ";"); i >= 0 {
			line = line[:i] // a comment
		}
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "$") {
			rec = strings.ToUpper(strings.Fields(t)[0])
		}
		var re *regexp.Regexp
		switch {
		case strings.HasPrefix(rec, "$TAB"):
			re = tableFile
		case strings.HasPrefix(rec, "$EST"):
			re = msfoFile
		default:
			continue
		}
		for _, m := range re.FindAllStringSubmatch(t, -1) {
			if name := strings.Trim(m[1], `"'`); name != "" && !filepath.IsAbs(name) {
				out = append(out, name)
			}
		}
	}
	return out
}

var basedOnLine = regexp.MustCompile(`^\s*;\s*based_on\s*:\s*(\S+)`)

// BasedOnNames are the runs a control stream names in `; based_on:` lines of its header (the first 200 lines),
// without .mod/.ctl; none for a file that is not one. The recorder's one reader of these lines: publish's
// corpus hook (recordermod) and the NONMEM analyser both use it.
func BasedOnNames(file string) []string {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	var names []string
	sc := bufio.NewScanner(f)
	for n := 0; sc.Scan() && n < 200; n++ { // the header of a control stream; a data file never says it
		if m := basedOnLine.FindStringSubmatch(sc.Text()); m != nil {
			names = append(names, strings.TrimSuffix(strings.TrimSuffix(m[1], ".mod"), ".ctl"))
		}
	}
	return names
}
