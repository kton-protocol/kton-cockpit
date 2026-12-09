package cockpit

// foton.go is one foton for a caller that works with its files (a recorder checking a step out, `run
// new --from`): its files with their roles, hashes and signed locators, its command and its corpus
// (Foton), and its files fetched by those locators and checked against the record (FetchFoton,
// FetchVerified). SPEC §12.3.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// The roles a file has in a foton.
const (
	RoleIn  = "in"
	RoleOut = "out"
)

// Foton is one foton as a caller that works with its files needs it.
type Foton struct {
	ID          string `json:"id"`
	Kind        string `json:"kind,omitempty"`
	Cmd         string `json:"cmd,omitempty"`
	Environment string `json:"environment,omitempty"`
	EnvRef      string `json:"envRef,omitempty"`
	// SignerKeyID is the key of this repository's trust tiers that verified the record, "" when none did.
	SignerKeyID string `json:"signerKeyId,omitempty"`
	// Files are the inputs, then the outputs, in the record's order.
	Files []FotonFile `json:"files"`
	// Corpus is what the publish named as its basis (PublishRequest.Corpus), read from the manifest the
	// publish recorded as an input (CorpusFile). Empty when the record has none.
	Corpus     []string `json:"corpus,omitempty"`
	CorpusFile string   `json:"corpusFile,omitempty"`
	// CorpusProblem says why a corpus manifest the record names could not be read; Corpus is then empty.
	CorpusProblem string `json:"corpusProblem,omitempty"`
}

// FotonFile is one file of a foton: its path in the record (relative to the directory the work ran in),
// its role, its hash, and where its bytes can be fetched: the locators the record carries, then those a
// key of the trust tiers signed beside it (kton-locator/v1), in that order.
type FotonFile struct {
	Path     string   `json:"path"`
	Role     string   `json:"role"`
	Hash     string   `json:"hash"`
	Locators []string `json:"locators,omitempty"`
}

// Foton reads one foton by its id.
func (c *Cockpit) Foton(ctx context.Context, id string) (*Foton, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return fotonFiles(ctx, cfg, c.reader(cfg), id)
}

// corpusManifest is where publish writes the corpus manifest: <base>/corpus/<session>-<nanos>.json.
var corpusManifest = regexp.MustCompile(`(^|/)corpus/[^/]+-[0-9]+\.json$`)

func fotonFiles(ctx context.Context, cfg *config.Config, r binaries.Reader, id string) (*Foton, error) {
	if !strings.HasPrefix(id, "sha256:") {
		return nil, Refuse("argument", "", "%q is not a foton id (sha256:…)", id)
	}
	rec, err := r.FotonByID(ctx, id)
	if err != nil {
		if strings.Contains(err.Error(), "no foton") {
			return nil, Refuse("foton.unknown", "SPEC §12.3", "%v", err)
		}
		return nil, Refuse("kernel", "", "%v", err)
	}
	locs, err := verify.Locators(ctx, r, cfg, id)
	if err != nil {
		return nil, Refuse("kernel", "", "reading the locators of %s: %v", id, err)
	}
	f := &Foton{ID: rec.ID, Kind: rec.Kind, Cmd: rec.Cmd, Environment: rec.Environment, EnvRef: rec.EnvRef,
		SignerKeyID: rec.SignerKeyID, Files: []FotonFile{}}
	add := func(role string, files []binaries.FotonFile) {
		for _, in := range files {
			uris := slices.Clone(in.URI)
			for _, l := range locs {
				if l.Hash == in.Hash && (l.Path == "" || l.Path == in.Path) {
					for _, u := range l.URI {
						if !slices.Contains(uris, u) {
							uris = append(uris, u)
						}
					}
				}
			}
			f.Files = append(f.Files, FotonFile{Path: in.Path, Role: role, Hash: in.Hash, Locators: uris})
		}
	}
	add(RoleIn, rec.Inputs)
	add(RoleOut, rec.Outputs)
	for _, file := range f.Files {
		if file.Role == RoleIn && corpusManifest.MatchString(file.Path) {
			f.CorpusFile = file.Path
			f.Corpus, f.CorpusProblem = readCorpus(ctx, cfg, file)
			break
		}
	}
	return f, nil
}

