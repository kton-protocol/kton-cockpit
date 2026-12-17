package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	nclaim "kton.dev/nekton/claim"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/scope"
)

// Events a frontend gets over serve --stdio when it asks for them (SPEC §12.5): what changed in the
// registries this repository reads, whoever changed them, in the order a frontend needs to act on
// it. The position is the feed's cursor (SPEC §9.10), so a frontend that restarts serve resumes where
// it was, and ktonwatch's /v1/watch and these events share one notion of position.
const (
	EventPublished    = "events/published"
	EventSaid         = "events/said"
	EventSourcePulled = "events/sourcePulled"
	// EventSourcePullFailed says a pull of a federation source failed (whoever pulled: federation pull,
	// sync, a listener, serve), read from the pulls PullSources records, or that the events' feed could not
	// read the source (SPEC §9.8), its error the line that says why.
	EventSourcePullFailed = "events/sourcePullFailed"
	EventIndexMoved       = "events/indexMoved"
)

// PublishedEvent names the steps new in this repository's own registry.
type PublishedEvent struct {
	IDs    []string `json:"ids"`
	Cursor string   `json:"cursor"`
	// Truncated says more arrived than one event carries: query again rather than wait for the rest.
	Truncated bool `json:"truncated,omitempty"`
}

// SaidEvent names the claims new in this repository's own registry, each with what a frontend needs
// to decide whether it shows it, without a query.
type SaidEvent struct {
	IDs       []string    `json:"ids"`
	Claims    []SaidClaim `json:"claims"`
	Cursor    string      `json:"cursor"`
	Truncated bool        `json:"truncated,omitempty"`
}

// SaidClaim is one new claim: its scope (seed and name), its template where this repository knows
// it, its predicate, what it is about, and the trusted keys that signed it.
type SaidClaim struct {
	ID        string      `json:"id"`
	Scope     *EventScope `json:"scope,omitempty"`
	Template  string      `json:"template,omitempty"`
	Predicate string      `json:"predicate,omitempty"`
	About     []string    `json:"about,omitempty"`
	Signers   []string    `json:"signers"`
}

// EventScope names a scope by its seed and the name the seed gives it.
type EventScope struct {
	Seed  string `json:"seed"`
	Label string `json:"label,omitempty"`
}

// SourcePulledEvent says a federation source holds records it did not hold before.
type SourcePulledEvent struct {
	Source string `json:"source"`
	NewIDs int    `json:"newIds"`
	// Head is the source's revision where its kind has one (a git source's commit).
	Head string `json:"head,omitempty"`
	// From and To are where the pulls recorded since the source's last sourcePulled moved it, whoever pulled
	// (PullAttempt's was and now); To is absent when no recorded pull moved it, From also for a first clone.
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Cursor string `json:"cursor"`
}

// SourcePullFailedEvent says the last pull of a source failed, why, and when (PullAttempt.At).
type SourcePullFailedEvent struct {
	Source string `json:"source"`
	Error  string `json:"error"`
	At     string `json:"at"`
}

// IndexMovedEvent follows every published, said and sourcePulled event once a query sees what they
// name. Scopes are the scopes whose claims changed; empty means everything (records, or a source).
// Slot names the view a query reads, so a frontend showing one view ignores another's moves.
//
// With the index, Key names the view's dataset as it now stands, and Graphs and Removed name the view's
// graphs (the record graph, the reader graph, each scope graph) whose content changed or came, and that went,
// since the connection's last indexMoved: a frontend re-asks only the queries that read one of them.
// All says they cannot be named (the first look at a view, another view, one built before graphs
// carried hashes): re-ask everything. Without them (no index, or the view could not be read) the event
// means what it meant before: something changed.
type IndexMovedEvent struct {
	Slot    string       `json:"slot"`
	Key     string       `json:"key,omitempty"`
	Graphs  *[]string    `json:"graphs,omitempty"`
	Removed *[]string    `json:"removed,omitempty"`
	All     bool         `json:"all,omitempty"`
	Scopes  []IndexScope `json:"scopes"`
}

// IndexScope is a scope an indexMoved names, with its graph in the view where the view is known.
type IndexScope struct {
	Seed  string `json:"seed"`
	Label string `json:"label,omitempty"`
	Graph string `json:"graph,omitempty"`
}

