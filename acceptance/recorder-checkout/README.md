# Recorder check-out: acceptance cases T1-T36, command line first

The scenarios of the recorder's check-out (Check out, Switch version, Compare, Open read-only, Put back,
Restore lineage, the story fields) as executable cases. Every act is a `cockpit` verb; the recorder's verbs
are `cockpit recorder <command>`, a module of their own (ADR-011, section 5, built like `recorder/sessionmod`) in the
recorder preset build (`recorder/presets/recorder/cockpit`, ADR-033). VS Code only adds a view.

```
acceptance/recorder-checkout/run.sh            # git backend, all cases; no network
acceptance/recorder-checkout/run.sh T5 T7      # some cases
BACKEND=improve acceptance/recorder-checkout/run.sh   # improve backend: the server from the environment (below)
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
that has the recorder module.

T20-T36 are the cases for the later recorder proposals (check in a result, drafts from an assistant, select a
version, inputs changed, several steps in one act, record as a version of mine, leaving kton, record this folder,
notes, a story by content, the improve review hand-over, assistant steps, restore from a failure, base on, working
sets, doctor), one per row of the design's coverage table. They use the same world; user-a's cases work in a fresh
checkout of user-a's branch (`fresh_a`), and unpublished steps are recorded with the shim into the folder's trace
log (`traced`). T26 is git only (leaving kton), T30 improve only (its review).

## The improve variant (`improve.sh`)

The same scenarios over the improve steps store. user-a sets up a fresh root and publishes the pipeline with
`cockpit publish` (R scripts through `Rscript`, the fake `nmfe75`), so each step becomes an improve
step; user-b sets up the same root per case, rebuilds records only (`cockpit improve rebuild --no-files`) and
checks out with `cockpit recorder`, naming user-a's fotons (the improve backend's Resolver finds the
records rebuilt from them). Where git checks commits and branches, improve checks the steps' parents in the
tree (`cockpit improve tree`) and the manifest's improve step and tree. T19 is git only (improve decides who
reads a step); T11 runs real NONMEM: user-a's run1 goes through `cockpit improve nmfe75` (the run server's
`nmfe75` tool), user-b checks it out and reruns it changed through the shim. T37 reproduces a step whose output carries a timestamp (it differs; on improve the reproduce child step is the record, no claim is signed). T11 and T37 publish into user-a's root before T12, so later cases see those steps too; a full run checks they stay unaffected. T20-T36 follow the coverage table's improve column: check-in and drafts land as improve steps and texts, a second person's story reads them, base-on makes the improve parent for any call (C-base), doctor names the improve rows (D1). Results go to `results/RESULTS-improve.md` (`RESULTS-improve-T20-T36.md` holds the first run of T20-T36); **owner**
`kton-cockpit-improve` is the improve backend, with its request (C1-C6, M1-M3) in brackets.

Nothing about the server is in this repository; it comes from the environment:

| variable | what |
|---|---|
| `IMPROVE_URL` | the repository API root |
| `IMPROVE_PARENT` | an existing folder; each run creates a fresh root below it, which stays afterwards |
| `IMPROVE_USER_A_TOKEN_FILE`, `IMPROVE_USER_B_TOKEN_FILE` | improve-login token files of two people; each refreshes itself, so one process at a time |
| `IMPROVE_CLI` | the improve CLI (`imp.sh`) |
| `IMPROVE_TOOLS` | `repo.improve.tools` as JSON, mapping `Rscript` and `nmfe75` to run-server tools; a NONMEM tool with a `dataset` variable needs `"variables": {"dataset": "$DATA"}` on `nmfe75`. recorder-project's P1.8 reproduces the report's `sh` step in improve: map `sh` to the run server's bash tool too, e.g. `"sh": {"runserver": "default", "tool": "bash"}` |
| `IMPROVE_COCKPIT` | optional: a cockpit with the recorder and improve modules (`cockpit build --preset recorder --with improve=…`); without it the run builds one with buildgen from this tree |
| `IMPROVE_MODULE` | optional: the improve module that build takes (default `github.com/gitmick/kton-cockpit-improve/improvemod@main`; a private repository, fetched with your git credentials) |

Needs `Rscript` as well. Without these every case is a SKIP naming what is missing.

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
