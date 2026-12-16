package cockpit

// foton.go is one foton for a caller that works with its files (a recorder checking a step out, `run
// new --from`): its files with their roles, hashes and signed locators, its command and its corpus
// (Foton), and its files fetched by those locators and checked against the record (FetchFoton,
// FetchVerified), for several fotons in one act too (FetchFotons). SPEC §12.3.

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
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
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
	// Signers are the keyids the record's signatures declare, verified or not: who says they signed it.
	Signers []string `json:"signers,omitempty"`
	// Source is, for a record no key of the trust tiers verified, the federation source it was read
	// from ("" when it is in this repository's own registry or no source holds it alone). It is looked
	// for only then, so the refusal can name what to trust.
	Source string `json:"source,omitempty"`
	// Files are the inputs, then the outputs, in the record's order.
	Files []FotonFile `json:"files"`
	// Corpus is what the publish named as its basis (PublishRequest.Corpus), read from the manifest the
	// publish recorded as an input (CorpusFile). Empty when the record has none.
	Corpus     []string `json:"corpus,omitempty"`
	CorpusFile string   `json:"corpusFile,omitempty"`
	// CorpusProblem says why a corpus manifest the record names could not be read; Corpus is then empty.
	CorpusProblem string `json:"corpusProblem,omitempty"`
	// UnreadSources are the federation sources this answer could not read, as AskResult.UnreadSources
	// (SPEC §9.8): the foton was found in the own registry or a source that was read.
	UnreadSources []binaries.UnreadSource `json:"unreadSources,omitempty"`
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