// readCorpus reads a corpus manifest: from the checkout when a file there has its bytes, else by its
// locators. Either way only bytes that hash to the record are read.
func readCorpus(ctx context.Context, cfg *config.Config, file FotonFile) ([]string, string) {
	b, err := ReadRecorded(cfg.RepoRoot, file.Path, file.Hash)
	if err != nil {
		if b, _, err = FetchVerified(ctx, file.Hash, file.Locators); err != nil {
			return nil, "the corpus manifest " + file.Path + " cannot be read: " + err.Error()
		}
	}
	var m struct {
		Corpus []string `json:"corpus"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, "the corpus manifest " + file.Path + " is not one: " + err.Error()
	}
	return m.Corpus, ""
}

// fetchClient reads a locator that is plain http(s), not one a backend made.
var fetchClient = &http.Client{Timeout: 30 * time.Second}

// FetchVerified gives back the bytes behind the first locator whose bytes hash to hash, and that locator.
// A locator a backend made is fetched by that backend (backend.FetcherFor: a GitHub permalink falls back
// to the pinned commit in a clone); any other http(s) locator is read as it is. A locator that fails or
// yields other bytes is passed over for the next; when none is left the refusal is fetch.unverified.
func FetchVerified(ctx context.Context, hash string, locators []string) ([]byte, string, error) {
	if len(locators) == 0 {
		return nil, "", Refuse("fetch.unverified", "SPEC §12.3", "the record names no locator, so its bytes cannot be fetched")
	}
	var tried []string
	for _, u := range locators {
		var b []byte
		var err error
		if bf, ok := backend.FetcherFor(u); ok {
			b, err = bf.Fetch(ctx, u)
		} else {
			b, err = fetchHTTP(ctx, u)
		}
		switch {
		case err != nil:
			tried = append(tried, u+": "+err.Error())
		case core.HashBytes(b) != hash:
			tried = append(tried, u+": the bytes do not match the recorded hash")
		default:
			return b, u, nil
		}
	}
	return nil, "", Refuse("fetch.unverified", "SPEC §12.3", "no locator yields the recorded bytes:\n    %s", strings.Join(tried, "\n    "))
}

func fetchHTTP(ctx context.Context, u string) ([]byte, error) {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return nil, fmt.Errorf("not an http locator")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := fetchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<30))
}

// FetchFotonRequest says which files of a foton to fetch and where to write them.
type FetchFotonRequest struct {
	ID string `json:"id"`
	// Roles keeps the files of these roles (in, out); none keeps both.
	Roles []string `json:"roles,omitempty"`
	// Paths keeps the files of these record paths; none keeps every file Roles keeps.
	Paths []string `json:"paths,omitempty"`
	// Dir is where the files go, each at its record path under it (relative: to the process's working
	// directory). Empty: in the checkout, at its record path under Base.
	Dir string `json:"dir,omitempty"`
	// Base is, with Dir empty, the repo-relative directory the record's paths are under (the publish's
	// PublishRequest.Base); empty is the repository's root.
	Base string `json:"base,omitempty"`
	// Replace names record paths whose existing file, when it differs, may be replaced. Any other
	// existing file that differs refuses the whole call.
	Replace []string `json:"replace,omitempty"`
}

// FetchedFile is one file FetchFoton placed.
type FetchedFile struct {
	Path string `json:"path"`
	Role string `json:"role"`
	Hash string `json:"hash"`
	// To is where it is: repo-relative in the checkout, else the absolute path under Dir.
	To string `json:"to"`
	// Action is written (there was no file), replaced (a different file was, and Replace named it) or
	// unchanged (the file there already has the recorded bytes; nothing was fetched).
	Action string `json:"action"`
	// From is the locator whose bytes were taken; empty when unchanged.
	From string `json:"from,omitempty"`
}

// FetchFotonResult is what FetchFoton placed.
type FetchFotonResult struct {
	ID    string        `json:"id"`
	Files []FetchedFile `json:"files"`
}

// FetchFoton fetches a foton's files by their locators, checks each against the hash the record names
// and writes them at their record paths, in the checkout or under a directory (SPEC §12.3). It does not
// persist anything: making what it wrote durable is the caller's (Persist).
//
// It is all or nothing. Every refusal — a file no locator yields with the recorded bytes
// (fetch.unverified), a different file at a target the caller did not name in Replace (fetch.exists), a
// target publish never touches or one reached through a link (path.denied) — comes before the first byte
// is written, so a refused call writes nothing. Each file is written to a temporary file beside its
// target first, and all are renamed into place only when all are written; an I/O failure before the
// renames removes them again.
//
// The locators are the record's own and those the trust tiers signed: commit-pinned for a git backend.
// There is no content store of published outputs to try beyond them: publish keeps none (.kton/blobs
// holds what a say kept, by its own rules, SPEC §9.12).
func (c *Cockpit) FetchFoton(ctx context.Context, req FetchFotonRequest) (*FetchFotonResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	f, err := fotonFiles(ctx, cfg, c.reader(cfg), req.ID)
	if err != nil {
		return nil, err
	}
	files, err := selectFiles(f, req.Roles, req.Paths)
	if err != nil {
		return nil, err
	}
	replace := map[string]bool{}
	for _, p := range req.Replace {
		if !slices.ContainsFunc(f.Files, func(x FotonFile) bool { return x.Path == p }) {
			return nil, Refuse("argument", "", "replace names %q, which is no file of %s", p, f.ID)
		}
		replace[p] = true
	}

	// Where each file goes, and what is there now.
	var root, repoBase string
	linkRoot := cfg.RepoRoot // no link is followed below it, the base included
	if req.Dir == "" {
		repoBase = path.Clean(filepath.ToSlash(req.Base))
		if req.Base == "" {
			repoBase = "."
		}
		if !filepath.IsLocal(filepath.FromSlash(repoBase)) {
			return nil, Refuse("argument", "", "base %q is not a path inside the repository", req.Base)
		}
		root = filepath.Join(cfg.RepoRoot, filepath.FromSlash(repoBase))
	} else if root, err = filepath.Abs(req.Dir); err != nil {
		return nil, Refuse("argument", "", "dir %q: %v", req.Dir, err)
	} else {
		linkRoot = root
	}
	type plan struct {
		file  FotonFile
		abs   string
		to    string
		state string // written | replaced | unchanged
		bytes []byte
		from  string
		tmp   string
	}
	var plans []*plan
	byTarget := map[string]*plan{}
	for _, file := range files {
		if !filepath.IsLocal(filepath.FromSlash(file.Path)) {
			return nil, Refuse("path.denied", "SPEC §12.3", "%s leaves the directory it is written under", file.Path)
		}
		abs := filepath.Join(root, filepath.FromSlash(file.Path))
		if prev, dup := byTarget[abs]; dup {
			if prev.file.Hash != file.Hash {
				return nil, Refuse("argument", "", "%s is an input and an output with different bytes: name one role", file.Path)
			}
			continue
		}
		to := abs
		if req.Dir == "" {
			to = path.Join(repoBase, file.Path)
			if verr := ValidatePublishPath(cfg, to); verr != nil {
				return nil, Refuse("path.denied", "SPEC §12.3", "%v", verr)
			}
		}
		if err := noLinkBetween(linkRoot, abs); err != nil {
			return nil, Refuse("path.denied", "SPEC §12.3", "%s: %v", file.Path, err)
		}
		p := &plan{file: file, abs: abs, to: to, state: "written"}
		switch st, err := os.Lstat(abs); {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return nil, Refuse("io", "", "%s: %v", file.Path, err)
		case !st.Mode().IsRegular():
			return nil, Refuse("fetch.exists", "SPEC §12.3", "%s: something that is not a file is there; it is never replaced", to)
		default:
			b, err := os.ReadFile(abs)
			if err != nil {
				return nil, Refuse("io", "", "%s: %v", file.Path, err)
			}
			switch {
			case core.HashBytes(b) == file.Hash:
				p.state = "unchanged"
			case replace[file.Path]:
				p.state = "replaced"
			default:
				return nil, Refuse("fetch.exists", "SPEC §12.3",
					"%s holds other bytes than %s records; name it in replace to replace it", to, f.ID)
			}
		}
		byTarget[abs] = p
		plans = append(plans, p)
	}

	// Every file's bytes, checked, before anything is written.
	for _, p := range plans {
		if p.state == "unchanged" {
			continue
		}
		b, from, err := FetchVerified(ctx, p.file.Hash, p.file.Locators)
		if err != nil {
			var r *Refusal
			if errors.As(err, &r) {
				return nil, Refuse(r.Code, r.Clause, "%s (%s): %s", p.file.Path, p.file.Role, r.Reason)
			}
			return nil, err
		}
		p.bytes, p.from = b, from
	}

	// Written beside each target, then renamed into place: a failure before the renames leaves nothing.
	var made []string // directories this call created, deepest last
	undo := func() {
		for _, p := range plans {
			if p.tmp != "" {
				os.Remove(p.tmp)
			}
		}
		for i := len(made) - 1; i >= 0; i-- {
			os.Remove(made[i])
		}
	}
	for _, p := range plans {
		if p.state == "unchanged" {
			continue
		}
		dirs, err := mkdirs(filepath.Dir(p.abs))
		made = append(made, dirs...)
		if err == nil {
			p.tmp, err = writeTemp(filepath.Dir(p.abs), p.bytes)
		}
		if err != nil {
			undo()
			return nil, Refuse("io", "", "writing %s: %v — nothing was written", p.file.Path, err)
		}
	}
	out := &FetchFotonResult{ID: f.ID, Files: []FetchedFile{}}
	for _, p := range plans {
		if p.tmp != "" {
			if err := os.Rename(p.tmp, p.abs); err != nil {
				undo()
				return nil, Refuse("io", "", "placing %s: %v — the files before it in the answer's order are in place", p.file.Path, err)
			}
			p.tmp = ""
		}
		out.Files = append(out.Files, FetchedFile{Path: p.file.Path, Role: p.file.Role, Hash: p.file.Hash, To: p.to, Action: p.state, From: p.from})
	}
	return out, nil
}

// selectFiles keeps the files of the roles and paths asked for.
func selectFiles(f *Foton, roles, paths []string) ([]FotonFile, error) {
	for _, r := range roles {
		if r != RoleIn && r != RoleOut {
			return nil, Refuse("argument", "", "role %q is neither %s nor %s", r, RoleIn, RoleOut)
		}
	}
	var out []FotonFile
	for _, file := range f.Files {
		if len(roles) > 0 && !slices.Contains(roles, file.Role) {
			continue
		}
		if len(paths) > 0 && !slices.Contains(paths, file.Path) {
			continue
		}
		out = append(out, file)
	}
	for _, p := range paths {
		if !slices.ContainsFunc(out, func(x FotonFile) bool { return x.Path == p }) {
			return nil, Refuse("argument", "", "%s names no file %q of the roles asked for", f.ID, p)
		}
	}
	return out, nil
}

// noLinkBetween refuses a symbolic link on the way from root down to target (target included), so a
// file is never written through one to somewhere else.
func noLinkBetween(root, target string) error {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return err
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; nothing is written through one", cur)
		}
	}
	return nil
}

// mkdirs makes dir and its missing parents and returns the ones it made, outermost first.
func mkdirs(dir string) ([]string, error) {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil {
			break
		}
		missing = append([]string{d}, missing...)
		if filepath.Dir(d) == d {
			break
		}
	}
	var made []string
	for _, d := range missing {
		if err := os.Mkdir(d, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return made, err
		}
		made = append(made, d)
	}
	return made, nil
}

func writeTemp(dir string, b []byte) (string, error) {
	fh, err := os.CreateTemp(dir, ".kton-fetch-*")
	if err != nil {
		return "", err
	}
	_, werr := fh.Write(b)
	cerr := fh.Close()
	if err := errors.Join(werr, cerr, os.Chmod(fh.Name(), 0o644)); err != nil {
		os.Remove(fh.Name())
		return "", err
	}
	return fh.Name(), nil
}
