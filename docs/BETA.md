# Beta: the cockpit with the improve backend

One cockpit binary with the recorder and the improve backend, nothing else (`cockpit version --json` lists
`"modules": ["asif", "container", "git", "github", "host", "improve", "local", "mainline", "recorder", "vocab"]`
and the features `improve.backend`, `improve.login`, `improve.publish.parent`, `improve.reproduce`,
`improve.nmfe75` after the recorder preset's). It is a beta: work only in the test folder you were given.

## What you get from the person running the beta

1. **The build** for your platform, `cockpit-improve-<os>-<arch>[.exe]`, and its line of `SHA256SUMS`.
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
and writes `.kton/` into `~/beta`. Every published step becomes a step of analysis tree `beta` in that folder.

## 4 `cockpit recorder doctor`

```sh
cockpit recorder doctor          # in ~/beta; --json for the same as data
```

The first line is the answer: where you are and how your work can be recorded here. Then one row per thing it
looked at: **area** (place, install, L1 to L4, improve), **item**, **verdict** (works, ready, falls back,
missing, no) and the reason. A row that needs you has a **fix** line under it: that line is the one thing to do,
as written. "none needed for publish and check-out" means just that: the beta works without it. Do every
other fix, then run doctor again. In a new folder that is the `publish` row's `cockpit recorder record on`
(publish then signs what a result is based on). The `improve` rows (server, sign-in, command line, tools) come
from the backend and must all say works before you publish. Doctor itself changes nothing.

## 5 Publish a step

```sh
mkdir -p R out
printf 'x <- c(1, 2, 3)\nwriteLines(format(mean(x)), "out/mean.txt")\n' > R/mean.R
Rscript R/mean.R
cockpit publish '{"cmd": "Rscript R/mean.R", "inputs": ["R/mean.R"], "outputs": ["out/mean.txt"]}'
cockpit improve tree             # the step, under tree beta
```

`publish` answers with the step's `fotonId` (`sha256:…`); keep it. The step is run again on the run server and
checked in to improve with its script and result.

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
window and open `~/beta`. Its live view of recordings needs ktonwatch, which this build does not carry yet (the
doctor says so); publish, story and check-out do not.

## Reporting

With any problem send `cockpit version --json`, `cockpit recorder doctor --json` run in the folder, the command
and its whole output. Never send `~/.kton-keys` or your sign-in file.
