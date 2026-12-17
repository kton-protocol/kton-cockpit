package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
	"github.com/kton-protocol/kton-cockpit/internal/repofile"
	"github.com/kton-protocol/kton-cockpit/internal/scope"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
	"github.com/kton-protocol/kton-cockpit/internal/verify"

	"kton.dev/plankton/core"
	"kton.dev/plankton/vocab"
)

// AskRequest is cockpit_ask's argument shape — the "fragen" verb: query the graph. Filter can only
// narrow within the trust tiers configured for this repo; it can never surface a tier or signer
// absent from cockpit.config.json.
type AskRequest struct {
	Query string `json:"query" jsonschema:"one of: record, producer, uses, lineage, reproductions, about, by, scope, ray, sparql, feed, kept"`
	Ref   string `json:"ref,omitempty" jsonschema:"the hash, subject, or value to query (not for sparql); for kept, the claim id or a unique start of it"`
	// Sparql is the query for query "sparql": a SELECT or an ASK someone wrote, over the dataset the
	// vocabulary queries read (SPEC §9.9). Ref and Filter are refused beside it; it narrows itself.
	Sparql string `json:"sparql,omitempty" jsonschema:"for query sparql: a SELECT or ASK over the trusted dataset (SPEC §9.9; see docs/sparql.md). Fotons are in the default graph, claims in named graphs; a record is trusted where it has prov:wasAttributedTo"`
	// Name is, for query "sparql", a query an allowed package brings (claims.allowedPackages), run
	// instead of Sparql and read exactly as Sparql would be.
	Name string `json:"name,omitempty" jsonschema:"for query sparql: run this query of an allowed vocabulary package (claims.allowedPackages) instead of sparql"`
	// Bind gives a sparql query's variables values: each a plain literal, in a VALUES clause
	// appended to the query, so nothing is spliced into its text.
	Bind map[string]string `json:"bind,omitempty" jsonschema:"for query sparql: values for the query's variables as plain literals, e.g. {\"LANE\": \"kton-cockpit\"} binds ?LANE (and $LANE)"`
	// BindTerms gives variables typed values: an IRI, or a literal with a datatype (SPEC §9.9).
	// Reproducible makes a sparql query a query run (ADR-020): evaluated over its pinned dataset in a
	// container, recorded as a foton with its manifest and canonical result, so anyone can reproduce it.
	Reproducible bool `json:"reproducible,omitempty" jsonschema:"for query sparql: run it as a reproducible query run (ADR-020), recorded with everything it read"`
	// Graphs narrow a sparql query, plain or a query run, to these scopes (by name or seed) and loaded files
	// (by hash); unscoped claims and the steps stay in (ADR-020, section 1; SPEC §9.9). Never an index graph's
	// name: those are the index's layout. A name that is none of these is refused.
	Graphs    []string             `json:"graphs,omitempty" jsonschema:"for query sparql (claims dataset, or a reproducible run): narrow it to these scopes (by name or seed id) and loaded files (by sha256); unscoped claims and the steps stay in, and the answer names the claim graphs it read"`
	BindTerms map[string]BoundTerm `json:"bindTerms,omitempty" jsonschema:"for query sparql: values for the query's variables as typed terms, e.g. {\"STEP\": {\"type\": \"iri\", \"value\": \"https://kton.dev/o/…\"}, \"N\": {\"type\": \"literal\", \"value\": \"12\", \"datatype\": \"xsd:integer\"}}"`
	// Limit and TimeoutSeconds bound a sparql answer; the defaults are sparqlLimit and sparqlTimeout.
	Limit          int `json:"limit,omitempty" jsonschema:"for query sparql: the most rows to return; for query feed: the most records (default 1000, at most 10000)"`
	TimeoutSeconds int `json:"timeoutSeconds,omitempty" jsonschema:"for query sparql: how long the query may run (default 30, at most 120)"`
	// Cursor is where query "feed" starts: the cursor the last answer handed out, or empty for
	// the beginning.
	Cursor string `json:"cursor,omitempty" jsonschema:"for query feed: the cursor the last answer returned; empty starts at the beginning"`
	// Dataset is the projection a sparql query reads (ADR-013): "claims", the default, where every
	// claim is a node with its signer, scope, position and whether it is current; or "nanopub", the
	// kernel's projection with each claim as a nanopublication of named graphs.
	Dataset string `json:"dataset,omitempty" jsonschema:"for query sparql: claims (default; a claim is a node: nk:about, nk:predicate, its fields, nk:signer, nk:scope, nk:position, nk:replaces, nk:replacedBy) or nanopub (the kernel's nanopublication graphs)"`
	// Format "sparql-results+json" adds the answer in the standard SPARQL 1.1 Query Results JSON.
	Format string `json:"format,omitempty" jsonschema:"for query sparql: sparql-results+json adds results, the answer in the standard SPARQL 1.1 Query Results JSON with every value's type, datatype and language"`
	// Refs are several endpoints at once, for query "ray": the results of the runs to extract a
	// potential from. Only several runs show which values varied.
	Refs []string `json:"refs,omitempty" jsonschema:"for query ray: the endpoints of several runs (hashes or files)"`
	// Cut, for query "ray", leaves the named executions (foton ids, or a unique prefix) out of the
	// ray, and everything that reaches the endpoints only through them: their outputs reach the rest as
	// plain inputs, fixed or holes. A file a step reads may carry the same bytes as an earlier, unrelated
	// output, and the lineage cannot tell the two apart; the caller can (qualification, after #286).
	Cut []string `json:"cut,omitempty" jsonschema:"for query ray: foton ids (or unique prefixes) of executions to leave out of the ray, with what reaches the endpoints only through them"`
	// Axis is required for query "by" and ignored otherwise: nekton indexes claims under three
	// separate axes and has no combined search, so there is no defensible default to pick here.
	Axis   string     `json:"axis,omitempty" jsonschema:"for query \"by\" only: which index to search — signer, predicate, or object"`
	Filter *AskFilter `json:"filter,omitempty"`
}

