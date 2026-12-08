package cli

// doctorrefused.go is doctor on a checkout the configuration refuses in a way a person fixes by
// switching branch: repo.branch names one branch and another, or none, is checked out (SPEC §5.2).
// Doctor then says so, with both branches as fields, and ends as not ready (exit 3) instead of
// failing with the refusal: a frontend's badge shows "⎇ <checkout>, not <written>" from the fields,
// never from the wording (ui-shell d58fde76). Nothing else of the report is filled (fields is {}): the
// configuration did not load, and doctor reads none of it half-loaded. Every verb still refuses, with code
// binding.branch-mismatch.

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// doctorRefused is the refusal doctor reports: reason a short phrase, code the refusal code the verbs
// give for it, written the branch the configuration names, checkout the one checked out ("" on a
// detached HEAD).
type doctorRefused struct {
	Reason   string `json:"reason"`
	Code     string `json:"code"`
	Written  string `json:"written"`
	Checkout string `json:"checkout"`
	// text is the refusal as the verbs word it, for the step and the text doctor.
	text string
}

// doctorRefusedOf is the refusal doctor reports for err, nil when err is any other load failure,
// which doctor still fails with.
func doctorRefusedOf(err error) *doctorRefused {
	r := cockpit.BranchRefusal(err, strings.TrimPrefix(err.Error(), "cockpit: "))
	if r == nil {
		return nil
	}
	return &doctorRefused{Reason: "branch mismatch", Code: r.Code, Written: r.Branch.Written,
		Checkout: r.Branch.Checkout, text: r.Reason}
}

// printDoctorRefused prints the refused report, as JSON or as one line, and ends as not ready.
func printDoctorRefused(asJSON bool, r *doctorRefused) error {
	if !asJSON {
		checkout := r.Checkout
		if checkout == "" {
			checkout = "no branch (detached HEAD)"
		}
		fmt.Printf("not ready, refused: %s is checked out, not %s (%s)\n", graphicOnly(checkout), graphicOnly(r.Written), graphicOnly(r.text))
		return errNotReady
	}
	// fields is an empty object: present, as a reader of the report expects it, and holding nothing,
	// since no configuration was loaded.
	rep := struct {
		doctorReport
		Fields struct{} `json:"fields"`
	}{doctorReport: doctorReport{Steps: []doctorStep{{Must: true, Text: r.text}}, Refused: r,
		// repo says only that the git backend refused: its branch and head are not read past a refusal; the
		// branches are in refused.
		Repo: cockpit.RepoState{Mode: "git", Problem: r.text}}}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		return err
	}
	return errNotReady
}
