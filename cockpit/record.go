package cockpit

import "github.com/kton-protocol/kton-cockpit/internal/binaries"

// Record is the public view of one record the core read and verified, as a module reads it to turn it into
// something of its own (ADR-036 section 3: a RecordForm reads one into an execution). It holds only what the
// record says: its id, the command it recorded, the environment it names, and its inputs and outputs by path and
// hash. It is a view, never a source of trust: whoever hands one out has verified the record it came from.
type Record struct {
	ID      string       `json:"id"`
	Cmd     string       `json:"cmd,omitempty"`
	EnvRef  string       `json:"envRef,omitempty"`
	Inputs  []RecordFile `json:"inputs"`
	Outputs []RecordFile `json:"outputs"`
}

// RecordFile is one file of a Record: its path as the record names it and its hash.
type RecordFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// RecordOf is the public view of a record the kernel read: the same fields, nothing added.
func RecordOf(d *binaries.FotonDetail) *Record {
	r := &Record{ID: d.ID, Cmd: d.Cmd, EnvRef: d.EnvRef}
	for _, f := range d.Inputs {
		r.Inputs = append(r.Inputs, RecordFile{Path: f.Path, Hash: f.Hash})
	}
	for _, f := range d.Outputs {
		r.Outputs = append(r.Outputs, RecordFile{Path: f.Path, Hash: f.Hash})
	}
	return r
}