// AskFilter narrows an answer. Every dimension can only ever REMOVE records: none of them can
// surface a record the trust configuration would otherwise have excluded, and none can reach past
// the configured tiers. A filter is a question about the answer, not a way to widen it.
//
// A value naming something that does not exist is refused rather than matching nothing. An unknown
// tier, level or signer would otherwise empty the answer and read exactly like "this repository
// trusts none of this" — a typo presenting as a finding.
type AskFilter struct {
	// TrustTier restricts to records a key in that configured tier verified.
	TrustTier string `json:"trustTier,omitempty" jsonschema:"only include records verified against this configured trust tier"`
	// Signer restricts to records a specific key verified — the keyid of a configured public key,
	// never the keyid a record declares about itself.
	Signer string `json:"signer,omitempty" jsonschema:"only include records verified by this keyid (a configured key's, not a record's declared one)"`
	// Level restricts claims to a reproduction level: L0, L1 or L2.
	Level string `json:"level,omitempty" jsonschema:"only include reproduces claims at this level: L0, L1 or L2"`
	// Scope restricts claims to one nekton scope.
	Scope string `json:"scope,omitempty" jsonschema:"only include claims chained under this scope id"`
	// MinReproductions drops a reproductions answer that does not reach this many verified
	// independent producers. The count is the verified one; a self-declared ↻N is refused outright.
	MinReproductions int `json:"minReproductions,omitempty" jsonschema:"for query reproductions: require at least this many verified independent producers"`
}

// active reports whether this filter says anything at all.
//
// A NON-ZERO threshold counts, not a positive one: a negative value narrows nothing but is still
// something the caller wrote, and treating it as an absent filter would skip the validation that
// tells them it is meaningless.
func (f *AskFilter) Active() bool {
	return f != nil && (f.TrustTier != "" || f.Signer != "" || f.Level != "" || f.Scope != "" || f.MinReproductions != 0)
}

// Describe says what was applied, because requirement 2 of the governing brief is that the active
// filter travels with the answer: "no trustworthy cleanup" and "no cleanup" are different findings,
// and a reader who cannot see which filter ran cannot tell them apart.
func (f *AskFilter) Describe() string {
	if !f.Active() {
		return "none — every record verified against a configured trust tier is included; unverified records are always excluded"
	}
	var parts []string
	if f.TrustTier != "" {
		parts = append(parts, "trustTier="+f.TrustTier)
	}
	if f.Signer != "" {
		parts = append(parts, "signer="+f.Signer)
	}
	if f.Level != "" {
		parts = append(parts, "level="+f.Level)
	}
	if f.Scope != "" {
		parts = append(parts, "scope="+f.Scope)
	}
	if f.MinReproductions > 0 {
		parts = append(parts, fmt.Sprintf("minReproductions=%d", f.MinReproductions))
	}
	return strings.Join(parts, ", ")
}

// RecordVerification is what the record actually verified as — resolved from the verifying key,
// never from the record's own declared keyid/by field.
type RecordVerification struct {
	ID       string `json:"id"`
	Tier     string `json:"tier"`
	Verified bool   `json:"verified"`
	// Key is the trust file of the key whose signature verified this record (verify.ResolveTier's
	// verifying key), never a keyid the record declares: a declared keyid is not covered by the
	// signature. "" when no configured key verified it, and in a scope's answer.
	Key string `json:"key,omitempty"`
	// Material is the external evidence attached to this record (kton §8.1), each item carrying
	// whether this cockpit evaluated it. Present only for INCLUDED records, for the same reason Raw
	// is redacted: evidence attached to a record that did not verify is content from an untrusted
	// record, and surfacing it would route around the filter it was excluded by.
	//
	// It is a read per record, so it is gathered only where it can be reported. Empty means nothing
	// is attached — which is the normal case and says nothing bad about the record.
	Material []MaterialReport `json:"material,omitempty"`
	// IllFormed says why an included reproduces claim is not a reproduction a conforming reader counts
	// (kton SPEC §9): it carries no level, or is at L1 and names no normalizer. The claim stays in the
	// answer, flagged, and a warning says so (SPEC §9.4); "" for every other record.
	IllFormed string `json:"illFormed,omitempty"`
	// Locators are where this record's files can be fetched, each signed by a producer this repo
	// trusts (kton §6.6.1: a foton/v1 record carries none itself). Same redaction as Material.
	Locators []verify.Locator `json:"locators,omitempty"`
}

