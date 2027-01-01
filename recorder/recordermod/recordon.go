package recordermod

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// basedOnTemplate is the template the story editor signs a new version's link with (MH 15.12.: record on adds
// it and allows based-on; the recorder module owns it, cockpit init has no vocabulary of its own for it).
//
//go:embed templates/based-on.json
var basedOnTemplate []byte

// noteTemplate and reviewsTemplate are what `note` signs and what a reviewer says about a step (T28): a note is
// the person's later sentence on a published step, an edit names the note it replaces; a review is someone
// else's statement on the step, after which a note is no longer edited, only added.
//
//go:embed templates/note.json
var noteTemplate []byte

//go:embed templates/reviews.json
var reviewsTemplate []byte

// describesTemplate and rationaleTemplate are what check-in signs a step's description and rationale with: the
// core's own (cockpit init writes them from its skeleton; a project set up otherwise may lack them), kept the same
// by TestTheRecordersTemplatesEqualTheCores.
//
//go:embed templates/describes.json
var describesTemplate []byte

//go:embed templates/rationale.json
var rationaleTemplate []byte

// differsTemplate is steps@1's differs (packages/steps, ADR-037 section 4), byte for byte (kept the same by
// TestTheRecordersDiffersIsTheStepsPackages): admitted, `reproduce --sign` signs a reproduction whose outputs
// differ as differs instead of leaving it unsigned (T37, MH 15.12.). The core signs it from its own comparison.
//
//go:embed templates/differs.json
var differsTemplate []byte

// recorderTemplates are the templates record on writes when missing and allows.
var recorderTemplates = []struct {
	name string
	body []byte
}{{"based-on", basedOnTemplate}, {"note", noteTemplate}, {"reviews", reviewsTemplate},
	{"describes", describesTemplate}, {"rationale", rationaleTemplate}, {"differs", differsTemplate}}

