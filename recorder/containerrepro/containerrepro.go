// Package containerrepro makes one recorded file version again, in containers, and says whether the
// bytes are the same: `cockpit recorder reproduce --unpublished -project P -path F [-sha H]` (ADR-033
// section 10), for a recording that was never published. It is what the retired kton-repro did.
//
// ktonwatch plans it (/api/reproplan): the call that made the file runs again; its inputs come
// from the CAS, or are made again by the calls that made them. An empty working directory gets
// only the files from the CAS. Every planned call runs in a container of its own, chosen by the
// tool: R and Quarto in the R image, NONMEM in the NONMEM image. No network, the invoking user,
// no capabilities. The stand-ins (kton-call) are in every container, ahead on PATH: a call
// whose key is known and whose outputs are kept is put in place instead of computed, except the
// call the reproduction is about. kton names no image of its own (ADR-024): the images come from the
// flags, else from KTON_REPRO_IMAGE_R and KTON_REPRO_IMAGE_NONMEM; a planned call whose image nobody
// named is not run, and the result says so. The result goes to <out>/<stamp>-<name>/kton-repro.json, the
// file ktonwatch's story reads (watch/reproductions.go).
package containerrepro

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// ResultFile is the name of the result in the reproduction's folder; the extension and the story read it.
const ResultFile = "kton-repro.json"

type runResult struct {
	Tool    string  `json:"tool"`
	Cwd     string  `json:"cwd"`
	Image   string  `json:"image"`
	ImageID string  `json:"image_id"`
	Seconds float64 `json:"seconds"`
	Exit    int     `json:"exit"`
	Reused  bool    `json:"reused,omitempty"` // put in place from the CAS by the stand-in
	Target  bool    `json:"target,omitempty"`
}

// Report is what ResultFile holds.
type Report struct {
	Target     string            `json:"target"`
	Recorded   string            `json:"recorded"`
	Reproduced string            `json:"reproduced"`
	Same       bool              `json:"same"`
	Compare    *watch.Comparison `json:"compare,omitempty"` // when the bytes differ: provisional, numbers within a tolerance
	Dir        string            `json:"dir"`
	Runs       []runResult       `json:"runs"`
	Plan       watch.ReproPlan   `json:"plan"`
}

// The variables the images come from when no flag names them. There is no built-in image.
const (
	EnvImageR      = "KTON_REPRO_IMAGE_R"
	EnvImageNonmem = "KTON_REPRO_IMAGE_NONMEM"
)

// Options are the flags of `recorder reproduce --unpublished`, with kton-repro's defaults (but no image).
type Options struct {
	Project, Path, SHA string
	Watch              string  // ktonwatch
	CAS                string  // the recorder's CAS
	Out                string  // where reproductions go
	ImageR             string  // image for Rscript, R, quarto and any other tool; "" means EnvImageR
	ImageNonmem        string  // image for nmfe; "" means EnvImageNonmem
	RTol               float64 // relative tolerance for numbers when the bytes differ
	License            string  // NONMEM licence, mounted read-only
}

// Flags puts the options on fs with kton-repro's names and defaults; the images have none.
func Flags(fs *flag.FlagSet) *Options {
	home, _ := os.UserHomeDir()
	cache := filepath.Join(home, ".cache", "kton-cockpit")
	o := &Options{}
	fs.StringVar(&o.Project, "project", "", "the project directory")
	fs.StringVar(&o.Path, "path", "", "the file to make again (absolute, or relative to the project)")
	fs.StringVar(&o.SHA, "sha", "", "the version (default: the latest one a call wrote)")
	fs.StringVar(&o.Watch, "watch", "http://127.0.0.1:8378", "ktonwatch")
	fs.StringVar(&o.CAS, "cas", filepath.Join(cache, "cas"), "the CAS")
	fs.StringVar(&o.Out, "out", filepath.Join(cache, "repro"), "where reproductions go")
	fs.StringVar(&o.ImageR, "image-r", "", "image for Rscript, R, quarto and any other tool (else $"+EnvImageR+"; no default)")
	fs.StringVar(&o.ImageNonmem, "image-nonmem", "", "image for nmfe (else $"+EnvImageNonmem+"; no default)")
	fs.Float64Var(&o.RTol, "rtol", 1e-3, "relative tolerance for numbers when the bytes differ (provisional, until a spectrum brings its own)")
	fs.StringVar(&o.License, "nonmem-license", filepath.Join(home, ".local", "opt", "nm751", "license", "nonmem.lic"), "NONMEM licence, mounted read-only")
	return o
}

// image: the image a planned call runs in, chosen by its tool, from the flag, else from the variable; with the
// flag and the variable to name when it is "".
func (o *Options) image(argv []string) (img, flagName, env string) {
	img, flagName, env = o.ImageR, "image-r", EnvImageR
	if len(argv) > 0 && strings.HasPrefix(argv[0], "nmfe") {
		img, flagName, env = o.ImageNonmem, "image-nonmem", EnvImageNonmem
	}
	if img == "" {
		img = os.Getenv(env)
	}
	return img, flagName, env
}

