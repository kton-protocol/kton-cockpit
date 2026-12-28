package cockpit

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// Query "feed" (SPEC §9.10) is the union's records in the order they arrived, from a cursor: what
// an application watching the work asks instead of walking the registry's files (mignon's handoff
// 2.2). Each record comes with its verdict — every trusted key that verifies it, with its tier and
// the name the trust configuration gives it — so no program checks a signature itself. A record no
// trusted key verifies is counted, never shown (SPEC §9.1).
//
// The cursor is each registry's position in the kernel's feed (its numbering's epoch and the last
// seq read). A registry whose numbering changed is read again from the start; one that did not move
// is not opened. A federation source that cannot be read is gone past, as by every ask (SPEC §9.8): the
// answer names it in unreadSources, and its position stays in the cursor as it was.

// FeedPage is the answer to query "feed".
type FeedPage struct {
	Records []FeedRecord `json:"records"`
	// Untrusted counts the records past the cursor that no key in the trust tiers verifies.
	Untrusted int `json:"untrusted"`
	// Cursor is where the next call starts; More says this page stopped at the limit.
	Cursor string `json:"cursor"`
	More   bool   `json:"more,omitempty"`
	// Reread names the registries (own, or a source's name) read from their start although the cursor was
	// not the beginning: one whose numbering changed since the cursor, or a source the cursor did not know.
	// Their records after the cursor include old ones.
	Reread []string `json:"reread,omitempty"`
}

// FeedRecord is one record of the union and its verdict. A record two registries of the union hold
// comes once from each; its id is the same.
type FeedRecord struct {
	Kind     string          `json:"kind"` // foton or claim
	ID       string          `json:"id"`
	Registry string          `json:"registry"` // own, or the federation source's name
	Signers  []FeedSigner    `json:"signers"`  // every trusted key that verifies it, in signature order
	Envelope json.RawMessage `json:"envelope"`
}

// FeedSigner is a trusted key that verifies a record: its keyid, tier, and the name its public
// key file gives it in the trust configuration.
type FeedSigner struct {
	KeyID string `json:"keyid"`
	Tier  string `json:"tier"`
	Name  string `json:"name"`
}

const feedLimit = 1000

// feedPos is where the cursor stands in one registry: its numbering, the last seq read, and the
// stamp of its object files then (binaries.Stat.Files), since records not numbered yet change the
// stamp before they change the numbering.
const FeedMaxLimit = 10000 // the most records a feed page holds

type feedPos struct {
	Epoch   string `json:"e"`
	Seq     int    `json:"s"`
	Objects string `json:"o,omitempty"`
	Reread  bool   `json:"r,omitempty"` // read again from its start, not yet to its end
}