type AskResult struct {
	Query string `json:"query"`
	Ref   string `json:"ref"`
	// Raw is human/debugging context, ASSEMBLED FROM INCLUDED RECORDS ONLY. A record excluded for
	// any reason — unverified, or verified but outside a requested filter — never contributes a line
	// to it.
	//
	// It used to work the other way around: the kernel's text output was scraped and the lines of
	// excluded records were blanked afterwards. That held only under an assumption nothing
	// guaranteed — that a record's id is the first hash on its line — and plankton's own usage text
	// now says the opposite. kton #57 made the reads structured, so an excluded record is not
	// redacted out of the answer, it is never built into it. See internal/binaries/reads.go.
	Raw string `json:"raw"`
	// omitempty matters here, not just for tidiness: without it, jsonschema-go marks these fields
	// required, and a nil slice (the zero value returned on any error path) marshals to JSON null —
	// which then fails the SDK's own output-schema validation with a confusing "type: null, want
	// array" error that masks whatever the real error was.
	Records  []RecordVerification `json:"records,omitempty"`
	Included []string             `json:"included,omitempty"`
	Excluded []string             `json:"excluded,omitempty"`
	// Claims carries the decoded claim axis for the "about" and "by" queries — what each claim
	// actually says, not merely that it exists. It holds ONLY included claims: unlike Raw, which is
	// scraped text that has to be redacted line by line, this is built from parsed records, so an
	// unverified or filtered-out claim is never assembled into it in the first place.
	Claims []binaries.ClaimAxis `json:"claims,omitempty"`
	// Fotons is the lineage-query counterpart of Claims: the foton records "producer", "uses",
	// "lineage" and "reproductions" found, again only the included ones.
	Fotons []binaries.FotonRecord `json:"fotons,omitempty"`
	// VerifiedSigners is plankton's own ↻N for a "reproductions" query — distinct signers whose
	// signature actually verified against the trust keys the cockpit passed it, never a
	// self-declared count. Scoped to the requested tier when the query asked for one.
	VerifiedSigners int `json:"verifiedSigners,omitempty"`
	// Seal is the verdict for query "scope": whether the chain reaches its seed without a gap over
	// the sources this repo holds, who defined the scope, and who has written into it.
	Seal *SealVerdict `json:"seal,omitempty"`
	// Record is the answer to query "record": what one run actually did — its command, the
	// environment it ran in, and every file it named going in and coming out.
	Record *binaries.FotonDetail `json:"record,omitempty"`
	// SignerName is what this repo's trust configuration calls the key that verified, when it
	// names it at all. A keyid is not a person; the tiers are the only place that says whose is whose.
	SignerName string `json:"signerName,omitempty"`
	// ResolvedFrom is set when ref was a file on disk and the answer is about its CONTENTS. The
	// hash is the question the substrate actually answers; the path is how you asked it.
	ResolvedFrom string `json:"resolvedFrom,omitempty"`
	// Proposal is the answer to query "ray": runs, steps, and the candidates to choose from — what
	// ktonpkg.Propose observed, with nothing decided (ADR-006). The packages module makes it, a *ktonpkg.Proposal.
	Proposal any `json:"proposal,omitempty"`
	// ProposalFingerprint names the numbered candidate list of Proposal: extract's numbered picks must
	// be given it, so a number always means the candidate this proposal printed (kton-review C1 on #289).
	ProposalFingerprint string `json:"proposalFingerprint,omitempty"`
	// Endpoints names the files behind the proposal's run endpoints (hash -> repo-relative path),
	// so a person can tell the runs apart by what they produced rather than by run-1, run-2.
	Endpoints map[string]string `json:"endpoints,omitempty"`
	// Executions are the verified records the proposal was made from, as the adapter read them.
	Executions    any    `json:"executions,omitempty"`
	FilterApplied string `json:"filterApplied"`
	// Sparql is the answer to query "sparql": its variables and rows, or an ASK's boolean.
	Sparql *SparqlAnswer `json:"sparql,omitempty"`
	// Feed is the answer to query "feed": trusted records after the cursor, each with its signer,
	// and the next cursor.
	Feed *FeedPage `json:"feed,omitempty"`
	// Kept is the answer to query "kept": the files a claim is about, as the say that signed it
	// recorded them, and how each stands now (SPEC §9.12).
	Kept *KeptAnswer `json:"kept,omitempty"`
	// Index says the answer was read through a derived index (index.kind, ADR-012): which kind,
	// whether the registries were the ones it held from an earlier call, and since when. Absent
	// when they were opened for this call.
	Index *binaries.Answered `json:"index,omitempty"`
	// Warnings are what the person should know about the answer that is not part of it: today, that
	// this checkout's own signing key is in no trust tier, so what it signs is left out of every answer
	// here (SPEC §9.1). A warning never changes the answer.
	Warnings []string `json:"warnings,omitempty"`
	// UnreadSources are the federation sources this answer could not read, each once, with code
	// source.unreadable and why: a branch the remote lacks, no registry there, a remote that did not
	// answer, a fetch that failed (SPEC §9.8). The answer is the own registry's and the other sources';
	// what an unread source holds is not in it, and this says so.
	UnreadSources []binaries.UnreadSource `json:"unreadSources,omitempty"`
}

// Ask answers a query, with the warnings of OwnKeyWarnings on every answer it gives. A federation source
// that cannot be read is gone past and named in UnreadSources (SPEC §9.8); the own registry is never gone
// past. sparql goes past it too, over the union and over the index alike: what the source holds is left out
// of the answer, not answered from an earlier read (SPEC §9.9). feed goes past it too and keeps its place in
// the cursor, so its records come once it can be read again (SPEC §9.10). A query run (reproducible), whose
// record is kept, still fails on it.
func (c *Cockpit) Ask(ctx context.Context, in AskRequest) (*AskResult, error) {
	var cfg *config.Config
	unread := func() []binaries.UnreadSource { return nil }
	if !(in.Query == "sparql" && in.Reproducible) {
		ctx, unread = binaries.ReadPast(ctx)
	}
	out, err := c.ask(ctx, in, &cfg)
	if err == nil && out != nil && cfg != nil {
		out.Warnings = append(out.Warnings, verify.OwnKeyWarnings(cfg)...)
	}
	if u := unread(); len(u) > 0 {
		if out != nil {
			out.UnreadSources = u
		}
		err = refusedPast(err, u)
	}
	return out, err
}

// refusedPast is a refusal over a partial union saying which part it did not read: one UnreadLine per
// source, appended to its reason. Any other error, and nil, is given back as it is.
func refusedPast(err error, unread []binaries.UnreadSource) error {
	var r *Refusal
	if errors.As(err, &r) {
		for _, s := range unread {
			r.Reason += "\n" + UnreadLine(s)
		}
	}
	return err
}

// UnreadLine is how a source an answer could not read is said to a person, one line each.
func UnreadLine(s binaries.UnreadSource) string {
	return fmt.Sprintf("source %s can't be read: %s", s.Name, s.Reason)
}