// Foton reads one foton by its id. Like Ask, it reads past a federation source that cannot be read and
// names each such source in UnreadSources (SPEC §9.8); the own registry is never gone past. A foton found
// in none of what was read is foton.unknown, and with a source unread the refusal names it, one
// UnreadLine each: the foton may be in it.
func (c *Cockpit) Foton(ctx context.Context, id string) (*Foton, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	ctx, unread := binaries.ReadPast(ctx)
	f, err := fotonFiles(ctx, cfg, c.reader(cfg), id)
	if err != nil {
		return nil, refusedPast(err, unread())
	}
	f.UnreadSources = unread()
	return f, nil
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
					for _, u := range l.Fetchable() {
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
	if raw, eerr := r.EnvelopeFor(ctx, id); eerr == nil {
		var env core.Envelope
		if json.Unmarshal(raw, &env) == nil {
			for _, sig := range env.Signatures {
				if !slices.Contains(f.Signers, sig.KeyID) {
					f.Signers = append(f.Signers, sig.KeyID)
				}
			}
		}
	}
	if f.SignerKeyID == "" {
		f.Source = sourceOf(ctx, cfg, id)
	}
	for _, file := range f.Files {
		if file.Role == RoleIn && corpusManifest.MatchString(file.Path) {
			f.CorpusFile = file.Path
			f.Corpus, f.CorpusProblem = readCorpus(ctx, cfg, file)
			break
		}
	}
	return f, nil
}

// sourceOf is the configured federation source that holds a record the own registry does not, "" when
// none does by itself. Each source is read on its own beside the own registry, as the union reads it.
func sourceOf(ctx context.Context, cfg *config.Config, id string) string {
	alone := *cfg
	alone.Raw.Federation.Sources = nil
	if _, err := binaries.New(&alone).Foton(ctx, id); err == nil {
		return ""
	}
	for _, src := range cfg.Raw.Federation.Sources {
		alone.Raw.Federation.Sources = []source.Spec{src}
		if _, err := binaries.New(&alone).Foton(ctx, id); err == nil {
			return src.Name
		}
	}
	return ""
}

// untrusted is the refusal for a record no key of the trust tiers verified: it says who signed it,
// where it came from, and the command that takes that peer's keys in. Nothing is trusted silently.
func untrusted(f *Foton) error {
	who := "no signature"
	if len(f.Signers) > 0 {
		who = "keyid " + strings.Join(f.Signers, ", keyid ")
	}
	from, peer := "", "<peer checkout|git URL|source name>"
	if f.Source != "" {
		from, peer = ", read from federation source "+f.Source, f.Source
	}
	return Refuse("trust.untrusted", "SPEC §12.3",
		"%s is signed by no key in this repository's trust tiers (signed by %s%s) — take the peer's keys in first: cockpit trust add <tier> %s",
		f.ID, who, from, peer)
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
// to the pinned commit in a clone); a file: locator (a relative one resolved under the root of the store it was
// read in, verify.Locator.Fetchable) is read from that file; any other http(s) locator is read as it is. A
// relative locator no root resolved is passed over, saying so. A locator that fails or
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
		} else if p, ok := backend.FilePath(u); ok {
			b, err = fetchFile(p)
		} else if backend.IsInTree(u) {
			err = fmt.Errorf("a locator relative to its store, read where no store root resolves it")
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

// fetchFile reads a local file a file: locator names (a relative locator resolved under a store's root,
// verify.Locator.Fetchable): a regular file, up to 1 GiB as an http locator is read.
func fetchFile(p string) ([]byte, error) {
	// Checked before opening: opening a FIFO blocks until something writes to it, and a fetch has no deadline.
	if st, err := os.Stat(p); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() { // swapped for something else between the two calls
		return nil, fmt.Errorf("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, 1<<30))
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
	// UnreadSources are the federation sources the read of the foton could not read, as
	// AskResult.UnreadSources (SPEC §9.8).
	UnreadSources []binaries.UnreadSource `json:"unreadSources,omitempty"`
}

// FetchFoton fetches a foton's files by their locators, checks each against the hash the record names
// and writes them at their record paths, in the checkout or under a directory (SPEC §12.3). It does not
// persist anything: making what it wrote durable is the caller's (Persist).
//
// A record no key of the trust tiers verified is refused first (trust.untrusted), naming who signed it,
// the federation source it came from and the trust command: nothing is trusted silently.
//
// The foton is read as Foton reads it: past a federation source that cannot be read, which the answer
// names in UnreadSources, and every refusal names it too (SPEC §9.8).
//
// It is all or nothing. The refusals that need no bytes — a different file at a target the caller did
// not name in Replace (fetch.exists), a target publish never touches or one reached through a link
// (path.denied) — come before anything is fetched. Then each file is fetched, checked and written to a
// temporary file beside its target, one at a time, so at most one file's bytes are in memory (a
// backend's Fetcher gives back a whole file; a plain http locator is read up to 1 GiB). A file no
// locator yields with the recorded bytes (fetch.unverified) removes every temporary file again. Only
// when every file is checked and written are they renamed into place, so a refused call leaves every
// target as it was.
//
// The locators are the record's own and those the trust tiers signed: commit-pinned for a git backend.
// There is no content store of published outputs to try beyond them: publish keeps none (.kton/blobs
// holds what a say kept, by its own rules, SPEC §9.12).
func (c *Cockpit) FetchFoton(ctx context.Context, req FetchFotonRequest) (*FetchFotonResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	ctx, unread := binaries.ReadPast(ctx)
	f, err := fotonFiles(ctx, cfg, c.reader(cfg), req.ID)
	if err == nil && f.SignerKeyID == "" {
		err = untrusted(f)
	}
	var out *FetchFotonResult
	if err == nil {
		out, err = fetchFoton(ctx, cfg, f, req)
	}
	if err != nil {
		return nil, refusedPast(err, unread())
	}
	out.UnreadSources = unread()
	return out, nil
}

// fetchFoton is FetchFoton for a foton already read: fetchFotons with one.
func fetchFoton(ctx context.Context, cfg *config.Config, f *Foton, req FetchFotonRequest) (*FetchFotonResult, error) {
	out, err := fetchFotons(ctx, cfg, []*Foton{f}, []FetchFotonRequest{req}, req.Dir, req.Base)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// FetchFotonsRequest fetches the files of several fotons in one act (a check-out of several steps).
type FetchFotonsRequest struct {
	// Fotons are the fotons, each with the files of it to fetch (Roles, Paths) and the existing files it may
	// replace (Replace), as FetchFoton takes them; their Dir and Base must be empty: Dir and Base below hold
	// for every foton.
	Fotons []FetchFotonRequest `json:"fotons"`
	// Dir and Base are where every file goes, as FetchFotonRequest's.
	Dir  string `json:"dir,omitempty"`
	Base string `json:"base,omitempty"`
}

// FetchFotonsResult is what FetchFotons placed: per foton, in the request's order.
type FetchFotonsResult struct {
	// Fotons are the files placed per foton. A file two fotons name with the same bytes is fetched once and
	// listed under each; its Action and From are the same in both.
	Fotons []FetchFotonResult `json:"fotons"`
	// UnreadSources are the federation sources the reads of the fotons could not read (SPEC §9.8).
	UnreadSources []binaries.UnreadSource `json:"unreadSources,omitempty"`
}

// FetchFotons fetches the files of several fotons in one act: every foton is read, every file checked
// against the hash its record names (the kernel's hash of the bytes fetched) and placed at its record path,
// in the checkout or under Dir, and it is all or nothing across the fotons, as FetchFoton is for one
// (SPEC §12.3). A foton no key of the trust tiers verified refuses the call before anything is fetched
// (trust.untrusted), as does any refusal FetchFoton makes before fetching (fetch.exists, path.denied). A
// path two fotons name with different bytes is refused as fetch.clash, naming both: which step's bytes go
// there is the caller's to choose, by leaving the path out of the other's Paths. The same id twice is an
// argument. Then the files are fetched one at a time; a file no locator yields with the recorded bytes is
// fetch.unverified, naming it and its foton, and nothing is placed. It persists nothing: committing what it
// placed, per step or at once, is the caller's (Persist).
func (c *Cockpit) FetchFotons(ctx context.Context, req FetchFotonsRequest) (*FetchFotonsResult, error) {
	if len(req.Fotons) == 0 {
		return nil, Refuse("argument", "SPEC §12.3", "fetch names no foton")
	}
	seen := map[string]bool{}
	for _, f := range req.Fotons {
		if f.Dir != "" || f.Base != "" {
			return nil, Refuse("argument", "SPEC §12.3", "%s: dir and base are the request's, for every foton, not one foton's", f.ID)
		}
		if seen[f.ID] {
			return nil, Refuse("argument", "SPEC §12.3", "%s is named twice: name its files once, in one entry", f.ID)
		}
		seen[f.ID] = true
	}
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	ctx, unread := binaries.ReadPast(ctx)
	r := c.reader(cfg)
	fotons := make([]*Foton, 0, len(req.Fotons))
	for _, fr := range req.Fotons {
		f, err := fotonFiles(ctx, cfg, r, fr.ID)
		if err == nil && f.SignerKeyID == "" {
			err = untrusted(f)
		}
		if err != nil {
			return nil, refusedPast(err, unread())
		}
		fotons = append(fotons, f)
	}
	out, err := fetchFotons(ctx, cfg, fotons, req.Fotons, req.Dir, req.Base)
	if err != nil {
		return nil, refusedPast(err, unread())
	}
	return &FetchFotonsResult{Fotons: out, UnreadSources: unread()}, nil
}

// fetchPlan is one target of a fetch: the file placed there, by the first foton that names it.
type fetchPlan struct {
	foton string // the id of the foton the file is fetched for
	file  FotonFile
	abs   string
	to    string
	state string // written | replaced | unchanged
	from  string
	tmp   string
}

// fetchFotons is FetchFotons for fotons already read, reqs[i] the files of fotons[i]. The kernel refuses to
// sign or store a record whose path leaves its directory (kton §6.1); the check here does not rest on that.
func fetchFotons(ctx context.Context, cfg *config.Config, fotons []*Foton, reqs []FetchFotonRequest, dir, base string) ([]FetchFotonResult, error) {
	// Where each file goes, and what is there now.
	var root, repoBase string
	var err error
	linkRoot := cfg.RepoRoot // no link is followed below it, the base included
	if dir == "" {
		repoBase = path.Clean(filepath.ToSlash(base))
		if base == "" {
			repoBase = "."
		}
		if !filepath.IsLocal(filepath.FromSlash(repoBase)) {
			return nil, Refuse("argument", "", "base %q is not a path inside the repository", base)
		}
		root = filepath.Join(cfg.RepoRoot, filepath.FromSlash(repoBase))
	} else if root, err = filepath.Abs(dir); err != nil {
		return nil, Refuse("argument", "", "dir %q: %v", dir, err)
	} else {
		linkRoot = root
	}
	var plans []*fetchPlan                        // each target once, in the order first named
	perFoton := make([][]*fetchPlan, len(fotons)) // each foton's targets, a shared one under each
	byTarget := map[string]*fetchPlan{}
	for i, f := range fotons {
		req := reqs[i]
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
		mine := map[string]bool{}
		for _, file := range files {
			if !filepath.IsLocal(filepath.FromSlash(file.Path)) {
				return nil, Refuse("path.denied", "SPEC §12.3", "%s leaves the directory it is written under", file.Path)
			}
			abs := filepath.Join(root, filepath.FromSlash(file.Path))
			if prev, dup := byTarget[abs]; dup {
				switch {
				case prev.file.Hash != file.Hash && prev.foton == f.ID:
					return nil, Refuse("argument", "", "%s is an input and an output with different bytes: name one role", file.Path)
				case prev.file.Hash != file.Hash:
					return nil, Refuse("fetch.clash", "SPEC §12.3", "%s is %s in %s and other bytes, %s, in %s: leave it out of one foton's paths",
						file.Path, prev.file.Hash, prev.foton, file.Hash, f.ID)
				case !mine[abs]:
					mine[abs] = true
					perFoton[i] = append(perFoton[i], prev)
				}
				continue
			}
			to := abs
			if dir == "" {
				to = path.Join(repoBase, file.Path)
				if verr := ValidatePublishPath(cfg, to); verr != nil {
					return nil, Refuse("path.denied", "SPEC §12.3", "%v", verr)
				}
			}
			if err := noLinkBetween(linkRoot, abs); err != nil {
				return nil, Refuse("path.denied", "SPEC §12.3", "%s: %v", file.Path, err)
			}
			p := &fetchPlan{foton: f.ID, file: file, abs: abs, to: to, state: "written"}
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
			byTarget[abs], mine[abs] = p, true
			plans = append(plans, p)
			perFoton[i] = append(perFoton[i], p)
		}
	}

	// One file at a time: fetched, checked, written to a temporary file beside its target and let go,
	// so at most one file's bytes are held. Nothing is renamed into place until every file is checked
	// and written; a refusal or failure on the way removes the temporary files and the directories this
	// call made, so a target is never touched.
	var made []string // directories this call created, outermost first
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
	multi := len(fotons) > 1
	for _, p := range plans {
		if p.state == "unchanged" {
			continue
		}
		b, from, err := FetchVerified(ctx, p.file.Hash, p.file.Locators)
		if err != nil {
			undo()
			var r *Refusal
			if errors.As(err, &r) {
				of := ""
				if multi {
					of = " of " + p.foton
				}
				return nil, Refuse(r.Code, r.Clause, "%s (%s%s): %s", p.file.Path, p.file.Role, of, r.Reason)
			}
			return nil, err
		}
		p.from = from
		dirs, err := mkdirs(filepath.Dir(p.abs))
		made = append(made, dirs...)
		if err == nil {
			p.tmp, err = writeTemp(filepath.Dir(p.abs), b)
		}
		if err != nil {
			undo()
			return nil, Refuse("io", "", "writing %s: %v — nothing was written", p.file.Path, err)
		}
	}
	for _, p := range plans {
		if p.tmp != "" {
			if err := os.Rename(p.tmp, p.abs); err != nil {
				undo()
				return nil, Refuse("io", "", "placing %s: %v — the files before it in the answer's order are in place", p.file.Path, err)
			}
			p.tmp = ""
		}
	}
	out := make([]FetchFotonResult, len(fotons))
	for i, f := range fotons {
		out[i] = FetchFotonResult{ID: f.ID, Files: []FetchedFile{}}
		for _, p := range perFoton[i] {
			role, hash, fp := p.file.Role, p.file.Hash, p.file.Path
			if p.foton != f.ID { // shared with an earlier foton: this foton's own role for it
				for _, x := range f.Files {
					if x.Path == fp && x.Hash == hash {
						role = x.Role
						break
					}
				}
			}
			out[i].Files = append(out[i].Files, FetchedFile{Path: fp, Role: role, Hash: hash, To: p.to, Action: p.state, From: p.from})
		}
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
