package oxibin

// install.go places the pinned binary in the machine's cache: `cockpit index install [--from FILE]`.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

// releaseBase is where the cockpit's own releases serve their assets: <releaseBase><tag>/<asset>. A variable for a
// test only.
var releaseBase = "https://github.com/kton-protocol/kton-cockpit/releases/download/"

// goos and goarch are the platform Install places a binary for. Variables for a test only.
var goos, goarch = runtime.GOOS, runtime.GOARCH

// maxBytes bounds a download: the largest pinned binary is 22 MB.
const maxBytes = 256 << 20

// client fetches the binary. Network access is Go's own, no curl.
var client = &http.Client{Timeout: 10 * time.Minute}

// releaseTag is a cockpit release's tag; a build without one ("(devel)", a commit) has no release asset to try.
var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// Dir is where the pinned binary is placed: <UserCacheDir>/kton-cockpit/oxigraph/<Version>, the cockpit's machine
// cache (config.MachineDir). Deleting it loses nothing `cockpit index install` does not place again.
func Dir() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no cache directory for the Oxigraph binary: %w", err)
	}
	return filepath.Join(root, "kton-cockpit", "oxigraph", Version), nil
}

// path is where the binary of p is placed in dir.
func path(dir string, p Pin) string {
	if p.OS == "windows" {
		return filepath.Join(dir, "oxigraph.exe")
	}
	return filepath.Join(dir, "oxigraph")
}

// ErrNotInstalled says the pinned binary of this platform is not in the cache.
var ErrNotInstalled = errors.New("the Oxigraph binary is not installed")

// MismatchError says a binary's bytes are not the pinned ones. Nothing is placed or run.
type MismatchError struct {
	Source string // the file or URL the bytes came from, or the installed binary's path
	Pin    Pin
	Got    string // their sha256
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("%s has sha256 %s, not the pinned %s of Oxigraph %s for %s/%s (%s): refused. "+
		"Download it again (cockpit index install), or take the cockpit release's asset %s, check it against the "+
		"release's SHA256SUMS, and give it with cockpit index install --from FILE",
		e.Source, e.Got, e.Pin.SHA256, Version, e.Pin.OS, e.Pin.Arch, UpstreamRelease, e.Pin.Asset())
}

// Installed is the path of this platform's binary in the cache, after its bytes were checked against the pin. It
// is ErrNotInstalled when there is none (the message names `cockpit index install`), a *MismatchError when the file
// there is other bytes, and an *UnknownPlatformError where no binary is pinned.
func Installed() (string, Pin, error) {
	p, err := For(goos, goarch)
	if err != nil {
		return "", p, err
	}
	dir, err := Dir()
	if err != nil {
		return "", p, err
	}
	bin := path(dir, p)
	got, err := fileSHA256(bin)
	if errors.Is(err, os.ErrNotExist) {
		return "", p, fmt.Errorf("%w (%s): run cockpit index install, which places the pinned Oxigraph %s there", ErrNotInstalled, bin, Version)
	}
	if err != nil {
		return "", p, err
	}
	if got != p.SHA256 {
		return "", p, &MismatchError{Source: bin, Pin: p, Got: got}
	}
	return bin, p, nil
}

// Present says a file is where this platform's binary is placed, without reading it (Installed checks it).
func Present() bool {
	p, err := For(goos, goarch)
	if err != nil {
		return false
	}
	dir, err := Dir()
	if err != nil {
		return false
	}
	fi, err := os.Stat(path(dir, p))
	return err == nil && fi.Mode().IsRegular()
}

// Options are what Install takes.
type Options struct {
	// From is a file to place instead of downloading one: the cockpit release's asset, or upstream's binary.
	From string
	// CockpitVersion is the running cockpit's version. When it is a release tag, that release's asset is
	// tried before upstream.
	CockpitVersion string
	// Progress, when set, gets a line for each source tried.
	Progress io.Writer
}

// Result is what Install did.
type Result struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	SHA256  string `json:"sha256"`
	// Source is the file or URL the bytes came from; empty when the binary was already there.
	Source  string `json:"source,omitempty"`
	Already bool   `json:"already"`
	// Tried are the sources tried before Source, each with why it was not taken.
	Tried []string `json:"tried,omitempty"`
}

// Install places this platform's pinned binary in Dir. With From it takes that file; without, the asset of the
// running cockpit's release (when CockpitVersion is a release tag), then upstream's release. Every source is checked
// against the same pinned sha256, and bytes that differ are refused (*MismatchError), not placed and not replaced by
// another source's: only a source that cannot be fetched is gone past. A binary already there with the pinned bytes
// is kept (Already).
func Install(ctx context.Context, o Options) (Result, error) {
	p, err := For(goos, goarch)
	if err != nil {
		return Result{}, err
	}
	dir, err := Dir()
	if err != nil {
		return Result{}, err
	}
	bin := path(dir, p)
	res := Result{Path: bin, Version: Version, OS: p.OS, Arch: p.Arch, SHA256: p.SHA256}
	if got, err := fileSHA256(bin); err == nil && got == p.SHA256 {
		res.Already = true
		return res, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return res, err
	}
	say := func(format string, a ...any) {
		if o.Progress != nil {
			fmt.Fprintf(o.Progress, format+"\n", a...)
		}
	}
	if o.From != "" {
		f, err := os.Open(o.From)
		if err != nil {
			return res, fmt.Errorf("--from: %w", err)
		}
		defer f.Close()
		res.Source = o.From
		return res, place(f, o.From, p, bin)
	}
	var sources []string
	if releaseTag.MatchString(o.CockpitVersion) {
		sources = append(sources, releaseBase+o.CockpitVersion+"/"+p.Asset())
	} else {
		res.Tried = append(res.Tried, fmt.Sprintf("the cockpit's release asset: this cockpit is %q, no release", o.CockpitVersion))
	}
	sources = append(sources, p.URL())
	for _, u := range sources {
		say("fetching %s", u)
		err := fetch(ctx, u, p, bin)
		var mm *MismatchError
		if err == nil {
			res.Source = u
			return res, nil
		}
		if errors.As(err, &mm) || ctx.Err() != nil {
			return res, err
		}
		say("  not there: %v", err)
		res.Tried = append(res.Tried, fmt.Sprintf("%s: %v", u, err))
	}
	return res, fmt.Errorf("no source of Oxigraph %s for %s/%s could be fetched (%v); download %s from the cockpit "+
		"release or %s from %s, then cockpit index install --from FILE", Version, p.OS, p.Arch, res.Tried, p.Asset(), p.Upstream, UpstreamRelease)
}

// fetch downloads u and places it as bin when its bytes are the pin's.
func fetch(ctx context.Context, u string, p Pin, bin string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "kton-cockpit")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", resp.Status)
	}
	return place(resp.Body, u, p, bin)
}

// place writes r beside bin, checks its sha256 against p, and only then renames it to bin, executable.
func place(r io.Reader, source string, p Pin, bin string) error {
	tmp, err := os.CreateTemp(filepath.Dir(bin), ".oxigraph-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, maxBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", source, err)
	}
	if n > maxBytes {
		return fmt.Errorf("%s is larger than %d MiB: no Oxigraph binary", source, maxBytes>>20)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != p.SHA256 {
		return &MismatchError{Source: source, Pin: p, Got: got}
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), bin)
}

func fileSHA256(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
