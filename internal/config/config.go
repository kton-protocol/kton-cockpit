// Package config loads and validates cockpit.config.json — the static ceiling the cockpit applies
// on every call. It is never written by the cockpit itself, and no tool exposes it: a session cannot
// read or change it through publish, say or ask.
//
// One path had to be closed to keep that true. With execution configured the cockpit mounts the
// repository into a container and runs a caller-supplied command there, and the config sits inside
// that mount. It is masked — see internal/container's maskArgs — along with the keys, the binaries,
// the registry and .git. Without that, "no tool reaches it" would have been a statement about the
// tool surface that the tool surface itself had made untrue.
package config

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/executor"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/dirfiles"
)

// Mode names how this cockpit is bound to a location, and therefore what the anti-wrong-folder
// guard checks. Absent means ModeGit, so every existing config keeps its behaviour.
const (
	ModeGit   = "git"
	ModeLocal = "local"
)

// RepoRef binds a cockpit to exactly one place. Which fields are required depends on Mode.
type RepoRef struct {
	// Mode is "git" (default) or "local".
	Mode string `json:"mode,omitempty"`
	// Remote is origin as given, in git mode (ADR-027); Branch, if set, the branch this checkout
	// writes. Every call verifies them against git's own origin and checked-out branch.
	Remote string `json:"remote,omitempty"`
	Branch string `json:"branch,omitempty"`
	// Owner and Name are the GitHub shorthand in git mode, served by the GitHub host. Every call
	// verifies them against the repo's actual `git remote get-url origin`.
	Owner string `json:"owner,omitempty"`
	Name  string `json:"name,omitempty"`
	// Root is the absolute path this config belongs to, required in local mode. Every call verifies
	// that the config really is where it says it is.
	Root string `json:"root,omitempty"`
	// Block is the repo object exactly as written, so a backend from an extension can read the
	// fields it defines (ADR-008). The three above are the reference backends' own.
	Block json.RawMessage `json:"-"`
}

// UnmarshalJSON keeps the raw block next to the fields this package knows.
func (r *RepoRef) UnmarshalJSON(b []byte) error {
	type plain RepoRef
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*r = RepoRef(p)
	r.Block = append(json.RawMessage(nil), b...)
	return nil
}

// MarshalJSON writes the block as it was read or proposed, so an extension's own fields survive.
func (r RepoRef) MarshalJSON() ([]byte, error) { return r.block(), nil }

// block is the repo object a backend decodes: as written, or rebuilt from the known fields when
// the configuration was assembled in code rather than read from a file.
func (r RepoRef) block() json.RawMessage {
	if len(r.Block) > 0 {
		return r.Block
	}
	b, _ := json.Marshal(struct {
		Mode   string `json:"mode,omitempty"`
		Remote string `json:"remote,omitempty"`
		Branch string `json:"branch,omitempty"`
		Owner  string `json:"owner,omitempty"`
		Name   string `json:"name,omitempty"`
		Root   string `json:"root,omitempty"`
	}{r.Mode, r.Remote, r.Branch, r.Owner, r.Name, r.Root})
	return b
}

// Bound names what a git-mode configuration is bound to: the remote (and branch), or owner/name.
func (r RepoRef) Bound() string {
	if r.Remote == "" {
		return r.Owner + "/" + r.Name
	}
	if r.Branch != "" {
		return r.Remote + " branch " + r.Branch
	}
	return r.Remote
}

// IsLocal reports whether this cockpit runs without git.
func (r RepoRef) IsLocal() bool { return r.Mode == ModeLocal }

// ModeOrDefault is the mode a backend is looked up by: "git" when none is configured.
func (r RepoRef) ModeOrDefault() string {
	if r.Mode == "" {
		return ModeGit
	}
	return r.Mode
}

// The layout is fixed (ADR-016): everything kton lives under .kton/ at the repository root, and only
// kton. Nothing about it is configurable, so a reader (the federation mirror, a package, another
// tool) finds the stores of any repository at the same names.
const (
	// Dir is the folder that holds everything kton in a repository. Its presence with ConfigFile in it
	// marks the repository root.
	Dir = ".kton"
	// ConfigFile is the shared configuration, under Dir.
	ConfigFile = "cockpit.config.json"
	// IdentityFile names this checkout's signing keys, under Dir/local.
	IdentityFile = "identity.json"
)

// Reserved are the names under .kton/ that are the cockpit's (ADR-016). Any other name there belongs
// to another tool (.kton/<tool>/), which the cockpit neither reads nor writes.
var Reserved = []string{ConfigFile, "plankton", "nekton", "keys", "blobs", "kept", "templates", "packages", "local", ".gitignore", ".gitattributes", "aliases.json"}

// Rel is a repository-relative path under .kton/, slash-separated, as persist and git take it.
func Rel(name string) string { return Dir + "/" + name }

// ConfigPath is the configuration file of the repository rooted at root.
func ConfigPath(root string) string { return filepath.Join(root, Dir, ConfigFile) }

// IdentityPath is the identity file of the checkout rooted at root.
func IdentityPath(root string) string { return filepath.Join(root, Dir, "local", IdentityFile) }

// Identity is this checkout's signing identity, in .kton/local/identity.json: never shared, so who
// signs is not part of what a repository's participants agree on (ADR-016). The keys live outside
// every repository, by default in ~/.kton-keys.
type Identity struct {
	SessionID   string `json:"session_id,omitempty"`
	PlanktonKey string `json:"plankton_key,omitempty"`
	NektonKey   string `json:"nekton_key,omitempty"`
	// Keyring is a directory outside the repository holding further claim keys, as
	// <name>-claims.key beside <name>-claims.pub. With it, say may sign as one of them (say --as
	// <name>), but only a key whose public half is in a trust tier. Empty, the default, means say
	// signs with nekton_key only.
	Keyring string `json:"keyring,omitempty"`
}

type Verbs struct {
	Publish bool `json:"publish"`
	Say     bool `json:"say"`
	Ask     bool `json:"ask"`
	// Identity turns on the identity verb (SPEC §12.8): who this checkout, or a key of its keyring,
	// signs as, each fact checked when asked. Off unless configured (ADR-009).
	Identity bool `json:"identity,omitempty"`
	// Modules are the verbs modules bring (ADR-036 section 2), "<module>.<word>" → on: they enter the ceiling
	// through the module's own configuration (ADR-033 section 1.2, module.Config.Verbs), not by the core
	// listing them, and each is off unless named here as true.
	Modules map[string]bool `json:"-"`
}

// On reports whether the verb of this name is turned on: a core verb by its field, a module's by Modules.
func (v Verbs) On(name string) bool {
	switch name {
	case "publish":
		return v.Publish
	case "say":
		return v.Say
	case "ask":
		return v.Ask
	case "identity":
		return v.Identity
	}
	return v.Modules[name]
}

// UnmarshalJSON reads the core's verbs into their fields and every other key into Modules; a value there
// that is not true or false is an error, as it is for the core's.
func (v *Verbs) UnmarshalJSON(b []byte) error {
	type core Verbs
	var c core
	if err := json.Unmarshal(b, &c); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	c.Modules = nil
	for k, raw := range all {
		if slices.Contains(CoreVerbs, k) {
			continue
		}
		var on bool
		if err := json.Unmarshal(raw, &on); err != nil {
			return fmt.Errorf("verbs.%s is true or false, not %s", k, raw)
		}
		if c.Modules == nil {
			c.Modules = map[string]bool{}
		}
		c.Modules[k] = on
	}
	*v = Verbs(c)
	return nil
}

// MarshalJSON writes the core's verbs and then the modules', so what was read is written back whole.
func (v Verbs) MarshalJSON() ([]byte, error) {
	type core Verbs
	b, err := json.Marshal(core(v))
	if err != nil || len(v.Modules) == 0 {
		return b, err
	}
	m, err := json.Marshal(v.Modules)
	if err != nil {
		return nil, err
	}
	return append(append(b[:len(b)-1], ','), m[1:]...), nil
}

// DefaultScopeBranch is claims.defaultScope's one value: a claim that names no scope goes into the scope
// branch/<b> of the branch written on (ADR-031).
const DefaultScopeBranch = "branch"

