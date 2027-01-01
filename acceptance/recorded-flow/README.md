# The recorded flow, as a person gets it (git and improve)

A gate for the one thing the recorder exists for: a person installs it, works as usual in R and NONMEM, and the
recorder finds the steps, checks them in with the person's words, and a colleague checks them out and reproduces
them. Every other acceptance harness here declares inputs and outputs by hand (`cockpit publish --in/--out`) or sets
the trace variables into the project by hand (`traced()` in `recorder-checkout/run.sh`), so none of them notices
when the path a person actually takes breaks. This one takes only that path.

```
acceptance/recorded-flow/run.sh                       git backend, variants A and B; no network but Go's module proxy
VARIANTS=B acceptance/recorded-flow/run.sh            one variant
BACKEND=improve acceptance/recorded-flow/run.sh       improve backend (variant B), the server from the environment
SRC=<a kton-cockpit tree> acceptance/recorded-flow/run.sh   install from another tree (e.g. main with an open PR merged)
```

Needs go, git, python3, bash, curl, gcc (or cc) and Rscript. Writes below `.work/` and into `results/`.

## The rules (hard)

- **Nothing is declared.** No `cockpit publish` with files, no `recorder link`, no draft written by the test.
- **Nothing of the recorder's environment is set by the test.** It never sets `KTON_TRACE_LOG`, `LD_PRELOAD`,
  `KTON_TRACE_HASH` or `R_PROFILE_USER`, and never edits `cockpit.config.json` or the allowed templates.
