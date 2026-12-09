# Recorder check-out: acceptance cases T1-T18, command line first

The scenarios of the recorder's check-out (Check out, Switch version, Compare, Open read-only, Put back,
Restore lineage, the story fields) as executable cases. Every act is a `cockpit` verb; the recorder's verbs
are `cockpit recorder <command>`, a module of their own (ADR-011, section 5, built like `recorder/sessionmod`) in the
session build (`recorder/cmd/cockpit`). VS Code only adds a view.

```
acceptance/recorder-checkout/run.sh            # git backend, all cases; no network
acceptance/recorder-checkout/run.sh T5 T7      # some cases
BACKEND=improve acceptance/recorder-checkout/run.sh   # improve backend: needs IMPROVE_URL and imp
```

It builds the session build, makes a synthetic world below `.work/` (a bare origin, user-a and user-b each
on their own branch, small sh scripts standing in for R, a fake `nmfe75`, five rows of made-up data), lets
user-a publish QC, EDA, run1, run2 and EDA v2 with plain `cockpit publish`, and then plays each scenario.
Each user-b checkout reads user-a's branch through a federation source of kind git naming it, and trusts
user-a's keys once (`cockpit trust add user-a <checkout>`), as a person does for each team member; T19 leaves
that trust out, so the check-out must stop. A case
fails at the first Then that does not hold; `results/RESULTS.md` lists it with its **owner**:

- **recorder**: the recorder module (cockpit-runtime): its verbs, the git import (K1), the clash list (K2)
  and based-on (K3). In brackets, the core API it needs from kton-cockpit: K1a fetch a foton's files and
  verify their hashes, K1b an exported foton detail, K2a the working-tree status per path, K3 based-on
  signed into the new foton's corpus, like `; based_on:` (decided 09.12.; the "imported foton" claim is a
  template of the recorder's own vocabulary), K4 reading other branches' nekton (kton-cockpit #549);
- **core**: cockpit as it is; **shim**: the recorder's shim (`recorder/shim/ktontrace.c`, built with gcc; T16 checks its `openfail` record).

These are acceptance cases: they fail until what they name is built. A refusal counts only from a cockpit
that has the recorder module. T2 and T11 are improve-only; their improve cases are in kton-cockpit-improve
(`improve/checkout_test.go`). The improve variant here waits for an improve fixture from that lane.

## The check-out manifest (`.kton/local/checkouts.json`)

The recorder module writes it, one JSON object per line, one line per file it placed:

| field | meaning |
|---|---|
| `path` | the file's path in the project, from its root |
| `step` | the step it came from: a foton id (git) or an improve step id |
| `version` | which version of that step |
| `hash` | the file's sha256 as placed |
| `when` | when it was checked out (RFC 3339) |
| `tree` | the step's own tree (improve) or branch (git) |
| `call` | the step's call, as the parent rule compares it (the command line of the step) |

Checked by T5 and read by kton-cockpit-improve's tests. Fixtures stay synthetic: user-a, user-b, no names
or ids of people, customers or instances.