type Claims struct {
	AllowedTemplates []string `json:"allowedTemplates"`

	// Scopes are the nekton scopes this cockpit may chain a claim under, by name.
	//
	// The shape mirrors AllowedTemplates for the same reason: the operator fixes the SET, the
	// session picks one from it and can never name a scope that is not here. One repository
	// usually runs several — the notes about a model and the review of it are different
	// conversations, and putting them in one chain would make "show me the review" a filtering
	// problem instead of a lookup.
	//
	// Each value is the content hash of a seed already ingested in this repo's nekton registry.
	// Seeding is an operator action (`nekton seed`), never a verb: a scope exists before the
	// session does. Empty is the default, and a claim written without naming a scope stands on
	// its own — which stays the common case.
	Scopes map[string]string `json:"scopes,omitempty"`

	// DefaultScope is where a claim that names no scope goes (ADR-031). "" (the default): it stands on its
	// own, unscoped. "branch": into the scope branch/<b> of the branch written on now, as the backend names
	// it, found or seeded on first use with the key that signs. A rule, never a scope's or a branch's name.
	DefaultScope string `json:"defaultScope,omitempty"`

	// AllowedPackages are the installed packages whose templates and queries this cockpit uses, by
	// package id (the hash of the package's seed). The operator names packages, not every template:
	// a vocabulary package brings its templates with it, and admitting the package admits them.
	// Templates are read from the package's latest SEALED revision only.
	AllowedPackages []string `json:"allowedPackages,omitempty"`

	// AllowedModules are the linked modules whose templates and queries this cockpit uses, by
	// module name (ADR-015 section 1). A module's words are compiled into the binary, so they are the
	// same in every repository; naming the module admits them, as naming a package admits its own.
	AllowedModules []string `json:"allowedModules,omitempty"`

	// Keep says whether a say keeps the bytes of the files it signs about (its subject, its file
	// fields), so the signed version opens after the working copy changed (B11, MH 23.11.): "" keeps
	// them (a file git tracks into .kton/blobs, shared; one git ignores into .kton/local/blobs, this
	// checkout only), "off" keeps none. KeepMaxBytes is the largest file kept (0: 64 MiB).
	Keep         string `json:"keep,omitempty"`
	KeepMaxBytes int64  `json:"keepMaxBytes,omitempty"`
}

// Query is how search and profile rules are evaluated: SPARQL in a pinned image (Oxigraph).
type Query struct {
	// Image is the SPARQL engine, pinned by digest like execution.image.
	Image string `json:"image,omitempty"`
	// Memory bounds a container the engine runs in (docker's --memory, e.g. "4g"); empty: 4g. A query
	// run reads files someone else's run listed, so the engine is never unbounded (kton-review L1 on #235).
	Memory string `json:"memory,omitempty"`
}

// MemoryOrDefault is the memory a query container may use.
func (q Query) MemoryOrDefault() string {
	if q.Memory != "" {
		return q.Memory
	}
	return "4g"
}

// Runs is where runs happen in this checkout: `cockpit run`, a workflow run and a reproduction, one
// folder per run (ADR-016 section 4). Dir is repo-relative; empty means work/.
type Runs struct {
	Dir string `json:"dir,omitempty"`
}

// Listen configures the listener module (ADR-026): the scopes its rules are read from, each a name in
// claims.scopes or a scope id. Empty means off.
type Listen struct {
	Rules []string `json:"rules,omitempty"`
}

// DefaultRunsDir is where runs go when runs.dir is not set.
const DefaultRunsDir = "work"

// Trust names the tiers. A tier's keys are the public keys in .kton/keys/<tier>/ (*.pub), so trusting
// a key is putting its public half into a tier's folder, and the folder is what a reviewer reads.
type Trust struct {
	Tiers []string `json:"tiers"`
}

// Environment pins WHICH execution environment produced this repo's fotons.
//
// Deliberately config, not a tool argument. Spectrum is COVERED: it rides in the foton's descriptor
// into its id. EnvRef is covered too when no Spectrum is set, so it is then part of what a
// reproduction commits to re-executing. With a Spectrum set (and foton/v1) EnvRef
// is CARRIED instead: this producer's signed kton-env/v1 statement beside the record, so runs in
// images of one class are one record and can be reused across them (ADR-010). Either way a value
// supplied per-call by the caller would be a self-declared, unverified assertion about which
// environment ran; the same class of thing this project refuses everywhere else (see how say
// computes the reproduction level itself). The human operator knows which environment their cockpit
// runs in; a session does not.
type Environment struct {
	// Spectrum is the qualified env-spectrum id (`plankton author --environment`), which must be a
	// content hash. It QUALIFIES an environment; it does not name an exact one.
	Spectrum string `json:"spectrum,omitempty"`
	// EnvRef is the exact execution environment (`plankton author --env-ref`): an OCI image digest,
	// a nix store path, a run-server id. The substrate stores it without interpreting it.
	EnvRef string `json:"envRef,omitempty"`
}

// Anchor controls whether records are witnessed in a Sigstore Rekor transparency log.
//
// A signature says who signed. It does not say WHEN, and it does not stop the signer from later
// producing a different record and claiming that one was the original. An anchor adds an
// independent, append-only witness: Rekor attests that this exact record existed by a given time,
// and the proof is stored beside the record as verification material (kton §8.1).
//
// Off by default, and that default is not timidity: anchoring PUBLISHES THE RECORD, permanently.
//
// What goes to Rekor is the whole DSSE envelope — sigstore/rekor.go sets
// `ProposedContent.Envelope` to the serialised envelope, not a digest of it. The payload inside is
// the in-toto statement, so the log receives the command that was run, every input and output path
// and hash, the pinned environment, and the commit-pinned permalinks, which name the GitHub
// owner/repo. For a PRIVATE repository that means its name, its file layout and its commands become
// public and stay public; the file CONTENTS do not, since only their hashes are recorded.
//
// The entry cannot be withdrawn. Turn this on for work that is meant to be public, or where an
// independent witness of WHEN is worth that disclosure.
type Anchor struct {
	// Enabled turns it on for every record this cockpit writes.
	Enabled bool `json:"enabled,omitempty"`
	// RekorURL overrides the public log. Empty means the well-known public Rekor.
	RekorURL string `json:"rekorUrl,omitempty"`
	// RekorPubkey pins the key the log's Signed Entry Timestamp is checked against — a PEM file
	// path, or inline PEM. Required whenever RekorURL is set: an endpoint that both issues and
	// verifies its own SET verifies nothing, so a custom log without a pinned key could fabricate
	// entries that self-verify. The kernel refuses that case; this refuses it earlier, at load.
	RekorPubkey string `json:"rekorPubkey,omitempty"`
}

// Material is external evidence this cockpit attaches to every record it writes, plus the roots it
// is able to check such evidence against.
//
// kton §8.1 keeps verification material deliberately open, and `plankton attach` says why in as
// many words: an unknown scheme is carried rather than rejected, because "refusing unknown evidence
// would make this list a protocol version". This block inherits that stance exactly. It prescribes
// no key form, no issuer, no algorithm and no scheme token — it says what to carry, and separately
// what this repo can evaluate.
//
// Those two are kept apart on purpose. Evidence named here always travels with the record, whether
// or not anyone here can read it; the kernel stores it as opaque bytes and never evaluates it. What
// this cockpit then checks is a smaller set, and `cockpit_ask` reports the difference per item
// rather than blurring it — carried-but-unevaluated is a real and useful state, and silently
// counting it as verified, or silently dropping it, would each be a lie in a different direction.
//
// None of this touches Trust.Tiers. A tier decides whether a record COUNTS here; material says who
// a key belongs to and when the record existed. Three orthogonal questions, none prescribing the
// others.
type Material struct {
	// Attach rides along with every record this cockpit writes — one entry per piece of evidence.
	Attach []Attachment `json:"attach,omitempty"`

	// X509Roots are PEM trust anchors that an attached certificate's chain is verified against.
	//
	// Empty is not a failure and not a default-to-system-roots: with no roots configured a
	// certificate is still attached and still reported, as CARRIED rather than VERIFIED. Falling
	// back to the host's root store would make the verdict depend on which machine happened to run
	// the query, which is exactly the kind of ambient answer this project refuses elsewhere.
	X509Roots []string `json:"x509Roots,omitempty"`
}