func (c *Cockpit) ask(ctx context.Context, in AskRequest, loaded **config.Config) (*AskResult, error) {
	if len(in.Cut) > 0 && in.Query != "ray" {
		return nil, Refuse("argument", "SPEC §12.11", "cut applies to query ray only, not %q", in.Query)
	}
	// COCKPIT_TRACE: the phases of an ask, as say's (trace.go); the index marks its own through ctx. Without it, an
	// ask slower than slowAsk prints them in one line.
	tr := slowTrace("ask")
	defer tr.End()
	ctx = trace.With(ctx, tr)
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, Refuse("binding", "SPEC §5", "%v", err)
	}
	if !cfg.Raw.Verbs.Ask {
		return nil, Refuse("verb.disabled", "SPEC §6", "ask is disabled by this repo's cockpit.config.json")
	}
	tr.Mark("open (configuration)")
	*loaded = cfg
	if in.Query == "sparql" {
		ix, err := LinkedIndex("ask sparql")
		if err != nil {
			return nil, err
		}
		return ix.Sparql(ctx, cfg, in)
	}
	if in.Query == "feed" {
		return askFeed(ctx, cfg, in)
	}
	if in.Query == "kept" {
		return askKept(ctx, cfg, in)
	}
	if in.Ref == "" && len(in.Refs) == 0 {
		return nil, Refuse("argument", "", "ask requires ref (the hash, subject, or value to query)")
	}

	r := c.reader(cfg)

	// A file you have is a question you can ask. The substrate indexes bytes, so every lineage
	// query wants a content hash — but the thing in front of somebody is a file, and hashing it by
	// hand first is a step with no judgement in it. A path that exists is hashed and the answer
	// says so; a path that does not is a mistake worth naming, because the alternative was what
	// three first-time users met: an empty answer and exit 0, which reads exactly like "nothing
	// used this file" when the truth was "that is not how you ask".
	resolvedFrom := ""
	if wantsContentHash(in.Query) && !strings.HasPrefix(in.Ref, "sha256:") {
		hash, path, herr := HashLocalFile(ctx, cfg, r, in.Ref)
		switch {
		case herr != nil:
			return nil, Refuse("argument", "", "%v", herr)
		case hash != "":
			resolvedFrom, in.Ref = path, hash
		}
	}

	if msg := validateFilter(ctx, cfg, r, in.Filter); msg != "" {
		return nil, Refuse("filter.invalid", "SPEC §9.2", "%s", msg)
	}
	filter := in.Filter
	if filter == nil {
		filter = &AskFilter{}
	}

	// The two families answer in different shapes and are handled separately rather than being
	// forced through one path. nekton's about/by have a --json mode, so their claims are parsed and
	// filtered structurally. plankton's lineage queries have no --json mode at all, so those stay
	// on scraped text with the line-anchored redaction below.
	tr.Mark("resolve (ref, filter)")
	out, err := dispatchAsk(ctx, cfg, r, in, filter)
	tr.Mark("query and assemble")
	if err != nil {
		return nil, err
	}
	if err := labelScopes(ctx, cfg, r, out.Claims); err != nil {
		return nil, Refuse("kernel", "SPEC §9.6", "%v", err)
	}
	out.ResolvedFrom = resolvedFrom
	out.Index = binaries.AnsweredBy(r)
	return out, nil
}

// labelScopes sets each scoped claim's ScopeLabel, reading each scope's seed once per answer
// (scope.Label: over the union, verified). A seed that is not held, not readable or not trusted
// labels its claims with nothing; an unscoped claim gets no label.
func labelScopes(ctx context.Context, cfg *config.Config, r binaries.Reader, claims []binaries.ClaimAxis) error {
	labels := map[string]string{}
	for i := range claims {
		id := claims[i].Scope
		if id == "" {
			continue
		}
		label, ok := labels[id]
		if !ok {
			var err error
			if label, err = scope.Label(ctx, cfg, r, id); err != nil {
				return fmt.Errorf("reading the seed of scope %s failed: %w", id, err)
			}
			labels[id] = label
		}
		claims[i].ScopeLabel = label
	}
	return nil
}

// ScopeLabel is the name a scope's seed gives it, by its id, as ask labels a claim's scope: read
// over the union of sources and verified against this repository's tiers. "" when the seed is not
// held, not readable or not trusted (SPEC §9.6).
func (c *Cockpit) ScopeLabel(ctx context.Context, id string) (string, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return "", Refuse("binding", "SPEC §5", "%v", err)
	}
	if !cfg.Raw.Verbs.Ask {
		return "", Refuse("verb.disabled", "SPEC §6", "ask is disabled by this repo's cockpit.config.json")
	}
	label, err := scope.Label(ctx, cfg, c.reader(cfg), id)
	if err != nil {
		return "", Refuse("kernel", "SPEC §9.6", "reading the seed of scope %s failed: %v", id, err)
	}
	return label, nil
}

func dispatchAsk(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, filter *AskFilter) (*AskResult, error) {
	switch in.Query {
	case "about", "by":
		return askClaims(ctx, cfg, r, in, filter)
	case "producer", "uses", "lineage", "reproductions":
		return AskLineage(ctx, cfg, r, in, filter)
	case "record":
		return askRecord(ctx, cfg, r, in, filter)
	case "ray":
		rays, err := linkedRays.get("ask ray")
		if err != nil {
			return nil, err
		}
		fmt.Fprintln(os.Stderr, `cockpit: ask {query: "ray"} is an alias of cockpit ray propose for one release (ADR-036)`)
		return rays.Propose(ctx, cfg, r, in, filter)
	case "scope":
		// The one query that asks about a STRUCTURE rather than about a record, and the only place
		// this cockpit reaches a verdict about completeness — which kton §7.4 assigns to a consumer
		// and evaluates "when the seal is relied upon". Relying on it is a read.
		out := AskResult{Query: in.Query, Ref: in.Ref, FilterApplied: filter.Describe()}
		// A name this repository configures stands for its id, as it does for say.
		id := in.Ref
		if named, _, ok := cfg.ScopeID(in.Ref); ok && !strings.HasPrefix(in.Ref, "sha256:") {
			id = named
		}
		verdict, msg := askScope(ctx, cfg, r, id, &out)
		if msg != "" {
			return nil, Refuse("scope", "SPEC §9.6", "%s", msg)
		}
		out.Seal = verdict
		out.Raw = verdict.Line()
		return &out, nil
	default:
		return nil, Refuse("argument", "", "unknown query %q (must be one of: record, producer, uses, lineage, reproductions, about, by, scope, ray, sparql, feed, kept)", in.Query)
	}
}