// EventsCursor is the present as a cursor: events from it on name only what arrives later.
func (c *Cockpit) EventsCursor(ctx context.Context) (string, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return "", err
	}
	// The present of the sources that can be read: one that cannot (page reads past it) has no place in this
	// cursor yet, so once it can be read it is read from its start, as a source that joined (SPEC §9.10).
	w := &watcher{cfg: cfg}
	for {
		page, err := w.page(ctx)
		if err != nil {
			return "", err
		}
		w.cursor = page.Cursor
		if !page.More {
			return w.cursor, nil
		}
	}
}

// EventsStart is where a connection's events begin: the cursor, and for a connection that names no
// cursor of its own, the view as it stood before that cursor was fixed.
type EventsStart struct {
	Cursor string
	fresh  bool
	view   ViewState
	polls  []func(emit func(string, any)) // the modules' pollers, primed when the start was fixed
	pulls  map[string]PullAttempt         // the pulls recorded when the start was fixed
}

// StartEvents fixes where a connection's events begin. since is a cursor an earlier connection's
// events carried, checked; "" starts now. Starting now reads the view first and fixes the cursor after,
// so a record landing in between is before the cursor yet missing from the baseline, and the first diff
// names it: over-reported, never lost (kton-review N1 on #259); the first indexMoved then names only
// what changed after (F1).
func (c *Cockpit) StartEvents(ctx context.Context, since string) (EventsStart, error) {
	if since != "" {
		if err := c.CheckEventsCursor(ctx, since); err != nil {
			return EventsStart{}, err
		}
		cfg, err := config.Load(ctx, c.dir())
		if err != nil {
			return EventsStart{}, err
		}
		return EventsStart{Cursor: since, polls: c.primedPolls(), pulls: LastPulls(cfg)}, nil
	}
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return EventsStart{}, err
	}
	pulls := LastPulls(cfg)
	var view ViewState
	if cfg.Raw.Index.Kind == "oxigraph" {
		ix, err := LinkedIndex("serve events over index.kind oxigraph")
		if err != nil {
			return EventsStart{}, err
		}
		// Only read, never built: a connection's initialize stays quick (kton-review R1 on #261).
		if _, view, err = ix.View(ctx, cfg, false); err != nil {
			view = nil
		}
	}
	cur, err := c.EventsCursor(ctx)
	if err != nil {
		return EventsStart{}, err
	}
	return EventsStart{Cursor: cur, fresh: true, view: view, polls: c.primedPolls(), pulls: pulls}, nil
}

// primedPolls are the modules' event pollers, each read once so that what they hold now sends nothing.
// StartEvents primes them before initialize answers, so a run queued right after it is new to them and
// its runStarted is sent (a poller primed later, in Watch, could take the run for one it already held).
func (c *Cockpit) primedPolls() []func(emit func(string, any)) {
	var polls []func(emit func(string, any))
	for _, m := range module.All() {
		if m.Events != nil {
			p := m.Events(c.dir())
			p(func(string, any) {})
			polls = append(polls, p)
		}
	}
	return polls
}