// Attachment is one piece of evidence to carry, named the way `plankton attach` takes it.
type Attachment struct {
	// Scheme is the kton §8.1 token that says what produced Material. The listed tokens are
	// sigstore-bundle, rekor-entry, rfc3161, cms-detached, jades and pgp-detached — but the list is
	// open and an unlisted one is accepted here for the same reason the kernel accepts it.
	Scheme string `json:"scheme"`

	// MediaType says how to read the bytes. Required here even for a scheme the kernel has a default
	// for: the kernel's default table is a convenience whose contents can change, and a cockpit that
	// depended on it would carry a different media type after a kernel upgrade without anything in
	// this repo having changed. Naming it makes an unlisted scheme need no special case either.
	MediaType string `json:"mediaType"`

	// File is the repo-relative path to the evidence bytes.
	File string `json:"file"`
}

// Union controls whether this repo also publishes its aggregate as committed files, so the graph is
// reachable online without anyone running `cockpit show` locally.
//
// The files are the same three a viewer fetches — union.json, keys.json, names.json — regenerated
// after every record this cockpit writes and committed alongside it. A viewer is then pointed at
// their raw URLs, or at GitHub Pages if the repo serves them.
type Union struct {
	// Publish turns it on. Off by default: it commits a derived file on every publish, which is a
	// real cost in diff noise for a repo nobody views online.
	Publish bool `json:"publish,omitempty"`
	// Dir is where they go, repo-relative. Defaults to docs/data, which is what GitHub Pages serves
	// from without configuration.
	Dir string `json:"dir,omitempty"`
}

// DirOrDefault is where the union files are written.
func (u Union) DirOrDefault() string {
	if u.Dir == "" {
		return "docs/data"
	}
	return u.Dir
}

// Persist controls what the backend does with what a verb wrote (ADR-011): make it durable
// (git: commit; improve: check in), and share it with the place others read (git: push). Both
// default to on; omitting the block keeps the behaviour every existing repo has.
//
// This does NOT touch the anti-wrong-folder guard. That check runs on every call and is the reason
// this project exists; it applies whether or not the cockpit writes anything. Turning persisting
// off makes the cockpit stop WRITING to the store, never stop CHECKING which repository it is in.
type Persist struct {
	// Commit, when false, means the cockpit signs and registers records without making the files
	// they describe durable. The foton is still valid — a foton never implied its bytes were
	// published anywhere — but it carries no locators, so a peer has nowhere to fetch and re-hash
	// them from.
	Commit *bool `json:"commit,omitempty"`
	// Share, when false, makes writes durable here without sharing them. Locators are still built,
	// because the revision they pin is real and stable; they simply do not resolve until someone
	// shares it.
	Share *bool `json:"share,omitempty"`
	// Records turns on the module mainline (ADR-034): every record this checkout persists on its own branch
	// also goes to the plankton branch, through the kernel's union. Absent: nothing goes anywhere else.
	Records *PersistRecords `json:"records,omitempty"`
}

// PersistRecords is persist.records: which branch of the bound remote is the plankton branch.
type PersistRecords struct {
	// Branch is the plankton branch; empty means main. Another one serves a host where main takes pull
	// requests only.
	Branch string `json:"branch,omitempty"`
}

// BranchOrDefault is the plankton branch: main unless persist.records names another.
func (p PersistRecords) BranchOrDefault() string {
	if p.Branch == "" {
		return "main"
	}
	return p.Branch
}

// recordsBranch is what persist.records.branch may be: a plain branch name, as repo.branch.
var recordsBranch = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// CommitEnabled and ShareEnabled default to true, so an absent block behaves as before. Turning
// commits off turns sharing off with it — there would be nothing to share — so `commit: false`
// alone is a complete statement and needs no second flag.
func (p Persist) CommitEnabled() bool { return p.Commit == nil || *p.Commit }
func (p Persist) ShareEnabled() bool {
	return p.CommitEnabled() && (p.Share == nil || *p.Share)
}

// Execution turns cockpit_publish from recording a command into running one, inside a pinned
// container. Off unless Image is set.
//
// The point is that the environment stops being a declaration. Config alone can only assert "we run
// in image X"; nothing checks the command actually ran there. When the cockpit runs it, the string
// handed to the container runtime and the string pinned into the foton are the same string, so what
// ran and what is recorded cannot differ. See ADR-003.
type Execution struct {
	// Executor names the registered executor that runs the command (cockpit/executor). Empty means
	// "container", the reference implementation; an extension binary registers further ones.
	Executor string `json:"executor,omitempty"`
	// Options is the executor's own block, handed to it as written (executor.Step.Options).
	Options json.RawMessage `json:"options,omitempty"`
	// Engine is the container runtime executable. Empty means "docker".
	Engine string `json:"engine,omitempty"`
	// Image is the digest-pinned OCI reference to run in, e.g. oci://ghcr.io/org/x@sha256:...
	// Setting it is what enables execution.
	Image string `json:"image,omitempty"`
	// Network allows the container to reach the network. Default false: a run that reaches the
	// internet depended on something the foton does not pin, so its environment claim is weaker —
	// and inside a sandboxed agent host, where the cockpit is the session's entire surface, it is also
	// the cheapest way out of it. Publishing records when this was on.
	Network bool `json:"network,omitempty"`
	// Entrypoint is what the image runs a command with, as its tool definition states (an R image:
	// `--entrypoint Rscript`). It is needed only to extract a ray (ADR-006): a package carries the
	// image as its first line and leaves the interpreter to the tool, so the recorded shell line's
	// leading word must be this and is dropped.
	Entrypoint string `json:"entrypoint,omitempty"`
}

// CommitEnabled and ShareEnabled answer for the whole configuration, not just the persist block:
// local mode keeps nothing to commit to, so it turns both off structurally rather than by asking
// the operator to also set the flags.
func (r Raw) CommitEnabled() bool { return !r.Repo.IsLocal() && r.Persist.CommitEnabled() }
func (r Raw) ShareEnabled() bool  { return r.CommitEnabled() && r.Persist.ShareEnabled() }

// Enabled reports whether this repo runs published commands rather than recording them: an image
// is configured, or the executor named runs without one (ADR-028).
func (e Execution) Enabled() bool { return e.Image != "" || e.NeedsNoImage() }

// NeedsNoImage reports that execution.executor names an executor that runs without an image
// (executor.ImageFree): what a run ran in is then what the executor reports, not execution.image.
func (e Execution) NeedsNoImage() bool { return e.Executor != "" && executor.NeedsNoImage(e.Executor) }

// EngineOrDefault is the runtime executable to invoke.
func (e Execution) EngineOrDefault() string {
	if e.Engine == "" {
		return "docker"
	}
	return e.Engine
}

type Reproduction struct {
	// RequiredLevel is the level a `reproduces` claim must reach before it is written at all.
	RequiredLevel string `json:"requiredLevel"`
	Normalizer    string `json:"normalizer"`
	// MinReproductions is how many independent, VERIFIED producers a record must have before this
	// repo will let it be the basis of its own work — the corpus of a publish.
	//
	// The difference from RequiredLevel is which question it answers. RequiredLevel is about work
	// this repo did: did my re-run actually match. MinReproductions is about work somebody ELSE did:
	// how many independent parties have produced these same bytes before I build on them. A result
	// nobody has reproduced may be perfectly correct; it has simply not been corroborated, and a
	// repo may reasonably decline to stand on it.
	//
	// Zero, the default, requires nothing. The count is always the verified one (SPEC §9.3): a
	// self-declared ↻N would make this threshold satisfiable by relabelling a keyid.
	MinReproductions int `json:"minReproductions,omitempty"`
}

// Raw is the on-disk shape of cockpit.config.json, with paths still relative to RepoRoot.
type Raw struct {
	Repo         RepoRef      `json:"repo"`
	Verbs        Verbs        `json:"verbs"`
	Claims       Claims       `json:"claims"`
	Trust        Trust        `json:"trust"`
	Reproduction Reproduction `json:"reproduction"`
	Environment  Environment  `json:"environment,omitempty"`
	Execution    Execution    `json:"execution,omitempty"`
	Persist      Persist      `json:"persist,omitempty"`
	Union        Union        `json:"union,omitempty"`
	Anchor       Anchor       `json:"anchor,omitempty"`
	Material     Material     `json:"material,omitempty"`
	Query        Query        `json:"query,omitempty"`
	Federation   Federation   `json:"federation,omitempty"`
	Index        Index        `json:"index,omitempty"`
	Runs         Runs         `json:"runs,omitempty"`
	// Listen is where the listener module reads its rules (ADR-026); absent, the listener is off.
	Listen Listen `json:"listen,omitempty"`
	// Shims are the tools a tool shim may call, by the name the shim is installed under (ADR-014).
	Shims map[string]Shim `json:"shims,omitempty"`
}