// askClaims serves the nekton queries. Every claim is verified by id, and only claims that verify
// into a configured trust tier (and, if a filter was given, into that tier) are assembled into the
// answer at all — the excluded ones are accounted for in Records/Excluded but their content is
// never rendered anywhere.
func askClaims(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, filter *AskFilter) (*AskResult, error) {
	var claims []binaries.ClaimAxis
	var err error

	switch in.Query {
	case "about":
		claims, err = r.About(ctx, in.Ref)
	case "by":
		if in.Axis == "" {
			return nil, Refuse("argument", "", "query \"by\" requires axis (signer, predicate, or object) — nekton indexes claims under three separate axes and has no combined search")
		}
		if !binaries.ValidByAxis(in.Axis) {
			return nil, Refuse("argument", "", "unknown axis %q for query \"by\" (must be one of: signer, predicate, object)", in.Axis)
		}
		claims, err = r.By(ctx, binaries.ByAxis(in.Axis), in.Ref)
	}
	if err != nil {
		return nil, Refuse("kernel", "", "query failed: %v", err)
	}

	records := make([]RecordVerification, 0, len(claims))
	included := []string{}
	excluded := []string{}
	includedClaims := []binaries.ClaimAxis{}
	var lines []string
	var warnings []string

	for _, c := range claims {
		tier, verifyingKey, verr := verify.ResolveTier(ctx, r, cfg, c.ID, verify.Claim)
		if verr != nil {
			return nil, Refuse("kernel", "", "verifying %s failed: %v", c.ID, verr)
		}
		verified := tier != verify.Untrusted
		records = append(records, RecordVerification{ID: c.ID, Tier: tier, Verified: verified, Key: verifyingKey})

		if !verified || !filter.keeps(tier, c) {
			excluded = append(excluded, c.ID)
			continue
		}
		mats, merr := recordhook.Describe(ctx, cfg, r, c.ID, recordhook.Claim, verifyingKey)
		if merr != nil {
			return nil, Refuse("kernel", "", "reading the verification material on %s failed: %v", c.ID, merr)
		}
		records[len(records)-1].Material = mats
		included = append(included, c.ID)
		includedClaims = append(includedClaims, c)
		line := c.Line()
		if why := illFormedReproduction(c); why != "" {
			records[len(records)-1].IllFormed = why
			warnings = append(warnings, fmt.Sprintf("%s is an ill-formed reproduction: %s — a conforming reader does not count it (kton SPEC §9)", c.ID, why))
			line += "  [ill-formed reproduction: " + why + "]"
		}
		lines = append(lines, line)
	}

	return &AskResult{
		Query:         in.Query,
		Ref:           in.Ref,
		Raw:           strings.Join(lines, "\n"),
		Records:       records,
		Included:      included,
		Excluded:      excluded,
		Claims:        includedClaims,
		FilterApplied: filter.Describe(),
		Warnings:      warnings,
	}, nil
}

// ReproducesPredicate is the predicate of a reproduction claim, nk:reproduces (kton SPEC §9): kton's own
// vocab.Reproduces (kton v0.5.7), not an IRI the cockpit mints.
const ReproducesPredicate = vocab.Reproduces

// illFormedReproduction says why c, a reproduces claim, is one a conforming reader rejects (kton SPEC §9,
// kton #362): it carries no level, or it is at L1 and names no normalizer it was compared under. "" for a
// well-formed one and for any claim of another predicate. Reading warns and never refuses: the claim stays
// in the answer, flagged.
func illFormedReproduction(c binaries.ClaimAxis) string {
	if c.Predicate != ReproducesPredicate {
		return ""
	}
	obj, _ := c.Object.(map[string]any)
	switch lvl, _ := obj["level"].(string); {
	case lvl == "":
		return "it carries no level"
	case lvl == "L1":
		if n, _ := obj["normalizer"].(string); strings.TrimSpace(n) == "" {
			return "it is at L1 and names no normalizer it was compared under"
		}
	}
	return ""
}

// AskLineage serves the plankton queries. Every foton the query names is verified by id, and only
// fotons that verify into a configured trust tier (and, if a filter was given, into that tier) are
// assembled into the answer — the rest are accounted for in Records/Excluded, never rendered.
//
// This used to scrape ids out of plankton's prose with a regex and then blank whole lines of it.
// That worked only while a record's own id happened to be the first hash on its line — an
// assumption no doc guaranteed and no test upstream protected. kton #57 gave these four queries a
// --json mode where the id is a named field, so the assumption is gone rather than defended.
func AskLineage(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, filter *AskFilter) (*AskResult, error) {
	if in.Query == "reproductions" {
		return askReproductions(ctx, cfg, r, in, filter)
	}

	var res *binaries.LineageResult
	var err error
	switch in.Query {
	case "producer":
		res, err = r.Producer(ctx, in.Ref)
	case "uses":
		res, err = r.Uses(ctx, in.Ref)
	case "lineage":
		res, err = r.Lineage(ctx, in.Ref)
	}
	if err != nil {
		return nil, Refuse("kernel", "", "query failed: %v", err)
	}

	keyidOf, kerr := keyidsByPath(ctx, cfg, r)
	if kerr != nil {
		return nil, Refuse("kernel", "", "resolving this repo's configured keys failed: %v", kerr)
	}

	out := AskResult{Query: in.Query, Ref: in.Ref, FilterApplied: filter.Describe()}
	var lines []string
	for _, rec := range res.Records {
		included, verr := siftFoton(ctx, cfg, r, rec.ID, filter, keyidOf, &out)
		if verr != "" {
			return nil, Refuse("kernel", "", "%s", verr)
		}
		if included {
			out.Fotons = append(out.Fotons, rec)
			lines = append(lines, rec.Line())
		}
	}
	out.Raw = joinWithWarning(lines, res.Warning)
	return &out, nil
}

