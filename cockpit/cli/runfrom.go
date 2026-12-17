package cli

// runfrom.go is a run folder started from somebody's record: `cockpit run new <slug> --from
// sha256:<foton>`. It is the lookup uat/e2e.sh did by hand — read the foton, follow each input's
// commit-pinned locator, check the bytes against the hash the record names — so that re-running
// another party's work starts from exactly what they started from, or does not start.
//
// After `cockpit run <slug>`, reproductionReport compares the outputs with the record's and, when
// the bytes agree, prints the `say` that claims it. It does not say it: a claim is a verb.

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/executor"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

const reproducesLine = cockpit.ReproducesLine

func runNewFromFoton(ctx context.Context, slug, id string) error {
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	r := binaries.New(cfg)
	// As ask, the record is read past a federation source that cannot be read, and each such source is
	// said on stderr (SPEC §9.8): a record not found may be in one.
	ctx, unread := binaries.ReadPast(ctx)
	rec, err := r.FotonByID(ctx, id)
	for _, u := range unread() {
		fmt.Fprintln(os.Stderr, graphicOnly(cockpit.UnreadLine(u)))
	}
	if err != nil {
		return fmt.Errorf("%v — a peer's records are read through federation.sources", err)
	}
	if rec.SignerKeyID == "" {
		return fmt.Errorf("%s is signed by no key in this repository's trust tiers — take the peer's keys in first: cockpit trust add <tier> <peer>", id)
	}
	// A foton/v1 record names no locators itself: they are signed beside it (kton-locator/v1), and
	// only those a key of the trust tiers signed are tried.
	locs, err := verify.Locators(ctx, r, cfg, id)
	if err != nil {
		return fmt.Errorf("reading the locators of %s: %w", id, err)
	}
	addLocators(rec, locs)
	// A record made by `cockpit run` is a run folder already: `cd <dir> && <entry>` over files
	// under <dir>. It is laid out again as one, so the clone runs the same command.
	files, script, body := layoutOf(rec)
	// A record's paths are whatever its signer wrote; the run folder is made from them, so one that would
	// place a file, or make a folder, outside it is refused before anything is written.
	if err := staysInside(rec, files); err != nil {
		return err
	}
	dst := filepath.Join(cfg.RepoRoot, runsRel(cfg), slug)
	if _, serr := os.Stat(dst); serr == nil {
		return fmt.Errorf("%s/%s already exists", runsRel(cfg), slug)
	}
	made := false
	defer func() {
		if !made {
			os.RemoveAll(dst)
		}
	}()

	for _, in := range files {
		b, from, err := cockpit.FetchVerified(ctx, in.Hash, in.URI)
		if err != nil {
			return fmt.Errorf("input %s: %w", in.Path, err)
		}
		to := filepath.Join(dst, filepath.FromSlash(in.to))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return err
		}
		fmt.Printf("  %-40s %s  (%s)\n", graphicOnly(in.to), graphicOnly(in.Hash), graphicOnly(from))
	}
	if body != "" {
		if err := os.WriteFile(filepath.Join(dst, script), []byte(body), 0o644); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Join(dst, "out"), 0o755); err != nil {
		return err
	}
	note := fmt.Sprintf("# %s\n\n%s%s\nSigned by: keyid %s\nRecorded in: %s\nCommand: %s\n\n## What I am trying\n\nTo reproduce it.\n",
		slug, reproducesLine, id, rec.SignerKeyID, orNone(rec.EnvRef), rec.Cmd)
	if err := os.WriteFile(filepath.Join(dst, "RUN.md"), []byte(note), 0o644); err != nil {
		return err
	}
	made = true

	fmt.Printf("\n%s/%s — every input matches the hash %s records\n", runsRel(cfg), slug, cliargs.ID(id))
	fmt.Printf("  %-11s %s\n", script, graphicOnly(rec.Cmd))
	fmt.Print(whereItRan(rec.EnvRef, cfg.Raw.Execution.Image))
	fmt.Printf("\n  then:  cockpit run %s\n", slug)
	return nil
}

// whereItRan is what `run new --from` says about where a record ran, against the image pinned here:
// an image other than the pinned one with the pin that runs there, a machine without one (ADR-028
// item 8), nothing when it ran where this repository runs.
func whereItRan(envRef, pinned string) string {
	switch {
	case strings.HasPrefix(envRef, executor.HostPrefix):
		// A machine is not something the cockpit can pin or start again.
		return fmt.Sprintf("\n  it ran on   %s — a machine, which the cockpit cannot pin or start again\n", graphicOnly(envRef))
	case envRef != "" && envRef != pinned:
		return fmt.Sprintf("\n  it ran in   %s\n  you pin     %s\n  to run where it ran:  cockpit pin %s\n",
			graphicOnly(envRef), graphicOnly(orNone(pinned)), graphicOnly(strings.TrimPrefix(envRef, "oci://")))
	}
	return ""
}