// Shim is one tool a shim calls: how its inputs are collected, the environment a call that no
// record answers runs in, and what makes a run a result (ADR-014).
type Shim struct {
	// Collector names how a call's inputs are found (ShimCollectors). It is part of every call's key.
	Collector string `json:"collector"`
	// Image is the tool's own environment, pinned by digest: oci://<image>@sha256:<digest>.
	Image string `json:"image"`
	// Engine is the container runtime; empty means docker.
	Engine string `json:"engine,omitempty"`
	// Secrets are host files the tool needs at run time and nothing may record, such as a licence:
	// mounted read-only at At, never an input. A run whose outputs contain one is not recorded.
	Secrets []ShimSecret `json:"secrets,omitempty"`
	// ResultCodes are exit codes besides 0 that are results (NONMEM's failed estimation).
	ResultCodes []int `json:"resultCodes,omitempty"`
	// Expect are files a run that is a result always writes, relative to the call's directory; $1
	// to $9 are the call's arguments ("$2" is the listing nmfe writes).
	Expect []string `json:"expect,omitempty"`
	// MaxOutputBytes bounds what one run may leave, all files together; 0 means 1 GiB. A run that
	// leaves more is not read or recorded.
	MaxOutputBytes int64 `json:"maxOutputBytes,omitempty"`
}

// ShimSecret is a host file and where the tool sees it.
type ShimSecret struct {
	Host string `json:"host"`
	At   string `json:"at"`
}

// ShimCollectors are the ways a shim finds a call's inputs: "files", every argument that names a
// file in the repository; "nonmem", the control stream and what it references ($DATA, $INCLUDE,
// $MSFI).
var ShimCollectors = []string{"files", "nonmem"}

// Index is how records are read (ADR-012). It is derived, never authoritative: whichever kind is
// configured answers exactly as "none" does, only sooner.
type Index struct {
	// Kind is "none" (the default: the registries are opened on every call), "memory" (the
	// opened registries are kept for as long as the process runs, and opened again when one of
	// them changes — for the MCP server, which runs across calls) or, in a build that has the
	// kernel's RDF projections, "oxigraph" (memory, plus a long-running Oxigraph that keeps the
	// projection SPARQL queries run on).
	Kind string `json:"kind,omitempty"`
	// URL is an Oxigraph to connect to instead of starting one ("connect, don't start").
	URL string `json:"url,omitempty"`
	// Memory limits the Oxigraph container the cockpit starts, in the engine's notation. Empty
	// means "2g".
	Memory string `json:"memory,omitempty"`
	// Derived lets `cockpit load` put a file's RDF into the index as a graph named by its hash
	// (ADR-017). Off unless enabled.
	Derived Derived `json:"derived,omitempty"`
}

// Derived is what `cockpit load` may put into the index (ADR-017, section 6).
type Derived struct {
	Enabled bool `json:"enabled,omitempty"`
	// MaxBytes bounds one file; 0 means 64 MiB.
	MaxBytes int64 `json:"maxBytes,omitempty"`
	// MaxTriples bounds what one repository has loaded, all graphs together; 0 means 50 million.
	MaxTriples int64 `json:"maxTriples,omitempty"`
	// MaxBytesShared bounds one load, all its files together, into the machine's shared index (no
	// COCKPIT_INDEX_DIR, no index.url): several lanes read that daemon, and one large load can restart
	// it under them. Absent means 16 MiB, 0 no limit. An index of the repository's own is not bound by it.
	MaxBytesShared *int64 `json:"maxBytesShared,omitempty"`
}

// MaxBytesSharedOrDefault is the most one load puts into the machine's shared index; 0 is no limit.
func (d Derived) MaxBytesSharedOrDefault() int64 {
	if d.MaxBytesShared != nil {
		return *d.MaxBytesShared
	}
	return 16 << 20
}

// KeepMaxBytesOrDefault is the largest file a say keeps.
func (c Claims) KeepMaxBytesOrDefault() int64 {
	if c.KeepMaxBytes > 0 {
		return c.KeepMaxBytes
	}
	return 64 << 20
}

// MaxBytesOrDefault is the largest file `cockpit load` takes.
func (d Derived) MaxBytesOrDefault() int64 {
	if d.MaxBytes > 0 {
		return d.MaxBytes
	}
	return 64 << 20
}

// MaxTriplesOrDefault is how many triples one repository may have loaded.
func (d Derived) MaxTriplesOrDefault() int64 {
	if d.MaxTriples > 0 {
		return d.MaxTriples
	}
	return 50_000_000
}

// IndexKinds are the index kinds this build has.
var IndexKinds = []string{"none", "memory"}

// MemoryOrDefault is the memory limit of a started Oxigraph.
func (i Index) MemoryOrDefault() string {
	if i.Memory == "" {
		return "2g"
	}
	return i.Memory
}

// MemoryBytes reads a limit in the engine's notation: a number with an optional b, k, m or g.
func MemoryBytes(s string) (int64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	mult := int64(1)
	if n := len(s); n > 0 {
		switch s[n-1] {
		case 'b':
			s = s[:n-1]
		case 'k':
			mult, s = 1<<10, s[:n-1]
		case 'm':
			mult, s = 1<<20, s[:n-1]
		case 'g':
			mult, s = 1<<30, s[:n-1]
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v * mult, true
}

// MemoryAbove tells whether limit a is larger than b. A limit that cannot be read is not.
func MemoryAbove(a, b string) bool {
	x, ok1 := MemoryBytes(a)
	y, ok2 := MemoryBytes(b)
	return ok1 && ok2 && x > y
}

// KindOrDefault is the configured kind, "none" when unset.
func (i Index) KindOrDefault() string {
	if i.Kind == "" {
		return "none"
	}
	return i.Kind
}

// Federation names the other registries this cockpit reads together with its own. Which places
// those are is the cockpit's to say — the kernels know no location — and how a kind of place is
// read is a source kind (cockpit/source): `dir` here, others from extensions.
type Federation struct {
	Sources []source.Spec `json:"sources,omitempty"`
}

// Config is the loaded, validated, path-resolved configuration for one cockpit invocation. Every
// path is absolute and already verified to exist. RepoRoot is the git repository root the config
// was loaded from and the repo/remote match was checked against.
type Config struct {
	// Backend is what repo.mode selected, and Repo is the configuration as it sees it (ADR-008).
	// Every write that must become durable, and every locator, goes through them.
	Backend  backend.Backend
	Repo     backend.Repo
	Raw      Raw
	RepoRoot string

	KtonDir      string // <root>/.kton
	PlanktonDir  string
	NektonDir    string
	TemplatesDir string
	KeysDir      string // public keys only, one folder per tier
	BlobsDir     string
	KeptDir      string // what each say kept: one record per claim, the files git tracks only
	PackagesDir  string
	LocalDir     string // never shared
	BinDir       string // the machine cache, not the repository
	RunsDir      string

	// Identity is this checkout's, from .kton/local/identity.json; empty when there is none yet
	// (a fresh clone can still ask). PlanktonKey and NektonKey are its keys as absolute paths.
	Identity    Identity
	PlanktonKey string
	NektonKey   string

	// Sections are the top-level keys the configuration file names, as written: a module's own section
	// among them turns the module on (ADR-033 section 7).
	Sections []string
	// sectionValues are those keys' values as written, for the module that owns the section (Section).
	sectionValues []json.RawMessage
}

// HasSection reports whether the configuration file names the top-level key section.
func (c *Config) HasSection(section string) bool { return slices.Contains(c.Sections, section) }

// Section is the value of the top-level key section as written, nil when the file does not name it: a module
// reads its own section from it (ADR-033 section 1.2).
func (c *Config) Section(section string) json.RawMessage {
	if i := slices.Index(c.Sections, section); i >= 0 && i < len(c.sectionValues) {
		return c.sectionValues[i]
	}
	return nil
}

// Load resolves the git repository root containing startDir, loads cockpit.config.json from that
// root only (never an ancestor), validates it, and hard-fails if the repo's own git remote does
// not match the configured owner/name. This is the anti-wrong-folder guard: every MCP tool call
// goes through Load again, so the cockpit cannot silently keep acting against a stale or mistaken
// working directory.
//
// If the COCKPIT_REPO_DIR environment variable is set, it replaces startDir. This exists for MCP
// client runtimes that give no way to pin a spawned local command's working directory (e.g. a
// managed sandbox with no shell available to `cd` first) — the human operator sets it once, in
// the same place they'd configure the command itself, so it is not something a session can reach or
// change at runtime. This is not the kind of ambient env var this guard exists to distrust
// (PLANKTON_DIR/NEKTON_DIR/etc. are still always derived from the resolved repo root, never from
// the environment) — it only answers "which repo," never "which registry paths within it."
func Load(ctx context.Context, startDir string) (*Config, error) {
	if envDir := os.Getenv("COCKPIT_REPO_DIR"); envDir != "" {
		startDir = envDir
	}

	// The config has to be found before its mode can be read, so the search is the same either way:
	// walk up to the nearest cockpit.config.json. Whether that location is legitimate is then
	// decided by the mode — in git mode it must be the repository root, in local mode it must be the
	// path the config itself declares. Finding a config somewhere is never on its own enough.
	cfgDir, err := findConfigDir(ctx, startDir)
	if err != nil {
		return nil, err
	}
	cfgPath := ConfigPath(cfgDir)

	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("cockpit: could not read %s: %w", cfgPath, err)
	}
	var raw Raw
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("cockpit: cockpit.config.json at %s is not valid JSON: %w", cfgPath, err)
	}
	if err := validate(&raw); err != nil {
		return nil, fmt.Errorf("cockpit: cockpit.config.json at %s is invalid: %w", cfgPath, err)
	}
	warnUnknown(cfgPath, b)

	id, err := loadIdentity(cfgDir)
	if err != nil {
		return nil, err
	}

	be, _ := backend.Lookup(raw.Repo.Mode) // validate has already refused an unknown mode
	repo := repoOf(cfgDir, raw)
	repo.SessionID = id.SessionID
	if err := be.Bind(ctx, repo); err != nil {
		return nil, fmt.Errorf("cockpit: refusing to act — %w", err)
	}

	// Checked after Bind, not before: a backend whose state lives elsewhere (improve, ADR-008)
	// brings the working directory up to date as part of binding, and the files these checks read
	// — trust-tier keys, material — are among what it brings.
	if err := checkTrustTierContents(cfgDir, &raw, id); err != nil {
		return nil, fmt.Errorf("cockpit: cockpit.config.json at %s is invalid: %w", cfgPath, err)
	}

	if err := checkMaterialFiles(cfgDir, raw.Material); err != nil {
		return nil, fmt.Errorf("cockpit: cockpit.config.json at %s is invalid: %w", cfgPath, err)
	}

	cfg := Layout(cfgDir, raw)
	cfg.Identity = id
	cfg.PlanktonKey, cfg.NektonKey = ExpandHome(id.PlanktonKey), ExpandHome(id.NektonKey)
	cfg.Backend, cfg.Repo = be, repo
	cfg.Sections, cfg.sectionValues, _ = orderedObject(b)
	return cfg, nil
}