// askReproductions answers ↻N. The count is plankton's own, computed over exactly the keys the
// cockpit hands it — which is why the tier filter is passed down rather than applied afterwards: a
// count taken over every tier and then labelled as one tier's would be a filtered answer that is
// not filtered.
func askReproductions(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, filter *AskFilter) (*AskResult, error) {
	res, err := r.Reproductions(ctx, in.Ref, filter.TrustTier)
	if err != nil {
		return nil, Refuse("kernel", "", "query failed: %v", err)
	}

	keyidOf, kerr := keyidsByPath(ctx, cfg, r)
	if kerr != nil {
		return nil, Refuse("kernel", "", "resolving this repo's configured keys failed: %v", kerr)
	}

	signersOf, serr := verify.SignersOf(cfg)
	if serr != nil {
		return nil, Refuse("kernel", "", "resolving this repo's configured keys failed: %v", serr)
	}

	// One entry per producer: a record two trusted keys signed is two producers, and each entry carries
	// the tier and trust file of ITS signer, so the tier and signer filters select producers by their
	// own key. The record's tier (verify.ResolveTier) is its first verifying key's, which is one
	// signer's: labelling every producer with it, or filtering every producer by it, answered for the
	// wrong party (a lab's co-signature read as the reader's own, and --tier lab found nothing).
	out := AskResult{Query: in.Query, Ref: in.Ref, FilterApplied: filter.Describe()}
	var lines []string
	for _, p := range res.Producers {
		tier, key, verr := producerKey(ctx, r, signersOf, p)
		if verr == "" {
			var included bool
			included, verr = siftVerified(ctx, cfg, r, p.ID, tier, key, filter, keyidOf, &out)
			if included {
				out.Fotons = append(out.Fotons, binaries.FotonRecord{ID: p.ID})
				lines = append(lines, fmt.Sprintf("%s  by key:%s", p.ID, p.KeyID))
			}
		}
		if verr != "" {
			return nil, Refuse("kernel", "", "%s", verr)
		}
	}
	// A record is "not shown" only when none of its producers is: one producer of it left out by the
	// signer filter does not hide the record another producer of it shows.
	var excluded []string
	for _, id := range out.Excluded {
		if !slices.Contains(out.Included, id) && !slices.Contains(excluded, id) {
			excluded = append(excluded, id)
		}
	}
	out.Excluded = excluded
	out.VerifiedSigners = res.DistinctSigners
	// A threshold on the count is the one dimension that can empty an answer without excluding any
	// single record: the records are fine, there are just not enough of them. Said plainly rather
	// than by returning nothing.
	if filter.MinReproductions > 0 && res.DistinctSigners < filter.MinReproductions {
		out.Included, out.Fotons, lines = nil, nil, nil
		summaryPrefix := fmt.Sprintf(
			"below the requested threshold: %d verified independent producer(s), %d asked for.\n",
			res.DistinctSigners, filter.MinReproductions)
		out.Raw = summaryPrefix
		out.FilterApplied = filter.Describe()
		return &out, nil
	}
	summary := fmt.Sprintf("reproductions: %d distinct verified signer(s) produced %s (%d producer foton(s))",
		res.DistinctSigners, res.Output, res.ProducerFotons)
	if res.ExcludedUntrusted > 0 {
		summary += fmt.Sprintf("; %d producer foton(s) excluded — signed by no key this repo trusts",
			res.ExcludedUntrusted)
	}
	out.Raw = joinWithWarning(append([]string{summary}, lines...), res.Warning)
	return &out, nil
}

// siftFoton verifies one foton id and records the verdict on out, reporting whether it belongs in
// the answer. The second return value is a non-empty error message.
func siftFoton(ctx context.Context, cfg *config.Config, r binaries.Reader, id string, filter *AskFilter, keyidOf map[string]string, out *AskResult) (bool, string) {
	tier, verifyingKey, err := verify.ResolveTier(ctx, r, cfg, id, verify.Foton)
	if err != nil {
		return false, fmt.Sprintf("verifying %s failed: %v", id, err)
	}
	return siftVerified(ctx, cfg, r, id, tier, verifyingKey, filter, keyidOf, out)
}

// producerKey is the tier and trust file of the key a reproductions producer stands for: the
// configured key whose signature on the record verifies and whose keyid the kernel reported for it.
// Untrusted when none does (the kernel counted it under a key this configuration no longer holds).
// The second return value is a non-empty error message.
func producerKey(ctx context.Context, r binaries.Reader, signersOf func(core.Envelope) []verify.Signer, p binaries.ReproductionProducer) (string, string, string) {
	raw, err := r.EnvelopeFor(ctx, p.ID)
	if err != nil {
		return verify.Untrusted, "", fmt.Sprintf("verifying %s failed: %v", p.ID, err)
	}
	var env core.Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return verify.Untrusted, "", fmt.Sprintf("verifying %s failed: the stored envelope is not readable: %v", p.ID, err)
	}
	for _, s := range signersOf(env) {
		if s.KeyID == p.KeyID {
			return s.Tier, s.Path, ""
		}
	}
	return verify.Untrusted, "", ""
}

// siftVerified is siftFoton for a record whose verifying key is already known.
func siftVerified(ctx context.Context, cfg *config.Config, r binaries.Reader, id, tier, verifyingKey string, filter *AskFilter, keyidOf map[string]string, out *AskResult) (bool, string) {
	verified := tier != verify.Untrusted
	out.Records = append(out.Records, RecordVerification{ID: id, Tier: tier, Verified: verified, Key: verifyingKey})
	// A foton carries no level and no scope; those dimensions are claim-shaped, so a lineage answer
	// is narrowed by tier and signer only. Naming a claim dimension on a lineage query is not an
	// error — it simply has nothing to act on here, and describe() still reports it, so a reader can
	// see that the filter they asked for did not apply rather than assuming it did.
	if !verified || !filter.keepsFoton(tier, keyidOf[verifyingKey]) {
		out.Excluded = append(out.Excluded, id)
		return false, ""
	}
	mats, merr := recordhook.Describe(ctx, cfg, r, id, recordhook.Foton, verifyingKey)
	if merr != nil {
		return false, fmt.Sprintf("reading the verification material on %s failed: %v", id, merr)
	}
	out.Records[len(out.Records)-1].Material = mats
	locs, lerr := verify.Locators(ctx, r, cfg, id)
	if lerr != nil {
		return false, fmt.Sprintf("reading the locators on %s failed: %v", id, lerr)
	}
	out.Records[len(out.Records)-1].Locators = locs
	out.Included = append(out.Included, id)
	return true, ""
}

