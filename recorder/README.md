# recorder — watch, select, document

The recorder sits **beside** the cockpit. It watches work done outside it — an R session, a
Quarto document in Positron, a NONMEM run started from R — and records which command read and
wrote which files, with their content hashes. Nothing it sees enters kton by itself: a person
looks at the observations, selects what matters, documents it, and persists it with the
cockpit's verbs, by hand (`cockpit publish`, `cockpit say`). Registering by hand without the
recorder works exactly as before.

```
 Watch                               Show                           Select & Document
 ─────                               ────                           ─────────────────
 libktontrace.so (LD_PRELOAD)  ─┐                                   "Dokumentieren" in the viewer
 ktonrec (TASK/SOURCE/ENV/VARS) ├─▶ trace/*.tsv ─▶ ktonwatch serve ─▶ proposes `cockpit publish '<json>'`
 Positron extension (origin)   ─┘   positron-exec.jsonl   :8378       you edit, then run it yourself
```

Recording is Linux only (the shim is `LD_PRELOAD`); the Go packages and the cockpit verbs build and run on
Windows and macOS too. Designed from the spikes in the recorder plan (S1–S8): R readers incl. `fread`,
`vroom`, `arrow`, `haven`, `qs2`; `mclapply`, PSOCK, `future`, `callr`; `system()`/`processx`;
NONMEM 7.5 via `nmfe75`, bbi, PsN and pharmpy; Positron's Ark kernel over WSL.

## Parts

| Path | What it is |
|---|---|
| `shim/ktontrace.c` | The `LD_PRELOAD` shim. One log line per event: `open` (with `new`/`trunc`, SHA-256 of what was read; `inherited=1` for the file a program got as its stdin; nothing below `/proc`), `closew` (SHA-256 after writing), `inherit` (a write fd a program got from its shell), `rename`, `unlink`, `openfail`, `connect` (loopback/unix/remote), `exec`, `spawn` (with the folder it was started in), `pipe` (which end of which pipe a process forked by a shell holds, so `a \| b` typed into a terminal is one step), `ends` (the same, said by the program a log begins with, for a shell that is not recorded; `fed=1`: what started the program, or the shell whose own stdin it got, holds the end that writes into it, as an editor or `docker run -i` does, or its handles cannot be read). Hashes files under `$KTON_TRACE_HASH` in-process, with a per-process cache and `$KTON_TRACE_HASH_MAX`. `%p` in `$KTON_TRACE_LOG` gives one log per started session. |
| `watch/` | Go package: turns a log into tasks (`Session`), attaches Positron origins (`AttachOrigins`, Quarto chunk by code), filters (`Filter`, noise rules from the spikes), lineage, drafts for `cockpit publish` (`MakeDraft`), the follow-a-directory service and its read-only HTTP API and viewer. |
| `ktonwatch/`, `cmd/ktonwatch/` | The watcher (package) and its program: `ktonwatch -log FILE` (one log, text report) and `ktonwatch serve` (all logs, viewer at `127.0.0.1:8378`); a released cockpit runs the same as `cockpit ktonwatch serve`. |
| `r/ktonrec/` | R package: writes `TASK` after each top-level command (status `err` when `geterrmessage()` changed — Ark reports `ok` even after errors), `SOURCE` for `source()`/`sys.source()`, `ENV` (R home, library paths, the working directory as the project), `VARS` (global variables a command created or changed: name, class, shape). |
| `r/kton-trace.R`, `r/Rprofile-kton.R` | Load `ktonrec` without installing it; the profile is what Positron's `R_PROFILE_USER` points to, and what `cockpit recorder r` starts R with. |
| `positron/` | Positron extension (kton-recorder), the recorder's UI: writes where each executed piece of code came from (`onDidExecuteCode`: file, lines; Quarto cells only name the file) into `positron-exec.jsonl`; recording on/off, the story editor, publish, reproduce; calls the recorder verbs when `version --json` lists them (`recorderverbs.js`). `go run ./cmd/packvsix` (in `recorder/`) builds the `.vsix` into `.build/`, byte-reproducibly; CI installs it in code-server 4.96.4; a release carries it. |
| `shimtest/` | Tests of the shim (build with gcc, run scenarios, check the log). |
| `cmd/packvsix/` | Packs `positron/` into `.build/kton-recorder-<v>.vsix` and prints its path; CI and the release run it. |
| `demo/` | `run_demo.sh` (Python stand-in session), `run_r_demo.sh` (real R). |