// Layout is the configuration's fixed paths for the repository rooted at root (ADR-016), without
// binding, identity or backend: what a caller that only needs to know where things are uses.
func Layout(root string, raw Raw) *Config {
	k := filepath.Join(root, Dir)
	runs := raw.Runs.Dir
	if runs == "" {
		runs = DefaultRunsDir
	}
	return &Config{
		Raw:          raw,
		RepoRoot:     root,
		KtonDir:      k,
		PlanktonDir:  filepath.Join(k, "plankton"),
		NektonDir:    filepath.Join(k, "nekton"),
		TemplatesDir: filepath.Join(k, "templates"),
		KeysDir:      filepath.Join(k, "keys"),
		BlobsDir:     filepath.Join(k, "blobs"),
		KeptDir:      filepath.Join(k, "kept"),
		PackagesDir:  filepath.Join(k, "packages"),
		LocalDir:     filepath.Join(k, "local"),
		BinDir:       MachineDir("bin"),
		RunsDir:      filepath.Join(root, filepath.FromSlash(runs)),
	}
}

// MachineDir is a folder of this machine's cache, <UserCacheDir>/kton-cockpit/<name>: state that may be
// deleted at any time and rebuilt (ADR-016 section 2).
func MachineDir(name string) string {
	root, err := os.UserCacheDir()
	if err != nil {
		root = filepath.Join(os.TempDir(), "kton-cockpit-cache")
	}
	return filepath.Join(root, "kton-cockpit", name)
}

// ExpandHome resolves a leading ~/ against the home directory.
func ExpandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

// loadIdentity reads .kton/local/identity.json. No file is not an error: a checkout without an
// identity can still ask, and the verbs that sign say what is missing. A file that names a key inside
// the repository is refused, since a private key in a repository is one commit from being shared
// (ADR-016 section 2, kton-review L3).
func loadIdentity(root string) (Identity, error) {
	var id Identity
	p := IdentityPath(root)
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return id, nil
	}
	if err != nil {
		return id, fmt.Errorf("cockpit: could not read %s: %w", p, err)
	}
	if err := json.Unmarshal(b, &id); err != nil {
		return id, fmt.Errorf("cockpit: %s is not valid JSON: %w", p, err)
	}
	// A checkout whose keys are all agents' (a second machine's lanes, MH 23.12.) names only the keyring: it signs
	// with say --as and as no one of its own, as a checkout with no identity.json does.
	var missing []string
	for name, v := range map[string]string{"session_id": id.SessionID, "plankton_key": id.PlanktonKey, "nekton_key": id.NektonKey} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) == 3 && id.Keyring != "" {
		missing = nil
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return id, fmt.Errorf("cockpit: %s is missing %s", p, strings.Join(missing, ", "))
	}
	for name, v := range map[string]string{"plankton_key": id.PlanktonKey, "nekton_key": id.NektonKey, "keyring": id.Keyring} {
		if v == "" {
			continue
		}
		if !filepath.IsAbs(v) && !strings.HasPrefix(v, "~/") {
			return id, fmt.Errorf("cockpit: %s: %s %q must be absolute or start with ~/: keys live outside the repository (~/.kton-keys)", p, name, v)
		}
		if InsideDir(root, ExpandHome(v)) {
			return id, fmt.Errorf("cockpit: %s: %s %q is inside the repository; a private key never is (move it to ~/.kton-keys)", p, name, v)
		}
	}
	return id, nil
}

// InsideDir reports whether p is dir or below it, after resolving symlinks where they exist.
func InsideDir(dir, p string) bool {
	resolve := func(x string) string {
		x, _ = filepath.Abs(x)
		if r, err := filepath.EvalSymlinks(x); err == nil {
			return r
		}
		return x
	}
	d, q := resolve(dir), resolve(p)
	rel, err := filepath.Rel(d, q)
	return err == nil && relInside(rel, filepath.Separator)
}

// relInside reports whether rel, a path relative to a folder as filepath.Rel gives it, stays in that folder. It
// splits on the platform's separator: on Windows filepath.Rel gives "..\keys" for a sibling, which a test for
// "../" took as inside, so keygen refused every key folder there (v0.5.45, the lanes page's 5.2 on Windows).
func relInside(rel string, sep byte) bool {
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(sep))
}

// findConfigDir locates the cockpit.config.json that governs startDir, in exactly two places and no
// others: startDir itself, and — if startDir is inside a git repository — that repository's root.
//
// It used to walk up to the filesystem root and take the first config it found. That is a weaker
// rule than the one it replaced, and weaker in the direction that matters: the original design
// required the config AT the git root and refused otherwise, so a session in a directory with no
// config of its own could not bind to an ancestor's. Under an unbounded walk it can — including out
// of a git repository it is standing in, into a parent that has one. That is the incident this
// project exists for, reintroduced by a search.
//
// "The declared root proves it was not moved" does not answer it. It proves the config is where it
// says it belongs; it says nothing about whether that is the directory the session was meant to act
// in, which is the whole question.
//
// So: bounded. The config is in startDir, or at the root of the repository that contains it, as a
// backend names that root (cockpit/backend Binder.Root; git: the working tree's top level) — never
// further. In local mode, which names no containing repository, it must be in the directory itself.
func findConfigDir(ctx context.Context, startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	if hasConfig(dir) {
		return dir, nil
	}
	// One step, and only to a place a backend itself names — never an arbitrary ancestor.
	for _, mode := range backend.Modes() {
		b, _ := backend.Lookup(mode)
		if root, rerr := b.Root(ctx, dir); rerr == nil && hasConfig(root) {
			return root, nil
		}
	}
	return "", fmt.Errorf(
		"cockpit: no cockpit.config.json in %s, and none at the root of a repository containing it — the "+
			"config is looked for in those two places only, never in an arbitrary parent directory", startDir)
}