// joinWithWarning appends plankton's success-path stderr, if any, as a clearly delimited block —
// a degraded "this read is INCOMPLETE" notice must not vanish just because it was not an error.
func joinWithWarning(lines []string, warning string) string {
	raw := strings.Join(lines, "\n")
	if warning != "" {
		raw += "\n\n[stderr]\n" + warning
	}
	return raw
}

// validateFilter refuses a filter naming something this repo does not have. The second return value
// is a non-empty error message.
func validateFilter(ctx context.Context, cfg *config.Config, r binaries.Reader, f *AskFilter) string {
	if !f.Active() {
		return ""
	}
	if f.TrustTier != "" {
		if !slices.Contains(cfg.Raw.Trust.Tiers, f.TrustTier) {
			return fmt.Sprintf(
				"no trust tier named %q is configured (this repo has: %s) — an unknown tier would match "+
					"nothing and read as though nothing here verified",
				f.TrustTier, strings.Join(sortedTierNames(cfg), ", "))
		}
	}
	switch f.Level {
	case "", "L0", "L1", "L2":
	default:
		return fmt.Sprintf("level %q is not one of L0, L1, L2", f.Level)
	}
	if f.MinReproductions < 0 {
		return "minReproductions cannot be negative"
	}
	if f.Signer != "" {
		// The keyid must name a key this repo CONFIGURES. Accepting any keyid would be filtering on
		// what a record says about itself, which is the thing SPEC §9.1 refuses to use.
		byPath, err := keyidsByPath(ctx, cfg, r)
		if err != nil {
			return fmt.Sprintf("could not resolve this repo's configured keys: %v", err)
		}
		known := make([]string, 0, len(byPath))
		for _, kid := range byPath {
			if kid == f.Signer {
				return ""
			}
			known = append(known, kid)
		}
		sort.Strings(known)
		return fmt.Sprintf(
			"no configured key has keyid %q (this repo configures: %s) — filtering on a keyid this repo "+
				"does not hold would be filtering on what a record claims about itself",
			f.Signer, strings.Join(known, ", "))
	}
	return ""
}

// sortedTierNames lists this repo's configured tiers, for an error that says what IS available.
func sortedTierNames(cfg *config.Config) []string {
	names := slices.Clone(cfg.Raw.Trust.Tiers)
	sort.Strings(names)
	return names
}

// keepsFoton decides whether a FOTON survives. A foton carries no level and no scope, so only the
// tier and the verifying key apply; the claim-shaped dimensions have nothing here to act on, and
// describe() still reports them so a reader sees that what they asked for did not bite.
func (f *AskFilter) keepsFoton(tier, verifiedBy string) bool {
	if f.TrustTier != "" && tier != f.TrustTier {
		return false
	}
	if f.Signer != "" && verifiedBy != f.Signer {
		return false
	}
	return true
}

// KeepsProducer reports whether a reproductions answer shows the producer one of its records entries
// stands for: verified, and kept by the tier and signer filters on that producer's own key, as the
// answer itself decided. Every query but reproductions has one entry per record.
func (f *AskFilter) KeepsProducer(cfg *config.Config, rv RecordVerification) bool {
	if !rv.Verified {
		return false
	}
	if f == nil {
		return true
	}
	keyid := ""
	for _, k := range cfg.TrustedKeys() {
		if k.Path == rv.Key {
			keyid = k.KeyID
		}
	}
	return f.keepsFoton(rv.Tier, keyid)
}

// keyidsByPath maps each configured pubkey path to the keyid a signature carries for it. Resolved
// once per call rather than per record: it is one substrate invocation per configured key, and the
// answer cannot change while a call is running.
func keyidsByPath(ctx context.Context, cfg *config.Config, r binaries.Reader) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range cfg.TrustedKeys() {
		if k.ReadErr != nil {
			return nil, k.ReadErr
		}
		if k.ParseErr != nil {
			return nil, fmt.Errorf("%s is not a public key: %w", k.Path, k.ParseErr)
		}
		out[k.Path] = k.KeyID
	}
	return out, nil
}

// keeps decides whether a CLAIM survives the filter, given the tier it verified into.
func (f *AskFilter) keeps(tier string, c binaries.ClaimAxis) bool {
	if f.TrustTier != "" && tier != f.TrustTier {
		return false
	}
	if f.Scope != "" && c.Scope != f.Scope {
		return false
	}
	if f.Level != "" && claimLevel(c) != f.Level {
		return false
	}
	if f.Signer != "" && !carriesSignature(c, f.Signer) {
		return false
	}
	return true
}

// claimLevel reads the reproduction level out of a claim's object, or "" when it carries none. The
// object is free-form vocabulary, so this reads a field rather than assuming a shape.
func claimLevel(c binaries.ClaimAxis) string {
	obj, ok := c.Object.(map[string]any)
	if !ok {
		return ""
	}
	lvl, _ := obj["level"].(string)
	return lvl
}

// carriesSignature reports whether keyid signed this claim. It reads the envelope's signature list,
// which is what the record actually carries — the filter is only reached for a record that already
// verified (SPEC §9.1), so this narrows within what verification established rather than replacing it.
func carriesSignature(c binaries.ClaimAxis, keyid string) bool {
	for _, k := range c.SignatureKeyIDs {
		if k == keyid {
			return true
		}
	}
	return false
}

