package recordhook

// Verdict is what this cockpit says about one piece of evidence: Verified (checked, holds), Carried (travels
// with the record, nothing here evaluated it: not a defect) or Failed (checked, does NOT hold: reported, never
// dropped, never used to exclude a record on its own).
type Verdict string

const (
	Verified Verdict = "verified"
	Carried  Verdict = "carried"
	Failed   Verdict = "failed"
)

// Reason says WHICH failure, so a caller need not parse Detail. NotBound: a certificate for a different key
// than the one that verified the record (usually a misconfigured file). Unreadable: bytes that cannot be parsed
// as what they are filed as (damage or tampering). Chain: bound to the right key, but nothing configured
// vouches for it (expired, or an unknown root).
type Reason string

const (
	NotBound   Reason = "not-bound"
	Unreadable Reason = "unreadable"
	Chain      Reason = "chain"
)

// Report is one piece of attached evidence, as this cockpit describes it.
type Report struct {
	Scheme    string  `json:"scheme"`
	MediaType string  `json:"mediaType"`
	Bytes     int     `json:"bytes"`
	Verdict   Verdict `json:"verdict"`
	Reason    Reason  `json:"reason,omitempty"` // only on a Failed verdict
	// CheckedBy names what produced the verdict; a fixed string, never a value from the configuration.
	CheckedBy string `json:"checkedBy,omitempty"`
	Detail    string `json:"detail,omitempty"`
}