func hasConfig(dir string) bool {
	_, err := os.Stat(ConfigPath(dir))
	return err == nil
}

func validate(raw *Raw) error {
	if err := source.Validate(raw.Federation.Sources); err != nil {
		return err
	}
	var missing []string
	be, ok := backend.Lookup(raw.Repo.Mode)
	if !ok {
		// Named rather than treated as git: a binary that lacks the extension for a mode must say
		// so, not act as some other backend against a repository configured for that one.
		return fmt.Errorf("repo.mode %q is not a mode this cockpit knows (it knows: %s) — a mode an extension "+
			"provides needs a binary built with that extension", raw.Repo.Mode, strings.Join(backend.Modes(), ", "))
	}
	if err := be.Validate(repoOf("", *raw)); err != nil {
		if strings.HasPrefix(err.Error(), "missing required field(s): ") {
			missing = append(missing, strings.TrimPrefix(err.Error(), "missing required field(s): "))
		} else {
			return err
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required field(s): %s", strings.Join(missing, ", "))
	}
	if raw.Runs.Dir != "" {
		if err := validateRepoRelativeDir(raw.Runs.Dir, raw.Private()); err != nil {
			return fmt.Errorf("runs.dir: %w", err)
		}
	}
	for _, sc := range raw.Listen.Rules {
		if _, named := raw.Claims.Scopes[sc]; !named && !contentHashRe.MatchString(sc) {
			return fmt.Errorf("listen.rules: %q is neither a scope named in claims.scopes nor a scope id (sha256:<64 hex>)", sc)
		}
	}
	if err := validateTrustTiers(raw); err != nil {
		return err
	}
	if err := validateEnvironment(raw.Environment); err != nil {
		return err
	}
	if err := validateExecution(raw.Execution, raw.Environment); err != nil {
		return err
	}
	// The policy a reproduces claim is held to (SPEC §8.2). Only "L0" restricts it; any other word would
	// have let every level through without a word, "l0" as readily as "L1".
	if l := raw.Reproduction.RequiredLevel; l != "" && l != "L0" && l != "L1" {
		return fmt.Errorf("reproduction.requiredLevel is %q; it is \"L0\" (byte-identical reproductions only) or \"L1\" "+
			"(normalised ones too)", l)
	}
	if k := raw.Claims.Keep; k != "" && k != "off" {
		return fmt.Errorf("claims.keep is \"off\" or absent, not %q", k)
	}
	if err := validateMaterial(raw.Material); err != nil {
		return err
	}
	if !slices.Contains(IndexKinds, raw.Index.KindOrDefault()) {
		return fmt.Errorf("index.kind %q is not available in this build (have: %s)",
			raw.Index.Kind, strings.Join(IndexKinds, ", "))
	}
	if _, ok := MemoryBytes(raw.Index.MemoryOrDefault()); !ok {
		return fmt.Errorf("index.memory %q is not a limit: a number with an optional b, k, m or g (\"8g\")", raw.Index.Memory)
	}
	if err := validateShims(raw.Shims); err != nil {
		return err
	}
	if m := raw.Query.Memory; m != "" && !queryMemory.MatchString(m) {
		return fmt.Errorf("query.memory %q is not a size docker takes, e.g. 4g, 512m", m)
	}
	if err := validateQueryImage(raw.Query.Image); err != nil {
		return err
	}
	// index.kind "oxigraph" with neither query.image nor index.url runs the daemon as a process from the pinned binary
	// (`cockpit index install`, MH 18.12.). Whether that binary is on this machine is not the configuration's to
	// decide: a repository's configuration is the same everywhere, and a cockpit without an index still reads and
	// writes (PRINCIPLES.md 6). A query says so where it is missing, and so does doctor.
	if d := raw.Claims.DefaultScope; d != "" && d != DefaultScopeBranch {
		return fmt.Errorf("claims.defaultScope is %q; the one rule there is is %q (a claim that names no scope goes into its branch's scope), "+
			"and absent keeps such a claim unscoped", d, DefaultScopeBranch)
	}
	for name, id := range raw.Claims.Scopes {
		if name == "" {
			return fmt.Errorf("claims.scopes has an entry with an empty name; the name is how a claim asks for it")
		}
		if !contentHashRe.MatchString(id) {
			return fmt.Errorf(
				"claims.scopes[%q] must be the content hash of a seeded scope (sha256:<64 hex>), got %q — "+
					"`nekton seed <name> --sign <key> --add --print-id` prints one", name, id)
		}
	}
	if raw.Repo.IsLocal() && raw.Persist.Commit != nil && *raw.Persist.Commit {
		return fmt.Errorf("persist.commit is true but repo.mode is %q — local mode keeps nothing to commit to", ModeLocal)
	}
	if raw.Anchor.RekorURL != "" && raw.Anchor.RekorPubkey == "" {
		return fmt.Errorf(
			"anchor.rekorUrl names a custom log but anchor.rekorPubkey is empty — a log that issues its " +
				"own Signed Entry Timestamp and is then checked against its own key verifies nothing, so a " +
				"fabricated entry would self-verify. Pin the log's public key, or use the public Rekor by " +
				"leaving rekorUrl empty")
	}
	if raw.Anchor.RekorURL != "" && !raw.Anchor.Enabled {
		return fmt.Errorf("anchor.rekorUrl is set but anchor.enabled is not — nothing would be anchored anywhere")
	}
	if raw.Union.Dir != "" {
		// The union files are written into the repo and then committed, so this path is as
		// consequential as a publish path: `../..` escapes the repository, and `keys` or `.git`
		// aims at exactly what publish's denylist exists to keep out — with the difference that
		// nobody has to ask for it, since every record rewrites these files.
		if err := validateRepoRelativeDir(raw.Union.Dir, raw.Private()); err != nil {
			return fmt.Errorf("union.dir: %w", err)
		}
	}
	if raw.Union.Publish && !raw.CommitEnabled() {
		return fmt.Errorf(
			"union.publish is on but this repo does not commit — a published union is a committed file, so " +
				"there would be nowhere for it to go")
	}
	// Only the explicit contradiction is an error. Setting `commit: false` alone is fine and means
	// no sharing either; writing `share: true` next to it states something that cannot happen.
	if rec := raw.Persist.Records; rec != nil && rec.Branch != "" && (!recordsBranch.MatchString(rec.Branch) ||
		strings.HasPrefix(rec.Branch, "-") || strings.Contains(rec.Branch, "..") || strings.HasSuffix(rec.Branch, "/") ||
		strings.HasSuffix(rec.Branch, ".lock")) {
		return fmt.Errorf("persist.records.branch %q is not a branch name", rec.Branch)
	}
	if raw.Persist.Share != nil && *raw.Persist.Share && !raw.Persist.CommitEnabled() {
		return fmt.Errorf("persist.share is true but persist.commit is false — there would be nothing to share")
	}
	return nil
}

// validateExecution refuses a configuration that cannot mean what it says.
func validateExecution(ex Execution, env Environment) error {
	if !ex.Enabled() {
		if ex.Network {
			return fmt.Errorf("execution.network is set but execution.image is not — nothing runs, so nothing is being allowed onto the network")
		}
		return nil
	}
	e, ok := executor.Lookup(ex.Executor)
	if !ok {
		return fmt.Errorf("execution.executor %q is not available in this build (have: %s)",
			ex.Executor, strings.Join(executor.Names(), ", "))
	}
	if v, ok := e.(executor.Validator); ok {
		if err := v.Validate(ex.Options); err != nil {
			return fmt.Errorf("execution.options: %w", err)
		}
	}
	// An executor that runs without an image records what it reports, so a configured image or
	// envRef would be a record naming an environment nothing ran in (ADR-028).
	if ex.NeedsNoImage() {
		if ex.Image != "" {
			return fmt.Errorf("execution.image is set, but execution.executor %q runs without an image — the record "+
				"would name an image nothing ran in. Remove execution.image", ex.Executor)
		}
		if env.EnvRef != "" {
			return fmt.Errorf("environment.envRef is set, but execution.executor %q runs without an image and records "+
				"where it ran itself — the record would name an environment nothing ran in. Remove environment.envRef", ex.Executor)
		}
		return nil
	}
	if !strings.HasPrefix(ex.Image, "oci://") {
		return fmt.Errorf("execution.image must be an oci:// reference, got %q", ex.Image)
	}
	if !strings.Contains(ex.Image, "@sha256:") {
		return fmt.Errorf(
			"execution.image %q has no digest — a tag names whatever it points at today, so running "+
				"\"in that image\" would pin nothing. Use oci://<image>@sha256:<digest>", ex.Image)
	}
	// A repo that says it runs in one environment and records another is not a configuration; it is
	// a false record waiting to be signed.
	if env.EnvRef != "" && env.EnvRef != ex.Image {
		return fmt.Errorf(
			"environment.envRef (%s) and execution.image (%s) disagree: the cockpit would run in one "+
				"environment and pin the other into the foton. Set only execution.image — it is used for both",
			env.EnvRef, ex.Image)
	}
	return nil
}

// validateShims refuses a shim the dispatcher could not run as configured.
func validateShims(shims map[string]Shim) error {
	for name, sh := range shims {
		if name == "" || strings.ContainsAny(name, "/\\ ") {
			return fmt.Errorf("shims: %q is not a tool name (the name a shim is installed under)", name)
		}
		if !slices.Contains(ShimCollectors, sh.Collector) {
			return fmt.Errorf("shims.%s.collector %q is not one this build has (have: %s)", name, sh.Collector, strings.Join(ShimCollectors, ", "))
		}
		if !strings.HasPrefix(sh.Image, "oci://") || !strings.Contains(sh.Image, "@sha256:") {
			return fmt.Errorf("shims.%s.image must be oci://<image>@sha256:<digest>, got %q: a call recorded "+
				"in an image named by a tag pins nothing", name, sh.Image)
		}
		if sh.MaxOutputBytes < 0 {
			return fmt.Errorf("shims.%s.maxOutputBytes must not be negative", name)
		}
		for _, sec := range sh.Secrets {
			if !filepath.IsAbs(sec.Host) && !strings.HasPrefix(sec.Host, "~/") {
				return fmt.Errorf("shims.%s.secrets: host %q must be absolute or start with ~/", name, sec.Host)
			}
			if !strings.HasPrefix(sec.At, "/") {
				return fmt.Errorf("shims.%s.secrets: at %q must be an absolute path inside the image", name, sec.At)
			}
		}
	}
	return nil
}

// validateRepoRelativeDir refuses a directory the cockpit must not write into or commit from.
func validateRepoRelativeDir(dir string, private []string) error {
	if filepath.IsAbs(dir) {
		return fmt.Errorf("%q is an absolute path; it must be repo-relative", dir)
	}
	clean := filepath.ToSlash(filepath.Clean(dir))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%q escapes the repository", dir)
	}
	if strings.HasPrefix(clean, "-") {
		return fmt.Errorf("%q starts with a dash and could be read by git as a flag rather than a path", dir)
	}
	for _, forbidden := range append([]string{Dir}, private...) {
		if forbidden == "" {
			continue
		}
		f := filepath.ToSlash(filepath.Clean(forbidden))
		if clean == f || strings.HasPrefix(clean, f+"/") {
			return fmt.Errorf("%q is inside %s, which the cockpit must not overwrite", dir, forbidden)
		}
	}
	return nil
}

