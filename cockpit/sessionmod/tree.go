package sessionmod

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// The control tree (PLAN-session-module.md section 0, step 2a): groups and sessions in one tree per person, and
// takes that hold a node and everything below it. In this step the tree comes from config.json ("tree") and the
// takes are local (state/takes.json); step 2b reads both from control-node / control-take claims instead. The
// shape Tree prints stays the same.
//
// What a take does here: a rule's wake (session.wake, Flush) is kept, never typed, for every session below a held
// node. The person acts on those sessions as before: wake, attach, start, stop. Release hands the kept wakes to
// each session that is free again, as one look.

// TreeConfig is config.json's "tree": the root's name, this machine's name, and the nodes below the root.
// Sessions of the instance that no node names hang under the root by their own name.
type TreeConfig struct {
	Root    string       `json:"root,omitempty"`    // default "local"
	Machine string       `json:"machine,omitempty"` // default the host name
	Nodes   []NodeConfig `json:"nodes,omitempty"`
}

// NodeConfig is one node: a group (no session) or a session leaf. Parent "" is the root. Attrs are passed
// through to the tree as given (a client's areas, for example); the module reads nothing in them.
type NodeConfig struct {
	Node    string         `json:"node"`
	Label   string         `json:"label,omitempty"`
	Parent  string         `json:"parent,omitempty"`
	Session string         `json:"session,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

// Tree is what `session tree` prints and serve's session/tree answers.
type Tree struct {
	Root     string     `json:"root"`
	Nodes    []TreeNode `json:"nodes"`
	Problems []Problem  `json:"problems"`
}

// TreeNode is one node of the tree: the root first, then parents before their children.
type TreeNode struct {
	Node    string `json:"node"`
	Label   string `json:"label"`
	Parent  string `json:"parent,omitempty"`
	Kind    string `json:"kind"` // "group" or "session"
	Session string `json:"session,omitempty"`
	Machine string `json:"machine,omitempty"` // a session's machine
	// Dir is a session's folder, as session open answers it: a window opens it at the click, before the take
	// (a browser blocks a tab opened seconds after the click; ui-shell 15.12., MH's window).
	Dir   string         `json:"dir,omitempty"`
	Attrs map[string]any `json:"attrs,omitempty"`
	Held  *Held          `json:"held,omitempty"`
}

// Held says which take holds a node: State "held" on the node taken, "below" on every node under it (Node then
// names the node taken). By is who took it; in step 2b the key that signed the take.
type Held struct {
	Take  string `json:"take"`
	By    string `json:"by,omitempty"`
	State string `json:"state"`
	Node  string `json:"node,omitempty"`
}

// Problem is a node or take that is ignored, and why. Claim names the claim once the tree comes from claims
// (step 2b); Node names the config node until then.
type Problem struct {
	Claim  string `json:"claim,omitempty"`
	Node   string `json:"node,omitempty"`
	Reason string `json:"reason"`
}

// Take is one hold, as state/takes.json keeps it.
type Take struct {
	ID    string `json:"take"`
	Node  string `json:"node"`
	By    string `json:"by,omitempty"`
	Since string `json:"since"`
	// RefreshedAt is when the window holding it last said it is still there (take --refresh, every 30 s), TTL how
	// many seconds that counts: the host's sweep releases a take not refreshed within its TTL and hands its
	// sessions back (takesweep.go). A take never refreshed is never swept (windows from before).
	RefreshedAt string `json:"refreshedAt,omitempty"`
	TTL         int    `json:"ttl,omitempty"`
	// Conversation: a window's conversation view holds the session with this take (take --conversation, only on a
	// session node); its Status is conversation, not held (MH 21.12.: open in a conversation is not a hold). A refresh
	// keeps it.
	Conversation bool `json:"conversation,omitempty"`
}

const defaultRoot = "local"

func (h *Host) takesPath() string { return filepath.Join(h.Home, "state", "takes.json") }

func (h *Host) takes() ([]Take, error) {
	var t []Take
	b, err := os.ReadFile(h.takesPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &t)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", h.takesPath(), err)
	}
	return t, nil
}

func (h *Host) saveTakes(t []Take) error {
	if t == nil {
		t = []Take{}
	}
	return writeJSON(h.takesPath(), t)
}

// built is the tree without its holds: nodes by name, children in order, and what was dropped.
type built struct {
	root     string
	machine  string
	order    []string // root first, parents before children
	nodes    map[string]*TreeNode
	children map[string][]string
	session  map[string]string // session name -> its node
	problems []Problem
}

func (h *Host) build() *built {
	tc := h.Config.Tree
	if tc == nil {
		tc = &TreeConfig{}
	}
	b := &built{root: tc.Root, machine: tc.Machine, nodes: map[string]*TreeNode{},
		children: map[string][]string{}, session: map[string]string{}}
	if b.root == "" {
		b.root = defaultRoot
	}
	if b.machine == "" {
		b.machine, _ = os.Hostname()
	}
	bad := func(node, why string, a ...any) {
		b.problems = append(b.problems, Problem{Node: node, Reason: fmt.Sprintf(why, a...)})
	}

	// every config node that is well formed on its own
	cand := map[string]NodeConfig{}
	var names []string
	for _, n := range tc.Nodes {
		switch {
		case !plainName.MatchString(n.Node):
			bad(n.Node, "not a plain name (letters, digits, _ and -)")
		case n.Node == b.root:
			bad(n.Node, "the root's name: the root is not declared as a node")
		case cand[n.Node].Node != "":
			bad(n.Node, "declared twice: the first one counts")
		case n.Session != "" && h.Config.Sessions[n.Session] == nil:
			bad(n.Node, "names session %q, which this instance does not have", n.Session)
		default:
			if n.Parent == "" {
				n.Parent = b.root
			}
			cand[n.Node] = n
			names = append(names, n.Node)
		}
	}
	// a node counts only when its path reaches the root through nodes that count; a session leaf has no children
	ok := map[string]bool{b.root: true}
	var reach func(n string, seen map[string]bool) bool
	reach = func(n string, seen map[string]bool) bool {
		if ok[n] {
			return true
		}
		c, has := cand[n]
		if !has || seen[n] {
			return false
		}
		seen[n] = true
		p, hasP := cand[c.Parent]
		if c.Parent != b.root && (!hasP || p.Session != "") {
			return false
		}
		if reach(c.Parent, seen) {
			ok[n] = true
		}
		return ok[n]
	}
	for _, n := range names {
		if reach(n, map[string]bool{}) {
			continue
		}
		c := cand[n]
		p, hasP := cand[c.Parent]
		switch {
		case c.Parent != b.root && !hasP:
			bad(n, "its parent %q is not a node", c.Parent)
		case c.Parent != b.root && p.Session != "":
			bad(n, "its parent %q is a session, not a group", c.Parent)
		default:
			bad(n, "in a cycle or below a node that does not count")
		}
	}

	b.nodes[b.root] = &TreeNode{Node: b.root, Label: b.root, Kind: "group"}
	for _, n := range names {
		c := cand[n]
		if !ok[n] {
			continue
		}
		if c.Session != "" {
			if other := b.session[c.Session]; other != "" {
				bad(n, "session %q is already the node %q", c.Session, other)
				ok[n] = false
				continue
			}
			b.session[c.Session] = n
		}
		tn := &TreeNode{Node: n, Label: c.Label, Parent: c.Parent, Kind: "group", Session: c.Session, Attrs: c.Attrs}
		if tn.Label == "" {
			tn.Label = n
		}
		if c.Session != "" {
			tn.Kind, tn.Machine = "session", b.machine
		}
		b.nodes[n] = tn
	}
	// the instance's sessions no node names: under the root, by their own name when it is free
	for _, s := range h.Config.names() {
		if b.session[s] != "" {
			continue
		}
		n := s
		if b.nodes[n] != nil {
			n = "session-" + s
		}
		if b.nodes[n] != nil {
			bad(s, "session %q has no free node name", s)
			continue
		}
		b.nodes[n] = &TreeNode{Node: n, Label: s, Parent: b.root, Kind: "session", Session: s, Machine: b.machine}
		b.session[s] = n
		names = append(names, n)
	}
	for _, n := range names { // b.nodes holds only the nodes that count
		if tn := b.nodes[n]; tn != nil {
			b.children[tn.Parent] = append(b.children[tn.Parent], n)
		}
	}
	var walk func(n string)
	walk = func(n string) {
		b.order = append(b.order, n)
		for _, c := range b.children[n] {
			walk(c)
		}
	}
	walk(b.root)
	return b
}

// path is n and its ancestors up to the root, n first.
func (b *built) path(n string) []string {
	var out []string
	for n != "" && b.nodes[n] != nil {
		out = append(out, n)
		n = b.nodes[n].Parent
	}
	return out
}

// below is n and every node under it.
func (b *built) below(n string) []string {
	out := []string{n}
	for _, c := range b.children[n] {
		out = append(out, b.below(c)...)
	}
	return out
}

// holds is the takes that count, by node, and the problems of those that don't: a take of a node not in the
// tree, or one inside another take (the outer one counts).
func (b *built) holds(t []Take) (map[string]Take, []Problem) {
	by := map[string]Take{}
	var probs []Problem
	sort.SliceStable(t, func(i, j int) bool { return len(b.path(t[i].Node)) < len(b.path(t[j].Node)) })
	for _, x := range t {
		if b.nodes[x.Node] == nil {
			probs = append(probs, Problem{Node: x.Node, Reason: fmt.Sprintf("take %s holds a node that is not in the tree", x.ID)})
			continue
		}
		if outer, held := b.cover(by, x.Node); held {
			probs = append(probs, Problem{Node: x.Node, Reason: fmt.Sprintf("take %s is inside take %s of %q", x.ID, outer.ID, outer.Node)})
			continue
		}
		by[x.Node] = x
	}
	return by, probs
}

// cover is the take on n or on its nearest ancestor that has one.
func (b *built) cover(by map[string]Take, n string) (Take, bool) {
	for _, p := range b.path(n) {
		if x, ok := by[p]; ok {
			return x, true
		}
	}
	return Take{}, false
}

// Tree is the control tree with its holds.
func (h *Host) Tree() (Tree, error) {
	b := h.build()
	t, err := h.takes()
	if err != nil {
		return Tree{}, err
	}
	by, probs := b.holds(t)
	out := Tree{Root: b.root, Nodes: []TreeNode{}, Problems: append(b.problems, probs...)}
	for _, n := range b.order {
		tn := *b.nodes[n]
		if s := h.Config.Sessions[tn.Session]; tn.Kind == "session" && s != nil {
			tn.Dir = s.Dir
		}
		if x, ok := b.cover(by, n); ok {
			tn.Held = &Held{Take: x.ID, By: x.By, State: "held"}
			if x.Node != n {
				tn.Held.State, tn.Held.Node = "below", x.Node
			}
		}
		out.Nodes = append(out.Nodes, tn)
	}
	if out.Problems == nil {
		out.Problems = []Problem{}
	}
	return out, nil
}

// takenBy is the take that holds a session, if any.
func (h *Host) takenBy(session string) (Take, bool) {
	b := h.build()
	t, err := h.takes()
	if err != nil || len(t) == 0 {
		return Take{}, false
	}
	by, _ := b.holds(t)
	n := b.session[session]
	if n == "" {
		return Take{}, false
	}
	return b.cover(by, n)
}

// markTakes sets Taken (and TakenConversation, the take's mark) on the sessions of l a take holds, itself or through
// a node above it: session list's table shows a running one as held, one a marked take holds as conversation.
// Nothing when there are no takes or they can't be read (session tree says why).
func (h *Host) markTakes(l []State) {
	t, err := h.takes()
	if err != nil || len(t) == 0 {
		return
	}
	b := h.build()
	by, _ := b.holds(t)
	for i := range l {
		if n := b.session[l[i].Name]; n != "" {
			if x, held := b.cover(by, n); held {
				l[i].Taken, l[i].TakenConversation = x.ID, x.Conversation
			}
		}
	}
}

// TakeNode holds node and everything below it for by. A node already held, itself or through a node above it,
// stays under that take (returned, nothing changes). Takes of nodes below it are merged into the new one: the
// person widens their own hold.
func (h *Host) TakeNode(node, by string) (Take, []string, error) {
	return h.takeNode(node, by, false)
}

// TakeConversation is TakeNode for a window's conversation view: the take is marked Conversation, so the session's
// Status says conversation, not held. node MUST be a session node (session.not-session). A take of exactly node by
// the same person is marked and returned; any other take that already covers node is returned unchanged.
func (h *Host) TakeConversation(node, by string) (Take, []string, error) {
	return h.takeNode(node, by, true)
}

func (h *Host) takeNode(node, by string, conv bool) (Take, []string, error) {
	b := h.build()
	if b.nodes[node] == nil {
		return Take{}, nil, fmt.Errorf("session.node-unknown: %q is not a node of the tree (session tree lists them)", node)
	}
	if conv && b.nodes[node].Kind != "session" {
		return Take{}, nil, fmt.Errorf("session.not-session: %q is a group: a conversation view holds one session", node)
	}
	if by == "" {
		by = os.Getenv("USER")
	}
	t, err := h.takes()
	if err != nil {
		return Take{}, nil, err
	}
	holds, _ := b.holds(t)
	if x, ok := b.cover(holds, node); ok {
		if !conv || x.Node != node || x.By != by || x.Conversation {
			return x, nil, nil
		}
		for i := range t {
			if t[i].ID == x.ID {
				t[i].Conversation = true
				x = t[i]
			}
		}
		if err := h.saveTakes(t); err != nil {
			return Take{}, nil, err
		}
		return x, nil, nil
	}
	under := map[string]bool{}
	for _, n := range b.below(node) {
		under[n] = true
	}
	var keep []Take
	var merged []string
	for _, x := range t {
		if under[x.Node] {
			merged = append(merged, x.ID)
			continue
		}
		keep = append(keep, x)
	}
	nt := Take{ID: newID(), Node: node, By: by, Since: now(), Conversation: conv}
	if err := h.saveTakes(append(keep, nt)); err != nil {
		return Take{}, nil, err
	}
	return nt, merged, nil
}

// ReleaseNode ends the take of node and hands each session below that is free again its kept wakes (a flush in
// the background: delivered when it runs and is idle, kept otherwise). It returns those sessions.
func (h *Host) ReleaseNode(node string) ([]string, error) {
	freed, _, err := h.Release(node)
	return freed, err
}

// Release is ReleaseNode that also says how many wakes each freed session had kept when it was released (the
// number its flush delivers as one look); a session with none is left out.
func (h *Host) Release(node string) ([]string, map[string]int, error) {
	kept := map[string]int{}
	freed, err := h.release(node, kept)
	return freed, kept, err
}

func (h *Host) release(node string, kept map[string]int) ([]string, error) {
	b := h.build()
	t, err := h.takes()
	if err != nil {
		return nil, err
	}
	holds, _ := b.holds(t)
	if b.nodes[node] == nil { // a take of a node that left the tree holds nothing; release drops it (kton-review F1 on #481)
		var keep []Take
		for _, x := range t {
			if x.Node != node {
				keep = append(keep, x)
			}
		}
		if len(keep) == len(t) {
			return nil, fmt.Errorf("session.not-held: %q is not held", node)
		}
		return []string{}, h.saveTakes(keep)
	}
	if _, ok := holds[node]; !ok {
		if x, held := b.cover(holds, node); held {
			return nil, fmt.Errorf("session.not-held: %q is held through take %s of %q; release that node", node, x.ID, x.Node)
		}
		return nil, fmt.Errorf("session.not-held: %q is not held", node)
	}
	var keep []Take
	for _, x := range t {
		if x.Node != node {
			keep = append(keep, x)
		}
	}
	if err := h.saveTakes(keep); err != nil {
		return nil, err
	}
	var freed []string
	for _, n := range b.below(node) {
		s := b.nodes[n].Session
		if s == "" {
			continue
		}
		if _, still := h.takenBy(s); still {
			continue
		}
		freed = append(freed, s)
		if n := len(h.pending(s)); n > 0 {
			kept[s] = n
			if err := h.background("flush", s); err != nil {
				return freed, fmt.Errorf("session.release: released, but no flush of %s could start: %w", s, err)
			}
		}
	}
	return freed, nil
}
