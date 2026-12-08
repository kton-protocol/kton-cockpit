package backend

import "fmt"

// BranchMismatch is a Binder declining a checkout because the configuration names a branch
// (repo.branch) and another one, or none, is checked out (SPEC §5.2). It is an error a caller finds
// with errors.As through any wrapping, so a frontend shows the two branches from fields rather than
// from the wording.
//
// Written is the branch the configuration names. Checkout is the branch checked out, "" on a
// detached HEAD; Detached is then the reason git gave, kept for the message.
type BranchMismatch struct {
	Written  string `json:"written"`
	Checkout string `json:"checkout"`
	Detached error  `json:"-"`
}

func (e *BranchMismatch) Error() string {
	if e.Checkout == "" {
		why := e.Detached
		if why == nil {
			why = fmt.Errorf("HEAD is detached: no branch is checked out")
		}
		return fmt.Sprintf("cockpit.config.json names the branch %s: %v — refusing to write elsewhere", e.Written, why)
	}
	return fmt.Sprintf(
		"branch mismatch: cockpit.config.json names the branch %s, but %s is checked out — refusing to write another branch",
		e.Written, e.Checkout)
}

// Unwrap is the reason git gave for a detached HEAD, nil otherwise.
func (e *BranchMismatch) Unwrap() error { return e.Detached }