// validateTrustTiers refuses a tier name that is not a plain folder name: a tier is the folder
// .kton/keys/<tier>/, and a name with a separator or a dot-dot would read keys from somewhere else,
// a package's keys/ included (kton-review L2).
func validateTrustTiers(raw *Raw) error {
	seen := map[string]bool{}
	for _, tier := range raw.Trust.Tiers {
		if !tierName.MatchString(tier) {
			return fmt.Errorf("trust.tiers: %q is not a tier name (letters, digits, '_', '-'); a tier is the folder .kton/keys/<tier>/", tier)
		}
		if seen[tier] {
			return fmt.Errorf("trust.tiers names %q twice", tier)
		}
		seen[tier] = true
	}
	return nil
}

var tierName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// IsTierName says whether name may name a trust tier: the rule a configuration's trust.tiers is loaded
// with, for a caller that is about to write a tier's folder before the configuration names it.
func IsTierName(name string) bool { return tierName.MatchString(name) }

// checkTrustTierContents refuses a tier folder holding a private key, by its extension or by its
// contents. A public and a private ed25519 key are the same shape on disk, 64 hex characters, and
// keys.json for viewers is built from the tier folders, so a private key there would be served to
// every viewer. The extension is a floor that holds for any key; the contents check is exact for the
// transposition that actually happens, this checkout's own key copied in by mistake.
func checkTrustTierContents(root string, raw *Raw, id Identity) error {
	private := map[string]string{}
	for _, p := range []string{id.PlanktonKey, id.NektonKey} {
		if p == "" {
			continue
		}
		if b, err := os.ReadFile(ExpandHome(p)); err == nil {
			private[strings.TrimSpace(string(b))] = p
		}
	}
	// A key in two tiers would be counted in whichever the lookup met first, and that order is a
	// map's (kton-review L2b on #143): which tier a decision is recognised in must not be chance.
	type filed struct{ tier, rel string }
	seen := map[string]filed{}
	for _, tier := range raw.Trust.Tiers {
		dir := filepath.Join(root, Dir, "keys", tier)
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue // an empty tier has no folder yet
		}
		for _, e := range ents {
			rel := filepath.ToSlash(filepath.Join(Dir, "keys", tier, e.Name()))
			if strings.EqualFold(filepath.Ext(e.Name()), ".key") {
				return fmt.Errorf("%s is a private key by its extension; tier folders hold PUBLIC halves (.pub) only, "+
					"and keys.json is built from them and shared", rel)
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			if named, isPrivate := private[strings.TrimSpace(string(b))]; isPrivate {
				return fmt.Errorf("%s holds this checkout's own signing key (%s); tier folders hold public halves, "+
					"and keys.json is built from them and shared", rel, named)
			}
			if !strings.EqualFold(filepath.Ext(e.Name()), ".pub") {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(string(b)))
			if prev, ok := seen[key]; ok && prev.tier != tier {
				return fmt.Errorf("one key is in two trust tiers: %s and %s; a key counts in one tier, so remove it from one of them",
					prev.rel, rel)
			}
			seen[key] = filed{tier, rel}
		}
	}
	return nil
}

// ValidateEnvRef checks an exact execution-environment reference, wherever it came from: the
// config, or the caller of cockpit_publish. The substrate does not interpret the value — it may be
// a container image, a nix store path, a run-server id — so the only thing that can be checked is
// the one form that is checkable, and the one that has a common way of being wrong.
func ValidateEnvRef(ref string) error {
	// A tag is a moving target: `oci://img:latest` names whatever that tag points at today, so a
	// reproduction committing to "this environment" would commit to nothing. Only a digest pins.
	if strings.HasPrefix(ref, "oci://") && !strings.Contains(ref, "@sha256:") {
		return fmt.Errorf(
			"envRef %q is an OCI reference without a digest — a tag names whatever it points at "+
				"today, so it pins no environment at all. Use oci://<image>@sha256:<digest>", ref)
	}
	return nil
}

// validateEnvironment rejects the two ways an environment pin can be quietly meaningless. Both
// values are COVERED, so a wrong one does not fail — it silently produces a foton that pins
// something other than what ran, and no later check can tell.
func validateEnvironment(env Environment) error {
	if err := ValidateSpectrum(env.Spectrum); err != nil {
		return err
	}
	return ValidateEnvRef(env.EnvRef)
}

// ValidateSpectrum accepts an environment class only as a content hash in canonical form, as
// `plankton author --environment` does. "sha256:" alone, or a short or upper-case one, would still be
// a class to the descriptor: with envRef carried (ADR-010), two different images would then fall into
// one record under a class that names nothing.
func ValidateSpectrum(spectrum string) error {
	if spectrum == "" {
		return nil
	}
	if n, ok := core.NormalizeContentHash(spectrum); !ok || n != spectrum {
		return fmt.Errorf("environment.spectrum must be an env-spectrum content hash in canonical form "+
			"(sha256: and 64 lowercase hex), got %q", spectrum)
	}
	return nil
}