func askFeed(ctx context.Context, cfg *config.Config, in AskRequest) (*AskResult, error) {
	switch {
	case in.Ref != "" || len(in.Refs) > 0 || in.Sparql != "":
		return nil, Refuse("argument", "SPEC §9.10", "query feed takes a cursor, not ref or sparql")
	case in.Filter.Active():
		return nil, Refuse("filter.invalid", "SPEC §9.10", "query feed takes no filter: it is every trusted record after the cursor")
	case in.Limit < 0 || in.Limit > FeedMaxLimit:
		return nil, Refuse("argument", "SPEC §9.10", "limit must be from 1 to %d, not %d", FeedMaxLimit, in.Limit)
	}
	cur := map[string]feedPos{}
	if in.Cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil || json.Unmarshal(b, &cur) != nil {
			return nil, Refuse("argument", "SPEC §9.10", "cursor is not one this cockpit handed out")
		}
	}
	limit := in.Limit
	if limit == 0 {
		limit = feedLimit
	}
	signersOf, err := verify.SignersOf(cfg)
	if err != nil {
		return nil, err
	}
	inputs, err := binaries.Inputs(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// The sources' clones are read in place: a pull, which resets them, waits until the feed is done.
	unlock, err := binaries.ReadSources(cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	page := &FeedPage{Records: []FeedRecord{}}
	// Every registry keeps its place unless it is read below: one of a source the read went past (binaries.ReadPast,
	// SPEC §9.8) is not among the inputs, so the next cursor holds it where it stood, and its records after that
	// come once it can be read again, none skipped and none twice.
	next := map[string]feedPos{}
	for k, v := range cur {
		next[k] = v
	}
	read := map[string]bool{} // the registries met so far: one named twice is read once, under its first name
	for _, input := range inputs {
		name := "own"
		if input.Name != binaries.Own {
			name = input.Name
		}
		for _, layer := range []struct{ kind, dir string }{{"foton", input.PlanktonDir}, {"claim", input.NektonDir}} {
			key := feedKey(layer.kind, layer.dir)
			if read[key] {
				continue // read again from cur, it would put the cursor back to where this page began
			}
			read[key] = true
			pos, err := binaries.ReadStat(layer.dir) // the numbering and a stat of the files: nothing parsed
			if err != nil || !binaries.HasStore(layer.dir) {
				continue // no registry
			}
			if pos.Epoch == "" {
				// A store without .seq (a clone: the numbering is never committed, kton 15.12.) is numbered by
				// the read in the order of its files. Its epoch is then its files' stat: unchanged files give
				// the same positions, and any change reads it again from the start.
				pos.Epoch = "files:" + pos.Files
			}
			from := cur[key]
			// A registry renumbered since the cursor, or a source the cursor does not know (one that joined
			// the federation since, or held nothing then), is read from its start: its records after the
			// cursor include old ones. It stays named as such (Reread) until a page has read it to its end.
			// The own registry unknown to a cursor held nothing then, so all of it is new.
			rereading := from.Reread
			if from.Epoch != pos.Epoch {
				rereading = rereading || from.Epoch != "" || (in.Cursor != "" && name != "own")
				from = feedPos{Epoch: pos.Epoch}
			}
			from.Reread = rereading
			if page.More || (!pos.Racy && cur[key].Epoch == pos.Epoch && cur[key].Objects == pos.Files) {
				next[key] = cur[key]
				continue
			}
			if rereading && !slices.Contains(page.Reread, name) {
				page.Reread = append(page.Reread, name)
			}
			recs, err := feed(layer.kind, layer.dir, from.Seq)
			if err != nil {
				return nil, err
			}
			whole := true
			for _, r := range recs {
				if len(page.Records) >= limit {
					page.More, whole = true, false
					break
				}
				from.Seq = r.seq
				verified := signersOf(r.env)
				if len(verified) == 0 {
					page.Untrusted++
					continue
				}
				signers := make([]FeedSigner, len(verified))
				for i, v := range verified {
					signers[i] = FeedSigner{KeyID: v.KeyID, Tier: v.Tier, Name: strings.TrimSuffix(filepath.Base(v.Path), ".pub")}
				}
				env, _ := json.Marshal(r.env)
				page.Records = append(page.Records, FeedRecord{Kind: layer.kind, ID: r.id, Registry: name,
					Signers: signers, Envelope: env})
			}
			// The stamp goes into the cursor only once the registry was read to its end; a page that
			// stopped inside it has to be read on from there. A Racy stamp is not kept (binaries.Stat): a write
			// in the same ctime tick would leave it equal.
			if whole && !pos.Racy {
				from.Objects = pos.Files
			}
			if whole {
				from.Reread = false
			}
			next[key] = from
		}
	}
	b, _ := json.Marshal(next)
	page.Cursor = base64.RawURLEncoding.EncodeToString(b)
	return &AskResult{Query: in.Query, Feed: page,
		FilterApplied: "none — every record after the cursor a key in your trust tiers verifies; the rest are counted"}, nil
}

type fedRecord struct {
	seq int
	id  string
	env core.Envelope
}

// feed is a registry's records after seq, in the order of their positions, read without writing to it. The
// kernels' Records hand them in that order (kton v0.5.4): a page that stops inside a registry keeps the last
// position it read as the cursor, so out of order a page would leave lower positions behind it, never to come.
func feed(kind, dir string, since int) (out []fedRecord, err error) {
	if kind == "foton" {
		reg, err := binaries.OpenPlanktonSource(dir)
		if err != nil {
			return nil, err
		}
		for _, r := range reg.Records(since) {
			out = append(out, fedRecord{r.Seq, r.FotonID, r.Envelope})
		}
		return out, nil
	}
	reg, err := binaries.OpenNektonSource(dir)
	if err != nil {
		return nil, err
	}
	for _, r := range reg.Records(since) {
		out = append(out, fedRecord{r.Seq, r.ClaimID, r.Envelope})
	}
	return out, nil
}

// feedKey names a registry in the cursor: short, and the same for the same directory.
func feedKey(kind, dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	h := sha256.Sum256([]byte(kind + ":" + dir))
	return hex.EncodeToString(h[:6])
}
