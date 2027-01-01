# Beta: the cockpit with the improve backend

One cockpit binary with the recorder and the improve backend, nothing else (`cockpit version --json` lists
`"modules": ["asif", "container", "git", "github", "host", "improve", "ktonwatch", "local", "mainline", "recorder", "vocab"]`
and the features `improve.backend`, `improve.login`, `improve.publish.parent`, `improve.reproduce`,
`improve.nmfe75` after the recorder preset's). It is a beta: work only in the test folder you were given.

**Before you use data that is confidential:** recording alone sends nothing. But on improve, a check-in stores every
recorded step behind the result that is not there yet: the script, every file of the folder it read, back to the raw
data, and every file it wrote. No file can be left out, also not with `.gitignore`. Starting `cockpit improve nmfe75`
does the same for every recorded step behind its dataset, before you check in, and stores the control stream, the
dataset and the results of the run. `cockpit recorder record off` does not stop this: steps recorded before it are still
checked in. A file read from outside the folder is not stored and not listed as an input. But its path is kept when it
stands in the command, and what a step made from it is stored like any other result.

If a file is in improve that should not be there, do not delete it: deleting only hides it, and the folder can stop
working for others. Tell the person running the beta which folder it is in.

## What you get from the person running the beta

1. **The build** for your platform, `cockpit-improve-<os>-<arch>[.exe]`, and its line of `SHA256SUMS`. On Linux
   (and WSL) also **the recorder's shim**, `libktontrace-linux-<arch>.so`, with its line of `SHA256SUMS`.
2. **The improve server's API root**, `<URL>` below (it ends in `/repository/api`).
3. **Your improve account** (you sign in with it in the browser).
4. **The test folder** in improve you may write in, `<FOLDER>` below. Make one subfolder of it per try.
5. **The run server's name** and its R tool, `<RUNSERVER>` and `<RTOOL>` below.
6. **The kton-recorder VSIX**, `kton-recorder-<version>.vsix`, for Positron or VS Code.

You also need, from your own machine: R (`Rscript` on the path), and the improve 4.4 command line from your
improve installation (`<IMP>` below, its `improve-cli.sh`), which pushes a step's run to the run server.

## 1 Install

```sh
sha256sum -c --ignore-missing SHA256SUMS        # must say: cockpit-improve-linux-amd64: OK
mkdir -p ~/.local/bin
install -m 0755 cockpit-improve-linux-amd64 ~/.local/bin/cockpit
export PATH="$HOME/.local/bin:$PATH"            # put it in your shell's profile too
cockpit version --json                          # modules and features as above
```

On macOS use `shasum -a 256 -c`; on Windows `certutil -hashfile <file> SHA256` and compare by eye. The
recorder extension runs `~/.local/bin/cockpit`, not the first `cockpit` on your PATH; if you put the binary
elsewhere, set the extension's setting `kton.recorder.cockpitPath` to it.

### Recording (Linux and WSL)

Recording what your programs read and write (layer L1) needs the shim; the R and Python hooks (L2) write into
the shim's log, so they need it too. One command puts all of it in place, from the binary alone:

```sh
cockpit recorder install --shim ./libktontrace-linux-amd64.so   # in the folder you downloaded to
```

It places the shim in `~/.local/lib/kton/`, the R and Python hooks in `~/.local/share/kton/` (and the IPython
startup file that loads the Python hook in a Positron Python console),
links `~/.local/bin/ktonwatch` to the cockpit (started under that name it runs `cockpit ktonwatch`: the watcher is part of the cockpit, and no script runs),
and then runs a small program under the shim. It prints one line per file (`placed`, `replaced`, `unchanged`, `kept`) and
ends with `L1 works: …` only when that program's read was recorded. Running it again changes nothing.

**After every update of the cockpit**, download the new shim as well and run the same command with it: replacing the
cockpit alone leaves the old shim and hooks in place (`cockpit recorder doctor` says so). The line for `libktontrace.so`
then says `placed`, or `unchanged` when this same shim was there already. Programs that are running keep the old shim:
open new terminals and restart the consoles.

Without `--shim` it takes `libktontrace-linux-<arch>.so` from beside the binary, else builds the shim with
the C compiler if there is one. To record:

- **Positron's R console and terminals:** paste `~/.local/share/kton/positron-settings.json` into Positron's
  settings (with R in WSL: the "Remote [WSL: …]" settings), then run "Developer: Reload Window".
- **A shell:** `eval "$(cockpit recorder env)"` records the programs that shell starts.
  `cockpit recorder install --profile` adds a line that does this to your `~/.bashrc` (or `~/.zshrc`), with the
  cockpit that ran install; it replaces such a line an earlier install wrote.
  Programs it joins by a pipe (`cut a | sort > b`) are one step. The shell itself is not recorded, since it started
  before: a file that its own commands write (`echo`, a `while read` loop) is seen only in a shell started after it:
  type `exec bash` in the terminal. Do not put that into `~/.bashrc`: the shell would start itself again and again.
- **One program:** `cockpit recorder exec -- <cmd>` starts it recorded.
- **R in a terminal:** `cockpit recorder r` in the project folder (`KTON_R=radian` for radian).

What is recorded is shown by the watcher, which the extension starts (or `ktonwatch serve`).

**macOS:** no recording. The shim is a Linux library, and System Integrity Protection strips the variable
that would load a library into system programs. Publish, check-out and the story of published steps work;
declare your steps by hand (`cockpit publish`, section 5). A Linux container or VM records.
**Windows:** no recording; inside WSL, use the Linux build and the steps above.

## 2 Sign in to improve

```sh
cockpit improve login --server <URL>     # prints an address and a code; confirm them in the browser
cockpit improve whoami --server <URL>    # says who is signed in and where the sign-in is kept
```

The sign-in is kept per server in your user's configuration and refreshed by the cockpit. `cockpit improve
logout --server <URL>` ends it.

## 3 Set up a working folder

```sh
cockpit improve setup --server <URL> --root <FOLDER>/<your subfolder> --dir ~/beta \
  --improve '{"steps": "per-foton", "tree": "beta", "cli": "<IMP>",
              "tools": {"Rscript": {"runserver": "<RUNSERVER>", "tool": "<RTOOL>"}}}'