// ErrNotSame: the file was not made again with the recorded bytes, nor within the tolerance (or it could
// not be made); what happened is printed and in the result file.
var ErrNotSame = errors.New("not reproduced")

// Run carries the plan out, printing what it does to out, and writes the result file. It returns the
// report and ErrNotSame when the file was not made again with the same bytes (or within the tolerance).
func Run(o *Options, out io.Writer) (*Report, error) {
	if o.Project == "" || o.Path == "" {
		return nil, errors.New("-project and -path are needed")
	}
	path := o.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(o.Project, path)
	}
	home, _ := os.UserHomeDir()

	var plan watch.ReproPlan
	q := url.Values{"project": {o.Project}, "path": {path}, "sha": {o.SHA}}
	if err := getJSON(o.Watch+"/api/reproplan?"+q.Encode(), &plan); err != nil {
		return nil, fmt.Errorf("no plan: %v", err)
	}
	if len(plan.Lost) > 0 {
		return nil, fmt.Errorf("%w: %s cannot be made, missing: %s", ErrNotSame, plan.Target.Rel, strings.Join(plan.Lost, ", "))
	}
	var calls []watch.Call
	if err := getJSON(o.Watch+"/api/calls?"+url.Values{"project": {o.Project}}.Encode(), &calls); err != nil {
		return nil, fmt.Errorf("no calls: %v", err)
	}
	stamp := time.Now().Format("20060102-150405")
	dir := filepath.Join(o.Out, stamp+"-"+filepath.Base(path))
	work, kton := filepath.Join(dir, "work"), filepath.Join(dir, "kton")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(kton, "stubs"), 0o755); err != nil {
		return nil, err
	}

	// the stand-in and its names, as the containers see them
	callBin, err := exec.LookPath("kton-call")
	if err != nil {
		callBin = filepath.Join(home, ".local", "bin", "kton-call")
	}
	for _, t := range []string{"nmfe74", "nmfe75", "nmfe76", "execute", "vpc", "bootstrap", "scm", "sse", "bbi"} {
		if err := os.Symlink("/kton/bin/kton-call", filepath.Join(kton, "stubs", t)); err != nil {
			return nil, err
		}
	}
	b, _ := json.Marshal(calls) // the stand-in uses Argv, Reads[].Rel and the hashes
	if err := os.WriteFile(filepath.Join(kton, "calls.json"), b, 0o644); err != nil {
		return nil, err
	}

	cas := &toolcall.CAS{Dir: o.CAS}
	for _, f := range plan.Put {
		dst := filepath.Join(work, f.Rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := copyFile(cas.Path(f.SHA256), dst); err != nil {
			return nil, err
		}
	}
	fmt.Fprintf(out, "recorder reproduce: %s (sha256 %s) in %s\n  %d files from the store, %d calls\n", plan.Target.Rel, plan.Target.SHA256[:12], dir, len(plan.Put), len(plan.Run))

	rep := &Report{Target: plan.Target.Rel, Recorded: plan.Target.SHA256, Dir: dir, Plan: plan}
	// a call whose image nobody named is not run, and then none is: the file cannot be made
	var need []string
	for _, r := range plan.Run {
		if img, fl, env := o.image(r.Argv); img == "" {
			rep.Runs = append(rep.Runs, runResult{Tool: r.Tool, Cwd: r.Cwd, Exit: -1, Target: r.Target})
			fmt.Fprintf(out, "  → %-40s not run: no image named (-%s or %s)\n", r.Tool, fl, env)
			if say := "-" + fl + " or " + env; !slices.Contains(need, say) {
				need = append(need, say)
			}
		}
	}
	if len(need) > 0 {
		jb, _ := json.MarshalIndent(rep, "", " ")
		if err := os.WriteFile(filepath.Join(dir, ResultFile), jb, 0o644); err != nil {
			return rep, err
		}
		fmt.Fprintf(out, "= %s: not produced, no image named: give %s\n", plan.Target.Rel, strings.Join(need, "; "))
		return rep, fmt.Errorf("%w: %s: no image named: give %s", ErrNotSame, plan.Target.Rel, strings.Join(need, "; "))
	}
	targetKey := ""
	for _, r := range plan.Run {
		if r.Target {
			targetKey = r.Key
		}
	}
	uid := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	for _, r := range plan.Run {
		for _, d := range r.Dirs {
			if err := os.MkdirAll(filepath.Join(work, d), 0o755); err != nil {
				return nil, err
			}
		}
		img, _, _ := o.image(r.Argv)
		args := []string{"run", "--rm", "--network", "none", "--user", uid, "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
			"-e", "HOME=/tmp", "-e", "KTON_CAS=/kton/cas", "-e", "KTON_CALLS=/kton/calls.json", "-e", "KTON_NO_REUSE=" + targetKey,
			"-e", "KTON_WATCH=http://unreachable.invalid",
			"-v", work + ":/work", "-w", filepath.Join("/work", r.Cwd),
			"-v", o.CAS + ":/kton/cas:ro", "-v", callBin + ":/kton/bin/kton-call:ro",
			"-v", filepath.Join(kton, "stubs") + ":/kton/stubs:ro", "-v", filepath.Join(kton, "calls.json") + ":/kton/calls.json:ro"}
		switch {
		case strings.HasPrefix(r.Argv[0], "nmfe"):
			if _, err := os.Stat(o.License); err == nil {
				args = append(args, "-v", o.License+":/opt/nm/license/nonmem.lic:ro")
			}
		case r.Argv[0] == "Rscript" || r.Argv[0] == "R" || r.Argv[0] == "quarto":
		default:
			// no image for this tool here: the stand-in may still put it in place from the CAS
		}
		args = append(args, "--entrypoint", "sh", img, "-c", `PATH=/kton/stubs:$PATH; export PATH; exec "$@"`, "sh")
		args = append(args, r.Argv...)
		fmt.Fprintf(out, "  → %-40s in %-8s (%s)\n", r.Tool, "/"+r.Cwd, shortImg(imageName(img)))
		t0 := time.Now()
		cmd := exec.Command("docker", args...)
		var stderr bytes.Buffer
		cmd.Stdout = io.Discard
		cmd.Stderr = io.MultiWriter(&stderr, prefixWriter{out, "      "})
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			code = -1
		}
		res := runResult{Tool: r.Tool, Cwd: r.Cwd, Image: img, ImageID: imageID(img), Seconds: time.Since(t0).Seconds(), Exit: code,
			Reused: strings.Contains(stderr.String(), "from the store"), Target: r.Target}
		rep.Runs = append(rep.Runs, res)
		if code != 0 {
			fmt.Fprintf(out, "    exited with %d\n", code)
			break
		}
	}
	rep.Reproduced = sha256File(filepath.Join(work, plan.Target.Rel))
	rep.Same = rep.Reproduced == strings.TrimPrefix(plan.Target.SHA256, "sha256:")
	if !rep.Same && rep.Reproduced != "" {
		a, errA := os.ReadFile(cas.Path(plan.Target.SHA256))
		b, errB := os.ReadFile(filepath.Join(work, plan.Target.Rel))
		if errA == nil && errB == nil {
			c := watch.CompareFiles(a, b, o.RTol)
			rep.Compare = &c
		}
	}
	jb, _ := json.MarshalIndent(rep, "", " ")
	if err := os.WriteFile(filepath.Join(dir, ResultFile), jb, 0o644); err != nil {
		return rep, err
	}
	switch {
	case rep.Reproduced == "":
		fmt.Fprintf(out, "= %s: not produced\n", plan.Target.Rel)
		return rep, ErrNotSame
	case rep.Same:
		fmt.Fprintf(out, "= %s: reproduziert, dieselben Bytes ✓\n", plan.Target.Rel)
	case rep.Compare != nil && rep.Compare.Verdict == "within":
		fmt.Fprintf(out, "= %s: other bytes, but within the tolerance %g (provisional comparison): largest difference %.2g, %s\n",
			plan.Target.Rel, o.RTol, rep.Compare.MaxRel, rep.Compare.Where)
	default:
		fmt.Fprintf(out, "= %s: different, %s instead of %s\n", plan.Target.Rel, rep.Reproduced[:12], plan.Target.SHA256[:12])
		if c := rep.Compare; c != nil {
			if c.Where != "" {
				fmt.Fprintf(out, "  %s; largest difference %.2g, %s\n", c.Note, c.MaxRel, c.Where)
			} else {
				fmt.Fprintf(out, "  %s\n", c.Note)
			}
		}
		return rep, ErrNotSame
	}
	return rep, nil
}

type prefixWriter struct {
	w io.Writer
	p string
}

func (w prefixWriter) Write(b []byte) (int, error) {
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			fmt.Fprintln(w.w, w.p+l)
		}
	}
	return len(b), nil
}

func shortImg(i string) string {
	if k := strings.Index(i, "@sha256:"); k > 0 {
		return i[:k] + "@" + i[k+8:k+20]
	}
	return i
}

func imageID(img string) string {
	out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", img).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func getJSON(u string, v any) error {
	c := http.Client{Timeout: 120 * time.Second}
	resp, err := c.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func sha256File(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// imageName: a readable name for an image given by id
func imageName(img string) string {
	if !strings.HasPrefix(img, "sha256:") {
		return img
	}
	out, err := exec.Command("docker", "image", "inspect", "--format", "{{range .RepoTags}}{{.}} {{end}}{{range .RepoDigests}}{{.}} {{end}}", img).Output()
	if f := strings.Fields(string(out)); err == nil && len(f) > 0 {
		return strings.SplitN(f[0], "@", 2)[0] + "@" + img[7:19]
	}
	return img[:19]
}