// askRecord answers "what did this run actually do", given the id a publish returned.
//
// Every other lineage query takes a FILE hash, which makes a foton id an answer and never a
// question: the thing the cockpit hands you when you publish could not be used to ask it anything.
// Two first-time users hit that independently and both named it their biggest obstacle, and both
// worked around it by decoding the registry's stored payloads themselves.
//
// The signer is reported as the key that actually verified, and named when this repo's
// configuration names it — a keyid is not a person, and the trust tiers are the only place that
// says whose key is whose.
func askRecord(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, filter *AskFilter) (*AskResult, error) {
	out := AskResult{Query: in.Query, Ref: in.Ref, FilterApplied: filter.Describe()}
	rec, err := r.FotonByID(ctx, in.Ref)
	if err != nil {
		if !strings.HasPrefix(in.Ref, "sha256:") {
			return nil, Refuse("argument", "",
				"%v\n\nThis query takes the foton id a publish returned (sha256:…), not a path. "+
					"To go the other way — from bytes to the run that made them — use producer.", err)
		}
		return nil, Refuse("kernel", "", "%v", err)
	}

	tier, verifyingKey, verr := verify.ResolveTier(ctx, r, cfg, rec.ID, verify.Foton)
	if verr != nil {
		return nil, Refuse("kernel", "", "verifying %s: %v", rec.ID, verr)
	}
	verified := tier != verify.Untrusted
	out.Records = []RecordVerification{{ID: rec.ID, Tier: string(tier), Verified: verified, Key: verifyingKey}}
	if verified {
		out.Included = []string{rec.ID}
	} else {
		out.Excluded = []string{rec.ID}
	}
	out.Record = rec
	out.SignerName = signerName(cfg, rec.SignerKeyID)
	out.Raw = recordLines(rec, out.SignerName)
	return &out, nil
}

// signerName turns a keyid into whatever this repo's configuration calls that key, or "" when it
// names no such key. Derived from the trust tiers because that is the only place in the system
// that connects a key to a name at all.
func signerName(cfg *config.Config, keyID string) string {
	if keyID == "" {
		return ""
	}
	for _, k := range cfg.TrustedKeys() {
		if k.Pub != nil && k.KeyID == keyID {
			name := strings.TrimSuffix(filepath.Base(k.Path), ".pub")
			return name + " (" + k.Tier + ")"
		}
	}
	return ""
}

func recordLines(rec *binaries.FotonDetail, signer string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", rec.ID)
	fmt.Fprintf(&b, "  cmd      %s\n", rec.Cmd)
	switch {
	case len(rec.RanIn) > 0: // carried (ADR-010): each producer says where it ran, the class is covered
		for _, ri := range rec.RanIn {
			fmt.Fprintf(&b, "  ran in   %s  (said by key:%s; class %s)\n", ri.EnvRef, ri.Signer, rec.Environment)
		}
	case rec.EnvRef != "":
		fmt.Fprintf(&b, "  ran in   %s\n", rec.EnvRef)
	}
	who := rec.SignerKeyID
	if signer != "" {
		who = signer + "  key:" + rec.SignerKeyID
	}
	fmt.Fprintf(&b, "  signed   %s\n", who)
	for _, f := range rec.Inputs {
		fmt.Fprintf(&b, "  in       %-52s %s\n", f.Path, f.Hash)
	}
	for _, f := range rec.Outputs {
		fmt.Fprintf(&b, "  out      %-52s %s\n", f.Path, f.Hash)
	}
	return b.String()
}

// wantsContentHash says whether this query's ref names BYTES.
//
// The lineage queries do: they are answered out of an index keyed on content. `about` does too — a
// claim's subject is a hash or a URI. `record` does not (its ref is a foton id, which is not the
// hash of any file), and neither does `by`, whose ref is a value on an axis. Resolving a path for
// those would turn a wrong question into a differently wrong question.
func wantsContentHash(query string) bool {
	switch query {
	case "producer", "uses", "lineage", "reproductions", "about":
		return true
	}
	return false
}

// HashLocalFile turns a path into the hash of what is in it, or returns "" when ref is not a path
// this can resolve — `about` legitimately takes URIs, so not-a-file is not always an error.
//
// Repo-relative first, then as given. That order matters: inside a participant repo the paths
// people say out loud are repo-relative, and they are also what the records name.
func HashLocalFile(ctx context.Context, cfg *config.Config, r binaries.Reader, ref string) (hash, resolved string, err error) {
	// The same resolver as say's subject, without its containment: ask signs nothing, so asking
	// about a file outside the repository is a lookup. Only a regular file is read, and the read
	// never blocks (kton-review S2 on #148).
	rel := filepath.Clean(ref)
	cwdAbs, _ := filepath.Abs(rel)
	for _, c := range []struct{ root, path string }{{cfg.RepoRoot, rel}, {filepath.Dir(cwdAbs), cwdAbs}} {
		h, reported, herr := repofile.Hash(c.root, c.path, false)
		switch {
		case errors.Is(herr, repofile.ErrNotFound):
			continue
		case herr != nil && strings.Contains(herr.Error(), "is a directory"):
			return "", "", fmt.Errorf(
				"%s is a directory. Ask about one file, or about the hash of the bytes you mean", ref)
		case herr != nil:
			return "", "", fmt.Errorf("reading %s: %w", ref, herr)
		}
		if c.root != cfg.RepoRoot {
			reported = filepath.ToSlash(rel)
		}
		return h, reported, nil
	}
	// Not a file. For `about` that is fine — a subject may be a URI. For the lineage queries it is
	// the mistake this whole function exists to stop being silent.
	if strings.Contains(ref, "://") {
		return "", "", nil
	}
	return "", "", fmt.Errorf(
		"%q is neither a sha256:… hash nor a file that exists here.\n"+
			"Lineage queries are answered from the CONTENT of a file, so give either the hash or a "+
			"path to the bytes and this will hash them for you.", ref)
}