cd ~/beta
```

It creates the subfolder in improve, makes your signing keys in `~/.kton-keys` (they never leave the machine)
and writes `.kton/` into `~/beta`. Every published step becomes a step of analysis tree `beta` in that folder,
because the line above says `"tree": "beta"`. Without it the tree is `kton`, unless `cockpit improve tree map`
names one for the output folder (the longest matching folder wins, and for several outputs the tree most of
them map to).

## 4 `cockpit recorder doctor`

```sh
cockpit recorder doctor          # in ~/beta; --json for the same as data
```

The first line is the answer: where you are and how your work can be recorded here. Then one row per thing it
looked at: **area** (place, install, L1 to L4, improve), **item**, **verdict** (works, ready, falls back,
missing, no) and the reason. A row that needs you has a **fix** line under it: that line is the one thing to do,
as written. Do every fix, then run doctor again. In a new folder that is the `publish` row's
`cockpit recorder record on` (publish then signs what a result is based on). The `improve` rows (server,
sign-in, command line, tools) come from the backend and must all say works before you publish.

**L1 says works only after a real probe:** doctor runs `cat` of a temp file under the installed shim and checks
that the read was recorded with the file's checksum (a few milliseconds). With nothing installed the rows say
so plainly: L1 and L2 `missing`, only L4 (declaring a step by hand) works, and the fix is
`cockpit recorder install`. `cockpit recorder doctor --probe` also runs R and Python under the shim: Rscript
with the recorder's R profile, which runs your own `~/.Rprofile` (so it can take a few seconds), and python3
with the IPython startup file. A Python row says `falls back` where `ipykernel` is missing: plain python
scripts are then recorded by L1, without command boundaries. Doctor changes none of your files: it writes a
temp file in `.kton` and a temp folder per probe, and removes them.

## 5 Publish a step

```sh
mkdir -p R out
printf 'x <- c(1, 2, 3)\nwriteLines(format(mean(x)), "out/mean.txt")\n' > R/mean.R
Rscript R/mean.R
cockpit publish '{"cmd": "Rscript R/mean.R", "inputs": ["R/mean.R"], "outputs": ["out/mean.txt"]}'
cockpit improve tree             # the step, under tree beta
```

`publish` answers with the step's `fotonId` (`sha256:…`); keep it. Publish runs nothing: it checks the step's
script and the outputs you already have in to improve, as a run of that step. Only `cockpit improve nmfe75`
runs on the run server (NONMEM in improve), and `cockpit improve reproduce <fotonId>` runs a published step
again, as a child step.

## 6 Check it out elsewhere

As if on a second machine (or as a colleague, with their own sign-in):

```sh
cockpit improve setup --server <URL> --root <FOLDER>/<your subfolder> --dir ~/beta-2 \
  --improve '<the same JSON as in step 3>'
cd ~/beta-2
cockpit improve rebuild --no-files       # the records of the steps improve holds
cockpit recorder checkout <fotonId>      # brings R/mean.R and out/mean.txt, checked against the record
cockpit recorder story out/mean.txt      # how the file came about
```

## 7 The recorder extension

`positron --install-extension kton-recorder-<version>.vsix` (or `code --install-extension …`), then reload the
window and open `~/beta`. After `cockpit improve setup` and `cockpit recorder record on`, choose
**"kton: Record this folder"** (the kton item in the status bar, or the folder's menu in the explorer): from the
next R session or terminal on, what runs in `~/beta` is recorded and kept. The extension starts the watcher
for its live view (`~/.local/bin/ktonwatch`, which `cockpit recorder install` wrote; it runs
`cockpit ktonwatch serve`). The story of a recorded result and checking it in need a recording, so the shim
(section 1, Recording); publishing a step you declare by hand and check-out do not.

## Reporting

With any problem send `cockpit version --json`, `cockpit recorder doctor --json` run in the folder, the command
and its whole output. Never send `~/.kton-keys` or your sign-in file.