// andList is "a", "a and b", "a, b and c".
func andList(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// addedNames are the template names record on wrote or allowed, once each, in its order.
func addedNames(a recordOnAnswer) []string {
	var out []string
	for _, t := range recorderTemplates {
		rel := filepath.ToSlash(filepath.Join(".kton", "templates", t.name+".json"))
		if (slices.Contains(a.Templates, rel) || slices.Contains(a.Allowed, t.name)) && !slices.Contains(out, t.name) {
			out = append(out, t.name)
		}
	}
	return out
}

// `cockpit recorder record on` is the operator's act that turns the recorder on in a project (MH 14.12.,
// through ui-design): it admits the recorder in claims.allowedModules when missing, so publish signs what a
// result is based on (K3, ADR-032), and says so in one line. Nothing in init, nothing silent. The setting is
// written by the core's own `cockpit config` (this binary), which checks it and restores the file if the
// configuration no longer loads.

// cockpitBinary is the cockpit this command runs in; a test puts a stand-in.
var cockpitBinary = os.Executable

type recordOnAnswer struct {
	Admitted bool   `json:"admitted"` // this call added the recorder
	Already  bool   `json:"already"`  // it was admitted before
	Config   string `json:"config"`
	// Template is the based-on template's file when this call wrote it; BasedOn says this call allowed it.
	Template string `json:"template,omitempty"`
	BasedOn  bool   `json:"basedOn,omitempty"`
	// Templates are the recorder's template files this call wrote (based-on, note, reviews, describes, rationale, differs); Allowed are the
	// template names it added to claims.allowedTemplates.
	Templates []string `json:"templates,omitempty"`
	Allowed   []string `json:"allowed,omitempty"`
	Resumed   bool     `json:"resumed,omitempty"` // the folder's recording was off and is on again
	// Watched is "added" when this call put the project into the recorder's watched folders, "already" when it was
	// there: the shim hashes file accesses only under those folders (KTON_TRACE_HASH=@<cache>/kton-cockpit/watched)
	Watched string `json:"watched"`
	Says    string `json:"says"`
	// Note: the installed shim or hooks are not this cockpit's own, and what to do
	Note string `json:"note,omitempty"`
}

// watchedRecorded is what record on says once the project is in the watched folders.
const watchedRecorded = "this folder is recorded from now on in shells and editors started with the recorder"

// watchedRoots are the forms of the project root the watched list holds: the root, and its real path when a
// link leads to it (the shim sees the working directory as the kernel resolves it).
func watchedRoots(root string) []string {
	root = filepath.Clean(root)
	out := []string{root}
	if r, err := filepath.EvalSymlinks(root); err == nil && r != root {
		out = append(out, r)
	}
	return out
}

// watchFolder puts the project root into the recorder's watched folders (on) or takes it out, in the same list
// and through the same code as ktonwatch's /api/watched and the editor's "kton: Record this folder", so it works
// whether ktonwatch runs or not (a running one reads the changed file again). It says whether it changed it.
func watchFolder(root string, on bool) (changed bool, err error) {
	cache, err := traceCache()
	if err != nil {
		return false, fmt.Errorf("the user's cache folder: %w", err)
	}
	w := watch.WatchedIn(cache)
	for _, r := range watchedRoots(root) {
		if w.Has(r) == on {
			continue
		}
		if err := w.SetFolder(r, on); err != nil {
			return changed, err
		}
		changed = true
	}
	if on { // the shim makes no folder, and without this one it logs nothing and says nothing
		if err := os.MkdirAll(filepath.Join(cache, "kton-cockpit", "trace"), 0o755); err != nil {
			return changed, fmt.Errorf("the folder for the recordings: %w", err)
		}
	}
	return changed, nil
}

func cmdRecord(ctx context.Context, args []string) error {
	o, pos, err := parse("record", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || (pos[0] != "on" && pos[0] != "off") {
		return usage("record")
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	cfg, err := c.Config(ctx)
	c.Close()
	if err != nil {
		return err
	}
	if pos[0] == "off" {
		return recordOff(cfg.RepoRoot, o.json)
	}
	added, err := watchFolder(cfg.RepoRoot, true)
	if err != nil {
		return fmt.Errorf("recorder record on: the folder was not added to the recorded folders: %w", err)
	}
	resumed := recordResume(cfg.RepoRoot)
	a := recordOnAnswer{Config: ".kton/cockpit.config.json"}
	set := func(key string, v []string) error {
		b, _ := json.Marshal(v)
		self, err := cockpitBinary()
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, self, "config", key, string(b))
		cmd.Dir = cfg.RepoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("recorder record on: the configuration was not changed: %s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	mods := append([]string{}, cfg.Raw.Claims.AllowedModules...)
	if slices.Contains(mods, "recorder") {
		a.Already = true
	} else {
		if err := set("claims.allowedModules", append(mods, "recorder")); err != nil {
			return err
		}
		a.Admitted = true
	}
	// the recorder's templates (based-on, note, reviews, describes, rationale, differs): each written when missing (a project's own
	// is kept), then allowed, in one change of the setting. differs allowed already and no file of its own: steps@1 installed
	// brings it, and a second one beside it is not written.
	tpls := append([]string{}, cfg.Raw.Claims.AllowedTemplates...)
	var allow []string
	for _, t := range recorderTemplates {
		rel := filepath.Join(".kton", "templates", t.name+".json")
		tpl := filepath.Join(cfg.RepoRoot, rel)
		if t.name == "differs" && slices.Contains(tpls, t.name) {
			continue
		}
		if _, err := os.Stat(tpl); os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(tpl), 0o755); err != nil {
				return err
			}
			tmp := tpl + ".new"
			if err := os.WriteFile(tmp, t.body, 0o644); err != nil {
				return err
			}
			if err := os.Rename(tmp, tpl); err != nil {
				return err
			}
			a.Templates = append(a.Templates, filepath.ToSlash(rel))
			if t.name == "based-on" {
				a.Template = filepath.ToSlash(rel)
			}
		}
		if !slices.Contains(tpls, t.name) {
			allow = append(allow, t.name)
		}
	}
	if len(allow) > 0 {
		if err := set("claims.allowedTemplates", append(tpls, allow...)); err != nil {
			return err
		}
		a.Allowed = allow
		a.BasedOn = slices.Contains(allow, "based-on")
	}
	switch {
	case a.Admitted:
		a.Says = "recorder admitted in .kton/cockpit.config.json, so publish signs what results are based on"
	default:
		a.Says = "recorder already admitted in .kton/cockpit.config.json, so publish signs what results are based on"
	}
	if added := addedNames(a); len(added) > 0 {
		a.Says += "; " + andList(added) + " added, so check-in can sign descriptions and rationales, a new version is linked to the one before, notes and reviews can be signed and a reproduction that differs is signed as differs"
	}
	if a.Admitted || len(a.Templates) > 0 || len(a.Allowed) > 0 {
		// in git the configuration is shared by committing it; another backend keeps it in this folder (beta)
		if m := cfg.Raw.Repo.Mode; m == "" || m == "git" {
			files := strings.Join(append([]string{".kton/cockpit.config.json"}, a.Templates...), " ")
			a.Says += ". To share it with the others, commit it: git add " + files + " && git commit -m 'record on'"
		} else {
			a.Says += ". Nothing to commit: it is kept in this project's .kton folder"
		}
	}
	if resumed {
		a.Resumed = true
		a.Says += "; recording here again (it was off)"
	}
	a.Watched = "already"
	if added {
		a.Watched = "added"
	}
	a.Says += "; " + watchedRecorded
	if says, fix := notOwnSays(os.ReadFile, installPrefix(), runtime.GOARCH); says != "" && runtime.GOOS == "linux" {
		a.Note = says + ". To put it right: " + fix + "; then open new terminals and restart the consoles"
	}
	if cache, err := traceCache(); err == nil {
		url, _ := watchURL(realDoctorEnv())
		if says := serviceMisses(watch.WatchedIn(cache), serviceFolders, url, filepath.Clean(cfg.RepoRoot)); says != "" {
			if a.Note != "" {
				a.Note += ". Also: "
			}
			a.Note += says + ". To put it right: " + serviceMissesFix
		}
	}
	if o.json {
		return printJSON(a)
	}
	fmt.Println(a.Says)
	if a.Note != "" {
		fmt.Println("note: " + a.Note)
	}
	return nil
}

// `cockpit recorder record off` stops recording this folder (FLOWS.md part 2, F2): PAUSED beside the folder's trace,
// which the shim reads before it logs anything, so a run from now on leaves no step. It changes nothing in the
// folder that is shared: the configuration and every file stay as they are; record on records again.
func recordOff(root string, asJSON bool) error {
	dir := traceDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	removed, err := watchFolder(root, false)
	if err != nil {
		return fmt.Errorf("recorder record off: the folder was not taken out of the recorded folders: %w", err)
	}
	watched := "not watched"
	if removed {
		watched = "removed"
	}
	_, err = os.Stat(filepath.Join(dir, "PAUSED"))
	already := err == nil
	if !already {
		if err := os.WriteFile(filepath.Join(dir, "PAUSED"), []byte("cockpit recorder record off: nothing run here is recorded until record on\n"), 0o644); err != nil {
			return err
		}
	}
	says := "recording off in this folder: new runs are not recorded until `cockpit recorder record on`; it is no longer among the recorded folders, nothing shared changed"
	switch {
	case already && removed:
		says = "recording was off in this folder already; it is no longer among the recorded folders"
	case already:
		says = "recording was off in this folder already; nothing changed"
	}
	if asJSON {
		return printJSON(map[string]any{"recording": "off", "already": already, "watched": watched, "says": says})
	}
	fmt.Println(says)
	return nil
}

// recordResume takes record off back: true when it was off.
func recordResume(root string) bool {
	return os.Remove(filepath.Join(traceDir(root), "PAUSED")) == nil
}