// Watch sends the events of the repository c serves to emit, every interval, until ctx ends, from
// start (StartEvents).
func (c *Cockpit) Watch(ctx context.Context, start EventsStart, interval time.Duration, emit func(method string, params any)) error {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return err
	}
	w := &watcher{cfg: cfg, emit: emit, labels: map[string]string{}, cursor: start.Cursor}
	w.polls, w.pulls = start.polls, start.pulls
	if w.polls == nil { // a start made without StartEvents
		w.polls = c.primedPolls()
	}
	if w.pulls == nil {
		w.pulls = LastPulls(cfg)
	}
	if start.fresh {
		// The view as it was when the start was fixed: the first indexMoved names what changed after. A
		// connection resuming from an earlier cursor has none, since the view may already hold what came
		// after that cursor: its first indexMoved says all.
		w.view = start.view
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := w.tick(ctx); err != nil && ctx.Err() == nil {
			// A tick that failed (a registry being written, the index restarting) is tried again at the
			// next one; the cursor did not move, so nothing is lost.
			_ = err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

type watcher struct {
	cfg    *config.Config
	emit   func(string, any)
	cursor string
	labels map[string]string // seed -> its name
	// owed says events went out whose indexMoved has not: the index was not brought up to date yet
	// (a backlog still being read, or the index failed). It stays owed, with the scopes that changed,
	// until an update succeeds, whatever the ticks in between bring (kton-review E1 on #213).
	owed       bool
	everything bool
	scopes     map[string]bool
	// update brings the index up to date and names the view, with its state where there is an index
	// whose view could be read; current, unless a test replaces it.
	update func(context.Context) (string, ViewState, error)
	// view is the view's state the last indexMoved went out at (or the watch started at); nil when
	// unknown, and then the next indexMoved says all.
	view ViewState
	// polls are the modules' event sources (module.Module.Events), each looked at every tick.
	polls []func(emit func(string, any))
	// pulls are the pull attempts already looked at: a failed one not among them is a sourcePullFailed.
	pulls map[string]PullAttempt
	// failed is the error last sent as a source's sourcePullFailed, until the source pulls again: the same
	// failure again (serve's pullMs retrying a remote that is gone) is not sent again.
	failed map[string]string
	// unread is the reason last sent as a sourcePullFailed for a source the feed could not read, until it is
	// read again (unreadable).
	unread map[string]string
	// moved is where the pulls looked at since a source's last sourcePulled moved it.
	moved map[string]sourceMove
	// where is the revision the last successful attempt looked at left each source at. Only a source's last
	// attempt is recorded, so pulls between two looks are seen as the last of them: one that moved the source,
	// followed by one that found nothing new, shows as the later attempt starting where the earlier left off.
	where map[string]string
}

type sourceMove struct{ from, to string }

func (w *watcher) poll() {
	for _, p := range w.polls {
		p(w.emit)
	}
	w.pullsFailed()
}

// pullsFailed looks at the pull attempts recorded since the last look, in the configuration's order: a failed
// one is a sourcePullFailed, unless it is the failure already sent for that source; one that moved the source is
// kept for the source's next sourcePulled. A pull is not the watcher's: whoever pulled (federation pull, sync, a
// listener, serve) records the attempt, and this is where it becomes observable to a connection.
func (w *watcher) pullsFailed() {
	now := LastPulls(w.cfg)
	if w.pulls == nil {
		w.pulls = map[string]PullAttempt{}
	}
	if w.failed == nil {
		w.failed = map[string]string{}
	}
	if w.moved == nil {
		w.moved = map[string]sourceMove{}
	}
	if w.where == nil {
		w.where = map[string]string{}
		for name, a := range w.pulls {
			if a.OK {
				w.where[name] = a.Now
			}
		}
	}
	for _, s := range w.cfg.Raw.Federation.Sources {
		a, ok := now[s.Name]
		if !ok || a == w.pulls[s.Name] {
			continue
		}
		w.pulls[s.Name] = a
		if a.OK {
			delete(w.failed, s.Name)
			from := a.Was
			if p, known := w.where[s.Name]; known && p != a.Was {
				from = p // pulls not looked at, replaced by this one, moved it from p to a.Was
			}
			w.where[s.Name] = a.Now
			if from != a.Now {
				m, seen := w.moved[s.Name]
				if !seen {
					m.from = from
				}
				m.to = a.Now
				w.moved[s.Name] = m
			}
			continue
		}
		if f, sent := w.failed[s.Name]; sent && f == a.Error {
			continue
		}
		w.failed[s.Name] = a.Error
		w.emit(EventSourcePullFailed, SourcePullFailedEvent{Source: s.Name, Error: a.Error, At: a.At})
	}
}

// CheckEventsCursor refuses a since that is no cursor this cockpit hands out: a connection would
// otherwise never get an event (kton-review E2 on #213).
func (c *Cockpit) CheckEventsCursor(ctx context.Context, since string) error {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return err
	}
	ctx, _ = binaries.ReadPast(ctx) // a source that cannot be read does not make a cursor wrong
	_, err = askFeed(ctx, cfg, AskRequest{Query: "feed", Cursor: since, Limit: 1})
	var ref *Refusal
	if errors.As(err, &ref) && ref.Code == "argument" {
		return Refuse("events.cursor", "SPEC §12.5", "since is not a cursor this cockpit's events handed out")
	}
	return err
}

// page reads the feed after the watcher's cursor, past a federation source that cannot be read (SPEC §9.8): the
// rest of the union still comes, the source keeps its place in the cursor, and each such source is said once
// (unreadable).
func (w *watcher) page(ctx context.Context) (*FeedPage, error) {
	ctx, unread := binaries.ReadPast(ctx)
	res, err := askFeed(ctx, w.cfg, AskRequest{Query: "feed", Cursor: w.cursor})
	if err != nil {
		return nil, err
	}
	w.unreadable(unread())
	return res.Feed, nil
}

// unreadable says each federation source the events' feed could not read as a sourcePullFailed, its error the
// reason it could not be read (as the answer's unreadSources gives it): once, and again only for another reason, or once it was read in between. A
// source that cannot be read gives the window nothing new until it can, and this is how the window learns why.
// w.emit is nil for a watcher that only reads the cursor (EventsCursor).
func (w *watcher) unreadable(unread []binaries.UnreadSource) {
	if w.emit == nil {
		return
	}
	if w.unread == nil {
		w.unread = map[string]string{}
	}
	now := map[string]bool{}
	for _, u := range unread {
		now[u.Name] = true
		if w.unread[u.Name] == u.Reason {
			continue
		}
		w.unread[u.Name] = u.Reason
		w.emit(EventSourcePullFailed, SourcePullFailedEvent{Source: u.Name, Error: u.Reason,
			At: time.Now().UTC().Format(time.RFC3339)})
	}
	for name := range w.unread {
		if !now[name] {
			delete(w.unread, name)
		}
	}
}

func (w *watcher) tick(ctx context.Context) error {
	w.poll()
	page, err := w.page(ctx)
	if err != nil {
		return err
	}
	if page.Cursor != w.cursor {
		// Untrusted records move the cursor too: no event names them, but the view may have changed.
		w.owed = true
	}
	if len(page.Records) == 0 {
		w.cursor = page.Cursor
		return w.indexMoved(ctx, page.More)
	}
	run := binaries.New(w.cfg)
	byPred := map[string]string{}
	if set, _, err := run.TemplatesAndAliases(); err == nil {
		for _, n := range set.Names() {
			if t, ok := set.Get(n); ok && t.Predicate != "" {
				byPred[set.Resolve(t.Predicate)] = n
			}
		}
	}
	var published PublishedEvent
	said := SaidEvent{Claims: []SaidClaim{}}
	sources := map[string]int{}
	var order []string
	if w.scopes == nil {
		w.scopes = map[string]bool{}
	}
	for _, r := range page.Records {
		switch {
		case r.Registry != "own":
			if sources[r.Registry] == 0 {
				order = append(order, r.Registry)
			}
			sources[r.Registry]++
			w.everything = true
		case r.Kind == "foton":
			published.IDs = append(published.IDs, r.ID)
			w.everything = true // steps are in no scope graph
		default:
			sc := w.claim(ctx, run, r, byPred)
			said.IDs = append(said.IDs, r.ID)
			said.Claims = append(said.Claims, sc)
			if sc.Scope != nil {
				w.scopes[sc.Scope.Seed] = true
			} else {
				w.everything = true
			}
		}
	}
	if published.IDs != nil {
		published.Cursor, published.Truncated = page.Cursor, page.More
		w.emit(EventPublished, published)
	}
	if said.IDs != nil {
		said.Cursor, said.Truncated = page.Cursor, page.More
		w.emit(EventSaid, said)
	}
	if len(order) > 0 {
		// A pull recorded after this tick's first look moved what the page read: its attempt is written under
		// the lock the page's read waited for, so it is there now.
		w.pullsFailed()
	}
	for _, name := range order {
		m := w.moved[name]
		delete(w.moved, name)
		w.emit(EventSourcePulled, SourcePulledEvent{Source: name, NewIDs: sources[name], Head: w.head(name), From: m.from, To: m.to, Cursor: page.Cursor})
	}
	w.cursor = page.Cursor
	w.owed = true
	return w.indexMoved(ctx, page.More)
}

// indexMoved sends what is owed once a query sees it: the index is brought up to date first, once,
// after a backlog is read to its end rather than per page.
func (w *watcher) indexMoved(ctx context.Context, more bool) error {
	if !w.owed || more {
		return nil
	}
	update := w.update
	if update == nil {
		update = w.current
	}
	slot, state, err := update(ctx)
	if err != nil {
		return err // still owed: the next tick tries again
	}
	ev := IndexMovedEvent{Slot: slot, Scopes: []IndexScope{}}
	if state != nil {
		ev.Key = state.Key()
		c := state.Since(w.view)
		ev.Graphs, ev.Removed, ev.All = &c.Graphs, &c.Removed, c.All
	}
	w.view = state
	if !w.everything {
		for seed := range w.scopes {
			sc := IndexScope{Seed: seed, Label: w.labels[seed]}
			if state != nil {
				sc.Graph = state.ScopeGraph(seed)
			}
			ev.Scopes = append(ev.Scopes, sc)
		}
		sort.Slice(ev.Scopes, func(i, j int) bool { return ev.Scopes[i].Seed < ev.Scopes[j].Seed })
	}
	w.emit(EventIndexMoved, ev)
	w.owed, w.everything, w.scopes = false, false, map[string]bool{}
	return nil
}

// claim reads a new claim for its event entry.
func (w *watcher) claim(ctx context.Context, r binaries.Reader, rec FeedRecord, byPred map[string]string) SaidClaim {
	sc := SaidClaim{ID: rec.ID, Signers: []string{}}
	for _, s := range rec.Signers {
		sc.Signers = append(sc.Signers, s.KeyID)
	}
	var env core.Envelope
	if json.Unmarshal(rec.Envelope, &env) != nil {
		return sc
	}
	st, _, err := nclaim.ParseEnvelope(env)
	if err != nil {
		return sc
	}
	for _, s := range st.Subject {
		if h := s.Digest["sha256"]; h != "" {
			sc.About = append(sc.About, "sha256:"+h)
		} else if s.URI != "" {
			sc.About = append(sc.About, s.URI)
		}
	}
	var p nclaim.Predicate
	if json.Unmarshal(st.Predicate, &p) != nil {
		return sc
	}
	sc.Predicate = p.Predicate.URI
	if sc.Predicate == "" && p.Predicate.Hash != "" {
		sc.Predicate = p.Predicate.Hash
	}
	sc.Template = byPred[sc.Predicate]
	if p.Scope != "" {
		seed := "https://kton.dev/o/" + strings.TrimPrefix(strings.ToLower(p.Scope), "sha256:")
		if _, ok := w.labels[seed]; !ok {
			// Verified against this repository's tiers, as ask labels a scope (SPEC §9.6): "" when the seed is
			// not held, not readable or no tier's. A failure to verify it is no reason to stop the events: the
			// claim goes out without a label, and the label is not kept, so the scope's next claim reads it again
			// (an ask in the scope says why, SPEC §12.5).
			if name, err := scope.Label(ctx, w.cfg, r, p.Scope); err == nil {
				w.labels[seed] = name
			}
		}
		sc.Scope = &EventScope{Seed: seed, Label: w.labels[seed]}
	}
	return sc
}

// head is a git source's commit, read from its local copy; "" for a kind without one.
func (w *watcher) head(name string) string {
	cache, err := binaries.SourceCache(w.cfg, name)
	if err != nil {
		return ""
	}
	out, err := exec.Command("git", "-C", filepath.Join(cache, "clone"), "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// current brings the index up to date with the registries, so the next query sees them, and names
// the view and its state; without an index each query reads the registries as they are, the slot is ""
// and there is no state. A view that could not be read after the update gives no state either: the
// event then says only that something changed.
func (w *watcher) current(ctx context.Context) (string, ViewState, error) {
	if w.cfg.Raw.Index.Kind != "oxigraph" {
		return "", nil, nil
	}
	ix, err := LinkedIndex("serve events over index.kind oxigraph")
	if err != nil {
		return "", nil, err
	}
	return ix.View(ctx, w.cfg, true)
}
