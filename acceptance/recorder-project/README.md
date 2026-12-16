# Recorder whole-project acceptance, command line first

The single-act cases T1-T19 (`acceptance/recorder-checkout`) check one verb each. These check a whole project
worked through with cockpit verbs, start to finish, so drift across many steps shows: after every step the
invariants below are checked. Every act is a `cockpit` verb; the recorder's are `cockpit recorder <command>`.

```
acceptance/recorder-project/run.sh            # P1, P2, P6 on the git backend; no network
acceptance/recorder-project/run.sh P2 P6      # some projects
SEED=7 acceptance/recorder-project/run.sh     # another project of the same shape
```

`gen.sh <dir> [seed]` makes the project, the same for the same seed: delivered data in two revisions, a
derived NONMEM dataset, QC, EDA in R and in Python, run1-3, covariate runs run10/run11, an IIV run run20, a VPC,
a compare table, a Quarto report, and a static binary the shim cannot see. Small sh and Python scripts stand
in for R, PsN and Quarto; `run.sh` adds a fake `nmfe75` whose objective value is a function of the model's and
the data's bytes, so a rerun on the same inputs writes the same files. Synthetic people: user-a, user-b,
user-c, each on a branch of their own, reading user-a's branch through a federation source of kind git.

Each project step is one row of `results/RESULTS.md`: PASS, or FAIL with the first Then that did not hold, its
**owner** (as in `acceptance/recorder-checkout/README.md`: recorder, with the core API in brackets, or core),
and the single-act case it maps to.

## Invariants (`check.py`)

| | after every step |
|---|---|
| I-1 | `checkout --list` names each checked-out file once, with its version |
| I-2 | the story of the files a step names gives every input's version used and here, and the chain down to the delivered data has no gap: every input some step produced names the step whose version it read |
| I-3 | a file the check-out manifest names that is gone is said missing, never left out |
| I-4 | a refused verb leaves the tree byte-identical (a snapshot before it) |
| I-5 | `checkout --list` text and `--json` name the same files |
| I-6 | git and improve give the same `story --json` apart from backend fields (with the improve variant, not yet) |
| I-7 | `git status` clean after each verb (the recorder's own `.kton/local` aside), and no claim of the last commit unscoped |
| I-8 | a source that could not be read is said once, never counted |

## Projects

- **P1** one analyst, start to finish: derive, QC, EDA (R, Python), the runs, VPC, compare, report, the static
  binary declared by hand (L4); a fresh clone checks out the report and gets every step it rests on with the
  same bytes; then reproduces it bottom-up (`cockpit recorder reproduce`, MH 14.12., not built yet).
- **P2** two analysts: handover (user-b checks out user-a's run2 and reads its story by user-a's ids), parallel
  work (user-a revises the derivation and reruns run2, user-b publishes a variant), the clash refused with
  nothing changed, then kept; the list says where run2 is from now.
- **P6** break and repair: a check-out put back leaves the tree as before; restore brings back a deleted input
  as the step read it; a check-out interrupted half-way is undone, the tree byte-identical; taking over an
  unpublished change is refused (publish first); an untrusted signer stops the check-out.

P3 (data revision cascade), P4 (publish to main with review), P5 (capture fallbacks) and P7 (size) follow.

## The improve variant (`improve.sh`)

`BACKEND=improve ./run.sh [P1 ...]` works the same project through the improve steps store, with the
environment of `../recorder-checkout/README.md` (improve variant). Each person's folder is bound to one fresh
root (`cockpit-improve setup`), steps are published with `cockpit-improve publish` and checked out with
`cockpit-improve recorder`; where git checks branches and commits, improve checks the steps' parents
(`cockpit-improve tree`, `tree --check`). The project's `sh`, `python3`, `quarto` and `static_tool` steps are
labelled with the `Rscript` tool. P3, P4, P5 and P7 follow the project definitions (PROJECT-E2E): P3 and P4
start from the end of P1 (run them with it); P4 on improve is a review in improve (hand-over, refuse, approve);
P7 is P1 at x10 (10 datasets, 60 models) and writes its times to `results/P7-improve-times.txt`, no limit set. Deviations from the definitions: P4 starts from P1, so user-a hands over and user-b reviews (on git the roles swap); P7 has the environment's two accounts, not 3 users. The release of the reporting tree is a Then that fails until cockpit-improve has one. P6.5 is git
only (improve decides who reads a step). Results go to `results/RESULTS-improve.md`.