// addLocators adds to each input of rec the signed locators of its bytes.
func addLocators(rec *binaries.FotonDetail, locs []verify.Locator) {
	for i, in := range rec.Inputs {
		for _, l := range locs {
			if l.Hash == in.Hash && (l.Path == "" || l.Path == in.Path) {
				rec.Inputs[i].URI = append(rec.Inputs[i].URI, l.Fetchable()...)
			}
		}
	}
}

type placed struct {
	binaries.FotonFile
	to string // where it goes inside the run folder
}

var cdPrefix = regexp.MustCompile(`^cd (\S+) && (.+)$`)

// layoutOf decides where a record's inputs go in a run folder and what runs them. A run-folder
// record keeps its shape; any other record keeps its paths under inputs/ and gets a run.sh that makes
// the folders its outputs go in (the command may write one no input is in), runs its command there and
// moves its outputs into out/ — moved, so a second run does not take them for inputs.
func layoutOf(rec *binaries.FotonDetail) (files []placed, script, body string) {
	if m := cdPrefix.FindStringSubmatch(rec.Cmd); m != nil {
		dir, rest := m[1]+"/", m[2]
		ok := true
		for _, in := range rec.Inputs {
			ok = ok && strings.HasPrefix(in.Path, dir)
		}
		for _, e := range entrypoints {
			if ok && rest == e.cmd(e.name) {
				for _, in := range rec.Inputs {
					files = append(files, placed{in, strings.TrimPrefix(in.Path, dir)})
				}
				return files, e.name, ""
			}
		}
	}
	for _, in := range rec.Inputs {
		files = append(files, placed{in, path.Join("inputs", in.Path)})
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# The command %s recorded, run where its inputs are; its outputs then go to out/.\n", cliargs.ID(rec.ID))
	b.WriteString("set -e\ncd inputs\n")
	made := map[string]bool{".": true}
	for _, o := range rec.Outputs {
		if d := path.Dir(path.Clean(o.Path)); !made[d] && !path.IsAbs(d) {
			made[d] = true
			fmt.Fprintf(&b, "mkdir -p %q\n", d)
		}
	}
	fmt.Fprintf(&b, "%s\n", rec.Cmd)
	for _, o := range rec.Outputs {
		fmt.Fprintf(&b, "mv %q ../out/\n", o.Path)
	}
	return files, "run.sh", b.String()
}

// staysInside refuses a record whose files would be placed outside the run folder, or whose outputs
// name a path outside the folder run.sh runs in: a path that is absolute or climbs above it.
func staysInside(rec *binaries.FotonDetail, files []placed) error {
	leaves := func(p string) bool {
		c := path.Clean(p)
		return path.IsAbs(p) || c == "." || c == ".." || strings.HasPrefix(c, "../")
	}
	for _, f := range files {
		if leaves(f.to) {
			return fmt.Errorf("input %s: a path outside the run folder — refusing", graphicOnly(f.Path))
		}
	}
	for _, o := range rec.Outputs {
		if leaves(o.Path) {
			return fmt.Errorf("output %s: a path outside the run folder — refusing", graphicOnly(o.Path))
		}
	}
	return nil
}

// reproductionReport runs after `cockpit run <slug>` of a folder made from a record: same bytes,
// and the say that claims it; different bytes, and which.
func reproductionReport(ctx context.Context, cfg *config.Config, rel string, out *cockpit.PublishResult) {
	theirID := reproducesOf(filepath.Join(cfg.RepoRoot, filepath.FromSlash(rel), "RUN.md"))
	if theirID == "" {
		return
	}
	rec, err := binaries.New(cfg).FotonByID(ctx, theirID)
	if err != nil {
		fmt.Printf("\ncannot compare with %s: %s\n", cliargs.ID(theirID), graphicOnly(err.Error()))
		return
	}
	mine := map[string]string{} // hash -> my path
	for p, h := range out.OutputHashes {
		mine[h] = p
	}
	var same, differ []string
	for _, o := range rec.Outputs {
		if p, ok := mine[o.Hash]; ok {
			same = append(same, p)
		} else {
			differ = append(differ, o.Path)
		}
	}
	sort.Strings(differ)
	if len(differ) == 0 && len(same) > 0 {
		fmt.Printf("\nsame bytes as %s — every output it records. To claim it (the cockpit measures the level):\n", cliargs.ID(theirID))
		fmt.Printf("  cockpit say reproduces %s\n", rel)
		return
	}
	fmt.Printf("\nnot the same bytes as %s: %d of its %d output(s) differ (%s)\n",
		cliargs.ID(theirID), len(differ), len(rec.Outputs), graphicList(differ, ", "))
}

func reproducesOf(runMD string) string { return cockpit.RunReproduces(runMD) }

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