- **The environment is what a person gets.** Each person is a fresh HOME with the distribution's `.profile`, `.bashrc` and `.bash_logout` from `/etc/skel` (not the extras a CI image adds there: a `.bash_profile` would make a login shell skip `.profile`) and
  a git identity. The recorder is installed there as a person installs it:
  - **variant A**: from the source tree, as the README of `recorder/` says (`recorder/install.sh` is removed,
    MH 18.12., #877), the recorder preset built from this tree rather than the released one, then its install:

    ```sh
    cd recorder
    go build -o ~/.local/bin/cockpit ./presets/recorder/cockpit
    ~/.local/bin/cockpit recorder install --profile
    ```

    `--profile` adds the rc line; the install builds the shim with `cc`;
  - **variant B**, the beta way: the `cockpit` binary built as the release builds it (`buildgen --preset recorder`,
    for improve `--with improve=…/improvemod@…` as kton-cockpit-improve's `release/beta-build.sh`), put in
    `~/.local/bin`, then `cockpit recorder install --profile` (BETA.md section 1).
- Every command a person types runs in a **new login shell** (`env -i … bash -l -i`): it has the base PATH and only
  what that shell sources from the HOME, i.e. exactly what the install wrote. The harness passes nothing else in but
  the Go caches (so variant A's `go build` runs offline), the improve sign-in (below), the stand-in NONMEM's folder on git
  ("NONMEM is installed") and, where port 8378 is taken on the machine, `KTON_WATCH` naming the watcher's port.
- `ktonwatch serve` is started as the recorder's README says (the extension starts it the same way), and stopped
  at the end; the harness stops only the watchers it started.
- **No workaround for a failure.** A row that fails stays failed until the lane named in its owner column fixes it.

## The steps (one row each, per variant)

| row | what a person does | what must hold |
|---|---|---|
| 1 install | install as above, for user-a and user-b | a cockpit with the recorder verbs is on the PATH of a new login shell (B: the beta cockpit has `recorder install`) |
| 2 shell | open a new login shell | it sources what install wrote; the shim is preloaded and `KTON_TRACE_LOG` set |
| 3 ktonwatch | `ktonwatch serve` | it answers |
| 4 project | git: clone a bare origin, `cockpit init`, `cockpit keygen user-a`, push; improve: `cockpit improve setup` in a new root | it works |
| 5 record on | `cockpit recorder record on` | the project admits `describes` and `rationale` |
| 6 doctor | `cockpit recorder doctor --json` | L1 works, every publish row works |
| 7 work | `Rscript qc.R` (data/raw.csv → nm_data.csv), `nmfe75 run1.mod run1.lst` (improve: `cockpit improve nmfe75 …`), `Rscript gof.R run1` | each runs |
| 8 R console | `Rscript -e 'source("eda.R")'` | the R hook's own lines are in the trace (ENV, TASK, SOURCE of eda.R: L2, not the shim alone); `check-in eda.csv --json` proposes the step that writes eda.csv, from eda.R |
| 9 preview | `cockpit recorder check-in gof.png --json` | the recording has gof.png's write (closew) with the sha256 of its bytes; new steps are exactly qc, run1, gof (improve: only gof; `cockpit improve nmfe75` checked in the qc step and its own run1, and check-in lists both as checked in); no NONMEM scratch file (INTER, LINK.LNK, PRSIZES.f90, FDATA, gfortran.txt, nmprd4p.mod); gof's run1.lst and nm_data.csv name the very steps that wrote them |
| 10 check-in | `check-in gof.png --describe …=… --rationale …=…` per step (improve: also for the checked-in qc step, which has no words yet), push | nothing new is left; `recorder story gof.png` shows every word |
| 11 ktonwatch story | the extension's view: `/api/story` of gof.png | it names every checked-in record (so the extension does not offer "Check in" again) |
| 12 checkout | user-b: git clone, own branch at the commit before user-a's check-in (so the files can only come from the checkout), `cockpit keygen user-b`, `cockpit federation add user-a <origin> --branch main`; improve: second account, `improve setup` + `rebuild --no-files`; then `cockpit recorder checkout <gof.png's step>` | before: none of gof.png, run1.lst, nm_data.csv is there; after: they are user-a's bytes |
| 13 story (user-b) | `cockpit recorder story gof.png --json` | it names every record user-a checked in, and every word. On git each is signed by user-a's key id (the id of the .pub user-a's keygen wrote, not user-b's). On improve user-b's records are rebuilt from the steps, so each step's owner is user-a's account (the same owner.id as in user-a's story, mine false, from the backend); the signer is noted, since the publisher's signature does not come along with a rebuild |
| 14 reproduce | git: `cockpit recorder reproduce <gof.png's step> --json`; improve: `cockpit improve reproduce --workflow gof.png --json` (the chain rerun in improve, where NONMEM is) | git: every step of the chain, same; improve: qc and run1 reproduce, nothing fails, and a step whose output differs (gof.png) is listed under "Noted, not failed" in the results, never passed silently |
| 15 improve tree | improve only: `cockpit improve tree`, `cockpit improve tree --check` | run1 is one step (not published twice); qc, run1 and gof are steps; `--check` finds no mismatch: parents by the version rule (MH 11.11.: a parent is an earlier version, not the step that made an input, so here all three are root steps), each input another step made is a link to that step's output (run1's nm_data.csv to qc's; gof's run1.lst and nm_data.csv to run1's and qc's), and each step carries its description and rationale, read from the step in improve |

A row fails at the first Then that does not hold; `results/RESULTS.md` (git) and `results/RESULTS-improve.md` list
it with the **owner**, the lane that fixes it (cockpit-runtime: the recorder, its install, shim, ktonwatch and
extension; kton-cockpit-improve: the improve module; kton-cockpit: the core and buildgen), and the case of the other
harnesses it corresponds to. A row whose earlier row did not pass is **BLOCKED** (no owner of its own). Below the
table, the results keep what each failing Then printed. Machine paths, the server and token files are replaced by
placeholders there.

The fixture (`project/`) is synthetic: six subjects of made-up concentrations, a real NONMEM control stream (it runs
on improve's NONMEM tool), and small R scripts. On git, `nonmem/nmfe75` stands in for NONMEM (no licence in CI): it
reads the control stream and its `$DATA`, writes the listing and `.ext`, and leaves NONMEM's scratch files behind
like the real one, so row 9 sees whether check-in keeps them out.

### Why user-b adds a federation source (row 12, git)

user-b's branch starts at the commit before user-a's check-in, so user-a's records and outputs are not in user-b's
tree. A cockpit reads its own tree and the sources its configuration names (`federation.sources`); a new clone names
none. Reading a colleague's branch is a step every person takes once, with the person's own verb:
`cockpit federation add user-a <origin> --branch main`, committed with the keys. It is not an edit of the
configuration by hand and declares nothing about the steps: gof.png, run1.lst and nm_data.csv are still absent before
the checkout (a Then asserts it) and can only arrive through `recorder checkout` from that source.

## The improve variant

Only variant B (variant A's recorder preset has no improve module). Nothing about the server is in this repository; it comes from
the environment, as for `recorder-checkout/improve.sh`:

| variable | what |
|---|---|
| `IMPROVE_URL` | the repository API root |
| `IMPROVE_PARENT` | an existing folder; each run creates a new root `recorded-flow-<UTC time>` below it, which stays |
| `IMPROVE_USER_A_TOKEN_FILE`, `IMPROVE_USER_B_TOKEN_FILE` | improve-login token files of two people, given to each person's shell as `IMPROVE_TOKEN_FILE` (refreshed as it ages; not as `IMPROVE_ACCESS_TOKEN_FILE`, which the module reads as an access token kept fresh by the Positron extension); read in place, never copied, one run at a time. Without B's, rows 12-14 SKIP |
| `IMPROVE_CLI` | the improve CLI the server's version speaks |
| `IMPROVE_TOOLS` | `repo.improve.tools` as JSON: `Rscript` and `nmfe75` to run-server tools (`nmfe75` with `"variables": {"dataset": "$DATA"}`) |
| `IMPROVE_MODULE` | optional: the improve module to build in (default `github.com/gitmick/kton-cockpit-improve/improvemod@main`; private, fetched with your git credentials) |

Without them every improve row is a SKIP naming what is missing.

## CI

`.github/workflows/ci.yml` job `recorded-flow` runs the git backend, both variants, on changes to `recorder/`,
`extension/`, `cockpit/buildgen/`, `presets/`, this folder and the workflow (and on the schedule). It installs R
(`r-base-core`) and gcc from Ubuntu's archive.

**A failing row fails the job.** The job runs the gate, writes `results/RESULTS.md` (with what each failing Then
printed) into the job summary and the artifact `recorded-flow-results`, and exits with the gate
(`RECORDED_FLOW_REQUIRED: "yes"`, set once all rows passed on main). It is not a required check in branch protection:
a red run shows every lane the regression, but does not by itself block a merge. `"no"` makes the job advisory again:
it passes with a warning. The improve variant needs a server and two accounts and is run by hand (nightly and before a tag), not in CI.