## Install and use

From a source checkout (Linux), two commands, run in `recorder/`: build the cockpit, then let it install the
recorder:

```sh
go build -o ~/.local/bin/cockpit ./presets/recorder/cockpit   # or ./presets/full/cockpit (below)
~/.local/bin/cockpit recorder install --profile               # builds the shim with cc from this cockpit's C source
cockpit recorder doctor                                       # in a new shell: L1 (the shim records) works
ktonwatch serve &                                             # follows ~/.cache/kton-cockpit/trace, viewer at http://127.0.0.1:8378/
```

`cockpit recorder install` writes into `~/.local` (`lib/kton`, `bin`, `share/kton`; `KTON_PREFIX` for another
prefix): the shim, the R and Python hooks, `share/kton/positron-settings.json` and `bin/ktonwatch`; `--profile`
adds one line to `~/.bashrc` (`~/.zshrc`; also to a `~/.bash_profile` that sources neither `~/.bashrc` nor
`~/.profile`), `[ -x '<cockpit>' ] && eval "$('<cockpit>' recorder env)" # kton recorder (cockpit recorder install)`
with the path the cockpit was started as (a link such as `~/.local/bin/cockpit` stays a link, so an upgrade that
repoints it keeps the line working; `bin/ktonwatch` links to the same path), so a new shell records. `cockpit recorder env` prints only `export`
lines (the shim in `LD_PRELOAD`, `KTON_TRACE_LOG`, `KTON_TRACE_HASH`, R's profile, `bin` on the `PATH`); evaluated
twice it changes nothing more, and a library already in `LD_PRELOAD` stays. `cockpit recorder exec -- <cmd> [args]`
starts one program with the same variables, no shell in between. Without `--profile` the rc files are left alone.
An install before this one wrote `share/kton/recorder.sh` and an rc line that sourced it: `install --profile`
replaces that line (only it; the file keeps its other lines and its mode) and removes `recorder.sh` once no shell
file names it; without `--profile` install says which file still has the old line.
Which preset (ADR-033, `presets/<preset>`): `recorder`, or `full` on a machine whose cockpit runs sessions, the
index, the listener or push, so they are kept. Everything comes from the same tree, so the shim and the cockpit
are of one commit. Not placed by it (yet): `kton-call` and its tool-name links
(`go build -o ~/.local/bin/kton-call ./cmd/kton-call`, then `mkdir -p ~/.local/share/kton/stubs && ln -s ~/.local/bin/kton-call ~/.local/share/kton/stubs/nmfe75`
and so on for each tool to cache, active only with `PATH=~/.local/share/kton/stubs:$PATH`), the Positron extension (`kton-recorder-<v>.vsix` of a release, below) and the kton-web
checkout the flow view draws with (`KTON_WEB=…` or `ktonwatch serve -web …`).

**Without a source checkout** (a released cockpit, Linux): `cockpit recorder install [--shim libktontrace-linux-<arch>.so]`
places the shim (the release asset given or lying beside the binary, when it is this cockpit's own, else built with `cc` from the C source the
cockpit carries; run it again after every update of the cockpit), the R and Python hooks and
`share/kton/positron-settings.json` (the variables below, with this machine's paths), and `bin/ktonwatch` as a
link to the cockpit, which started under that name runs `cockpit ktonwatch` (the watcher is a module of the cockpit,
package `ktonwatch/`; no script; a file there that is not an earlier install's is refused). It then runs
the doctor's L1 probe on the placed shim. `cockpit recorder doctor` proves L1 the same way on every run.
A person's recorded flow in a terminal, nothing set by hand:

```sh
cockpit recorder install && eval "$(cockpit recorder env)"     # the shell records the programs it starts
cockpit ktonwatch serve &                                      # optional for the CLI; the editor's live view needs it
cd <project> && cockpit init && cockpit keygen <me> && cockpit recorder record on
Rscript qc.R; nmfe75 run1.mod run1.lst; Rscript gof.R          # work as usual
cockpit recorder check-in gof.txt --json                       # the steps that made it, nothing written
cockpit recorder check-in gof.txt --describe 'qc.R=…' --rationale 'qc.R=…'   # one commit per step, with the words
cockpit recorder story gof.txt
```

**Ids on improve:** a folder set up from improve holds records rebuilt from the steps, each under an id of its own. The
recorder shows the id a step was published under and takes both. In `--json` such an object has the folder's own id as
`record`. That the two are the same step is improve's word; nothing here checked it.

**Data that must not be stored:** a file git ignores is recorded by its hash and never committed. For any other file a
step read, say so when you check in: `cockpit recorder check-in gof.txt --hash-only data/raw/x.csv` (once per file).
The record then says which bytes were read, not where they are, so whoever reruns the step needs the file from you. The
flag counts for this one check-in: **name the file again at every check-in with a new step that read it** (`--json` lists
them), or put it into `.gitignore`, which keeps it out always. A file the repository holds already, or one a step made, is refused. This works
where the project is kept in git. On improve the flag is refused: a step there takes in every file it read.


**R in a terminal:** `cockpit recorder r` in the project directory (`-- <args>` for R's own; `KTON_R=radian` for
radian). It starts R with the shim and R's profile and becomes R; a variable already set is kept. R hashes under
the folders `cockpit recorder record on` lists, like every recorded program. Without an installed shim it refuses
and says to run `cockpit recorder install`.

**Positron (Windows, R in WSL):** connect to the WSL distribution, then put into the remote
settings (`~/.positron-server/data/Machine/settings.json`, the "Remote [WSL: …]" tab):

```json
"positron.r.kernel.env": {
  "LD_PRELOAD": "/home/<you>/.local/lib/kton/libktontrace.so",
  "KTON_TRACE_LOG": "/home/<you>/.cache/kton-cockpit/trace/positron-%p.tsv",
  "KTON_TRACE_HASH": "@/home/<you>/.cache/kton-cockpit/watched",
  "R_PROFILE_USER": "/home/<you>/.local/share/kton/r/Rprofile-kton.R"
}
```

and install the extension (the recorder's UI: recording on/off, the story editor, publish, reproduce) into the
WSL server, `kton-recorder-<v>.vsix` from a release:
`~/.positron-server/bin/<commit>/bin/positron-server --install-extension ~/.local/share/kton/kton-recorder-<v>.vsix`.
With a cockpit that has the recorder verbs (the recorder and full presets; `cockpit version --json` lists
`recorder.reproduce` and `recorder.record`), recording a folder also runs `cockpit recorder record on` there,
and reproducing a published file runs `cockpit recorder reproduce`; with an older or the stock cockpit the
extension keeps its own ways.
A changed `kernel.env` applies after "Developer: Reload Window", not after a console restart.
Put the same three variables into `terminal.integrated.env.linux` for terminals.

**What is recorded and kept** (0.4.26): `KTON_TRACE_HASH=@<file>` makes the shim read its folders from
the file ktonwatch writes for the recorded folders. Choose them with the status bar item (kton → Record
this folder / Stop recording), the explorer's folder menu, or `cockpit recorder record on|off` in the project
(the same list, written directly, so it works without ktonwatch; a running ktonwatch reads it again); a change counts from the next R session or
terminal on, without a reload. A session that ran outside every recorded folder, and whose log names
none of them, is not stored, and its log is deleted when it ends. Without
a list, sessions of every folder are stored, but the shim hashes no file, and `cockpit recorder check-in`
finds no step that made a result as it is now: `record on` in the project is what a person in a terminal
needs. Under "Sessions" in each project, a session can be kept or
deleted. The Positron extension starts ktonwatch with `-prune-every 24h`, so it prunes daily what is older
than 14 days, except kept sessions, those with notes, and those published from (they are kept on publish).
`ktonwatch serve` started otherwise prunes only with `-prune-every`; `ktonwatch prune` runs it once.

**A Claude Code session:** no hook ships for it. Its Bash commands are recorded when Claude Code is
started from a terminal that has the three variables above (the program itself is then traced too).

## The story editor

A story can be corrected and completed before it is published (MH 20./21.11.):

- **Correct a recorded step** (*edit* on a line): the files it used and made, and what was done. The
  correction is kept beside the recording in ktonwatch (`/api/edits`), never in it; every reader of the
  step's draft (Publish, the plan preview, New run, the MCP tools) sees the corrected step.
- **Add a step by hand**: a step nobody recorded. Its files are hashed when picked; one that changes
  afterwards is not published until it is picked again. Published as `declared: hand` (kton-cockpit
  v0.5.11; kton's `nk:declared`), so kton tells it from a recorded one.
- **Reconstruct with…**: a script the person registers once (an absolute path; nothing found in a
  repository runs by itself) gets the repository's files as JSON on stdin and prints proposed steps
  (`{inputs, outputs, cmd, note}`). Each is checked in the editor before it is kept, and is then
  published as `declared: heuristic:<name>`. Example: `demo/heuristics/nonmem-runs`.
- **Built-in analysers** (L3, `watch/analyse*.go`) are offered in the same list, by name, and need no
  registration; a kept proposal is published as `declared: heuristic:<name>` like a script's.
  `recorder doctor` derives its L3 rows from them, so it says "works" only for these languages:
  - `nonmem`: a control stream (`.ctl`/`.mod`) with a `.lst` beside it that is not older is one run of
    nmfe in its folder. Inputs as the tool shim's `nonmem` collector reads them (`$DATA`, `$MSFI`,
    `$INCLUDE`); outputs the `.lst`, `.ext .phi .cov .cor .coi .grd .shk .shm .xml`, `$TABLE FILE=` and
    `$ESTIMATION MSFO=` files that are not older than the control stream; `; based_on:` names the parent run.
  - `r`: a recorded R script run (an `Rscript x.R` session, `source("x.R")` in a console, `Rscript` started
    from R or a shell) is `Rscript x.R`: the project files it read are inputs, those it wrote outputs; the
    scripts it sources are inputs and named in the note. Only what was recorded.
  - `quarto`: a recorded render of a `.qmd` or `.Rmd` (`quarto render`, `rmarkdown::render`,
    `quarto::quarto_render`) is one step with the document as its command, its reads and writes as
    inputs and outputs.
- **Interactive pharmpy** (`python/ktonpharmpy.py`): the Python recorder wraps `pharmpy.modeling` when
  it is imported. A model written in the console is followed back over the session to the file it was
  read from; the story shows the step as a child step of that file's step, and Publish signs
  `pmx/parent-step` about it.
- **R values**: after each command the R recorder hashes every variable it created or changed, and
  the story marks each *new*, *changed* or *unchanged*. Nothing is saved unless the person clicks
  *save* (`saveRDS` in the R console, recorded as a step). Which values are hashed: the R option
  `ktonrec.track = list(exclude = c("name"), pattern = "^tmp", class = c("function"), max_mb = 200)`,
  or `KTON_R_TRACK="exclude=a,b;pattern=^tmp;class=function;max_mb=50"` in `positron.r.kernel.env`.

## What is tested

The recorder is a Go module of its own (`recorder/go.mod`, refactor step 6). It requires kton-cockpit
through `cockpit/…` only and builds it from this checkout (`replace … => ../`), so `go test ./...` at the
repository root no longer covers it.

```sh
(cd recorder && go test ./...)   # shim (needs gcc), watcher, service, API, and a draft accepted by
                                 # `cockpit publish` at the command line in a real participant repo
sh recorder/demo/run_demo.sh
sh recorder/demo/run_r_demo.sh   # needs R
```

## Limits

- Linux only. A statically linked program (Go binaries such as bbi) is not entered; its `spawn`
  is logged and shown as "not recorded", what it reads and writes is not. bbi writes its own
  `bbi_config.json`, which is the place to take a declaration from.
- Only processes started under the shim. Attaching to a running process is not possible.
- Data that flows through objects rather than files is followed only between the commands of one R console, and by
  name: `VARS` says which variables a command left, and a later command whose code names one of them gets the files the
  earlier command read, in the editor's story and at check-in. An object reached by `get()` is missed, and a function's
  own variable of the same name can give one file too many. In a Python console it is not followed.
- `mmap` writes are not hashed at close.
- Quarto **Render** runs outside the kernel and is not recorded yet.
- Positron sends no lines for a Quarto cell; the chunk is found by matching the code, which fails
  for two identical chunks.