// AllowsTemplate reports whether template is in the configured claim-template ceiling.
func (c *Config) AllowsTemplate(template string) bool {
	for _, t := range c.Raw.Claims.AllowedTemplates {
		if t == template {
			return true
		}
	}
	return false
}

// TierPubkeys returns the absolute paths of every pubkey configured across all trust tiers,
// paired with the tier name each belongs to. Used by the verify package to resolve a record's
// tier from its actual verifying key, never from a declared keyid.
//
// A tier's keys are the *.pub files in .kton/keys/<tier>/, and nothing else: never a package's keys/
// (kton-review L2), never a file outside the folder.
func (c *Config) TierPubkeys() map[string]string {
	out := map[string]string{}
	for _, tier := range c.Raw.Trust.Tiers {
		for _, p := range c.TierKeys(tier) {
			out[p] = tier
		}
	}
	return out
}

// TierDir is the folder of a tier's public keys.
func (c *Config) TierDir(tier string) string { return filepath.Join(c.KeysDir, tier) }

// TierKeys returns the absolute paths of a tier's public keys, sorted.
func (c *Config) TierKeys(tier string) []string {
	m, _ := dirfiles.Named(c.TierDir(tier), "", ".pub")
	return m
}

// validateMaterial checks the shape of every attachment, and nothing about its contents.
//
// The line it holds is worth stating, because it is the whole point of this block: it refuses
// entries that are unreadable or dangerous, NEVER entries whose scheme it has not heard of. An
// unlisted scheme is a supported case, not an error — the kernel takes it, and so does this.
func validateMaterial(m Material) error {
	seen := map[string]bool{}
	for i, a := range m.Attach {
		where := fmt.Sprintf("material.attach[%d]", i)
		if a.Scheme == "" {
			return fmt.Errorf("%s has no scheme — evidence must say what produced it, even when nothing here can read it", where)
		}
		if strings.ContainsAny(a.Scheme, " \t\"") {
			return fmt.Errorf("%s scheme %q contains whitespace or a quote; it is passed to `plankton attach --scheme` as one token", where, a.Scheme)
		}
		if a.MediaType == "" {
			return fmt.Errorf(
				"%s (scheme %q) has no mediaType — it is required here even for a scheme the kernel has a "+
					"default for, so this repo's records do not change what they carry because a default "+
					"table in the kernel changed", where, a.Scheme)
		}
		if a.File == "" {
			return fmt.Errorf("%s (scheme %q) names no file", where, a.Scheme)
		}
		if filepath.IsAbs(a.File) || !filepath.IsLocal(a.File) {
			return fmt.Errorf(
				"%s file %q must be a repo-relative path inside the repository — evidence is committed with "+
					"the record it is about, so a path outside it would attach bytes nobody receiving the "+
					"record can see", where, a.File)
		}
		if strings.HasSuffix(a.File, ".key") {
			return fmt.Errorf(
				"%s file %q matches *.key — verification material is evidence ABOUT a record and is stored "+
					"and shared with it; a private key must never be attached", where, a.File)
		}
		// A scheme+file pair attached twice would append the same bytes to the record twice. The
		// kernel tolerates it (material is append-only and never deduplicated on write), which is
		// precisely why it is worth catching here instead of leaving a doubled entry in every record.
		k := a.Scheme + "\x00" + a.File
		if seen[k] {
			return fmt.Errorf("%s repeats scheme %q with file %q — it would be attached to every record twice", where, a.Scheme, a.File)
		}
		seen[k] = true
	}
	for i, r := range m.X509Roots {
		if r == "" {
			return fmt.Errorf("material.x509Roots[%d] is empty", i)
		}
		if strings.HasSuffix(r, ".key") {
			return fmt.Errorf("material.x509Roots[%d] (%s) matches *.key — a trust anchor is a certificate, not a private key", i, r)
		}
	}
	return nil
}

// checkMaterialFiles is the half of the check that needs the repository root: the bytes must
// actually be there, and a configured trust anchor must actually parse.
//
// Both are checked at load rather than at publish. A missing certificate discovered mid-publish
// would leave a record authored and its evidence absent, and a root that turns out not to be a
// certificate would silently mean every attachment reports CARRIED forever — a verification that
// never happens, with nothing saying so.
func checkMaterialFiles(root string, m Material) error {
	for i, a := range m.Attach {
		p := filepath.Join(root, a.File)
		if st, err := os.Stat(p); err != nil {
			return fmt.Errorf("material.attach[%d] (scheme %q) names %s, which cannot be read: %w", i, a.Scheme, a.File, err)
		} else if st.IsDir() {
			return fmt.Errorf("material.attach[%d] (scheme %q) names %s, which is a directory", i, a.Scheme, a.File)
		}
	}
	for i, r := range m.X509Roots {
		p := r
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("material.x509Roots[%d] (%s) cannot be read: %w", i, r, err)
		}
		if !x509.NewCertPool().AppendCertsFromPEM(b) {
			return fmt.Errorf(
				"material.x509Roots[%d] (%s) contains no PEM certificate — with no usable root every "+
					"attached certificate would be reported as carried-but-unverified forever, and nothing "+
					"would say why", i, r)
		}
	}
	return nil
}

// ResolvedAttachment is one configured attachment with its path made absolute.
type ResolvedAttachment struct {
	Scheme    string
	MediaType string
	File      string // absolute
}

// Attachments returns every configured attachment with an absolute file path, in config order.
func (c *Config) Attachments() []ResolvedAttachment {
	out := make([]ResolvedAttachment, 0, len(c.Raw.Material.Attach))
	for _, a := range c.Raw.Material.Attach {
		out = append(out, ResolvedAttachment{
			Scheme: a.Scheme, MediaType: a.MediaType,
			File: filepath.Join(c.RepoRoot, a.File),
		})
	}
	return out
}

// X509Roots returns the configured trust anchors as one pool, or nil when none are configured.
//
// nil is meaningful and must not be replaced by the system pool: a caller that gets nil reports
// CARRIED, which is the honest answer when this repo has declared no root to judge against.
func (c *Config) X509Roots() *x509.CertPool {
	if len(c.Raw.Material.X509Roots) == 0 {
		return nil
	}
	pool := x509.NewCertPool()
	for _, r := range c.Raw.Material.X509Roots {
		p := r
		if !filepath.IsAbs(p) {
			p = filepath.Join(c.RepoRoot, p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue // unreadable here means it was readable at load and vanished since; CARRIED is then correct
		}
		pool.AppendCertsFromPEM(b)
	}
	return pool
}

// contentHashRe is the whole of a kton content address. Anchored at both ends: a value that merely
// contains a hash is not one, and a scope id is passed to the substrate as an exact argument.
var contentHashRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ScopeID resolves a scope name to the id the substrate knows it by, or reports that this repo
// configures no such name. The second return is the configured names, so a refusal can say what
// was available rather than only that the ask was wrong.
func (c *Config) ScopeID(name string) (string, []string, bool) {
	names := slices.Sorted(maps.Keys(c.Raw.Claims.Scopes))
	id, ok := c.Raw.Claims.Scopes[name]
	return id, names, ok
}

// Private lists the paths this configuration's backend keeps for itself (git: ".git").
func (r Raw) Private() []string {
	if b, ok := backend.Lookup(r.Repo.Mode); ok {
		return b.Private()
	}
	return nil
}

// repoOf is the configuration as a backend sees it.
func repoOf(dir string, raw Raw) backend.Repo {
	return backend.Repo{Mode: raw.Repo.Mode, Block: raw.Repo.block(), Dir: dir,
		Commit: raw.CommitEnabled(), Share: raw.ShareEnabled()}
}

// validateQueryImage holds the SPARQL image to the rule execution.image follows: a tag names
// whatever it points at today, and a daemon started from it could not be told from another.
// queryMemory is a size docker's --memory takes.
var queryMemory = regexp.MustCompile(`^[1-9][0-9]*[kmg]$`)

func validateQueryImage(img string) error {
	if img != "" && (!strings.HasPrefix(img, "oci://") || !strings.Contains(img, "@sha256:")) {
		return fmt.Errorf("query.image %q is not pinned by digest. Use oci://<image>@sha256:<digest>", img)
	}
	return nil
}
