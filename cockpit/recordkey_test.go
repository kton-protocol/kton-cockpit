package cockpit

import (
	"context"
	"strings"
	"testing"
)

// A verified record names the trust file of the key whose signature verified it, for a foton
// (record, producer) and for a claim (about): the reader's key, never a keyid the record declares.
func TestAsk_AVerifiedRecordNamesTheKeyThatVerifiedIt(t *testing.T) {
	ctx := context.Background()
	r := describesRepo(t)
	pub := publishOne(t, r)
	sayValue(t, pub.FotonID, "describes", "a step")
	c := New(Start{})
	for _, in := range []AskRequest{
		{Query: "record", Ref: pub.FotonID},
		{Query: "about", Ref: pub.FotonID},
		{Query: "producer", Ref: "data/out.csv"},
	} {
		out, err := c.Ask(ctx, in)
		if err != nil {
			t.Fatalf("ask %s: %v", in.Query, err)
		}
		if len(out.Records) == 0 {
			t.Fatalf("ask %s: no records", in.Query)
		}
		for _, rec := range out.Records {
			if !rec.Verified {
				continue
			}
			if rec.Key == "" || !strings.HasSuffix(rec.Key, ".pub") {
				t.Errorf("ask %s: verified record %s names key %q, want the verifying trust file", in.Query, rec.ID, rec.Key)
			}
		}
	}
}
