#!/bin/sh
# Builds the recorder, takes the released cockpit, and installs them under $PREFIX (default ~/.local):
#   $PREFIX/lib/kton/libktontrace.so   the shim (LD_PRELOAD)
#   $PREFIX/bin/ktonwatch              the watcher (ktonwatch serve)
#   $PREFIX/bin/cockpit                the cockpit (publish, say, ask, recorder …) the observations are documented with:
#                                      the recorder preset, or full over a fuller cockpit ($KTON_PRESET, below);
#                                      the released cockpit-<preset>-<os>-<arch> of the release tag ($KTON_VERSION,
#                                      else the newest v* tag in this checkout's history), checked against that
#                                      release's SHA256SUMS (fetch-release.sh; refused on a mismatch or a missing
#                                      line); KTON_BUILD=1 builds it from this tree instead (a dev checkout, CI)
#   $PREFIX/share/kton/r/              kton-trace.R, ktonrec/, Rprofile-kton.R
#   $PREFIX/share/kton/python/         ktonrec.py: command boundaries for the Python console;
#                                      ktonpharmpy.py: what a pharmpy session derived from what
#   ~/.ipython/profile_default/startup/50-kton.py   loads it in IPython kernels that run under
#                                      the shim; nothing else in the profile is touched
#   $PREFIX/share/kton/kton-recorder-*.vsix   the Positron extension
#   $PREFIX/bin/kton-call              the stand-in for a tool call (reuse by key, else the real tool)
#   $PREFIX/share/kton/stubs/          nmfe75, execute, vpc … → kton-call; active only with
#                                      PATH="$PREFIX/share/kton/stubs:$PATH"
#   $PREFIX/share/kton/recorder.sh     the variables that record a shell (LD_PRELOAD of the shim, KTON_TRACE_LOG,
#                                      KTON_TRACE_HASH …, $PREFIX/bin on the PATH), and one line in ~/.bashrc
#                                      (~/.zshrc for zsh; also in a ~/.bash_profile that reaches neither
#                                      ~/.bashrc nor ~/.profile) that sources it, so a new shell records;
#                                      KTON_PROFILE=no leaves the rc file alone
#   $PREFIX/share/kton/positron-settings.json   the same for Positron's R console and terminals, to paste
# These two, the rc line and 50-kton.py are written by the cockpit just installed (cockpit recorder install), the
# same as without a checkout. The shim, ktonwatch and kton-call are built from this tree (gcc, go).
# Files are replaced by rename, so a running R session keeps the shim it loaded.
set -e
ROOT=$(cd "$(dirname "$0")" && pwd)
PREFIX=${PREFIX:-$HOME/.local}
# what the cockpit at $1 is: none; its preset (recorder, full, lanes, minimal …) when it says one; recorder-build
# for an earlier install.sh build (recorder verbs, no preset word); other for anything else (a release, a build
# of its own): those are kept whole
cockpit_was() {
  [ -x "$1" ] || { echo none; return; }
  "$1" version --json 2>/dev/null | python3 -I -c 'import json, sys
try:
    v = json.load(sys.stdin)
except ValueError:
    print("other"); sys.exit()
p = v.get("preset") or ""
print(p if p else "recorder-build" if "recorder.record" in (v.get("features") or []) else "other")' || echo other
}
# the preset is decided first, so a refusal installs nothing (see the cockpit below)
was=$(cockpit_was "$PREFIX/bin/cockpit")
case "${KTON_PRESET:-}" in
  "") case "$was" in none|recorder) PRESET=recorder ;; *) PRESET=full ;; esac ;;
  full) PRESET=full ;;
  recorder) case "$was" in none|recorder|recorder-build) PRESET=recorder ;;
    *) echo "install.sh: $PREFIX/bin/cockpit is a fuller cockpit than the recorder preset ($was); KTON_PRESET=recorder would remove its modules. Leave KTON_PRESET unset (installs full) or remove that cockpit first." >&2; exit 2 ;; esac ;;
  *) echo "install.sh: KTON_PRESET is recorder or full, not $KTON_PRESET" >&2; exit 2 ;;
esac
echo "cockpit: the $PRESET preset (installed before: $was)"
# released or built: the release's binary is downloaded and checked here, before anything is installed, so a
# refused download leaves the machine as it was
case "${KTON_BUILD:-}" in
  1|yes) BUILD=1 ;;
  ""|0|no) BUILD="" ;;
  *) echo "install.sh: KTON_BUILD is 1 (build the cockpit from this tree) or unset, not $KTON_BUILD" >&2; exit 2 ;;
esac
mkdir -p "$ROOT/.build"
if [ -z "$BUILD" ]; then
  case "$(uname -s)" in Linux) os=linux ;; Darwin) os=darwin ;;
    *) echo "install.sh: no released cockpit for $(uname -s); KTON_BUILD=1 builds one" >&2; exit 2 ;; esac
  case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;;
    *) echo "install.sh: no released cockpit for $(uname -m); KTON_BUILD=1 builds one" >&2; exit 2 ;; esac
  TAG=${KTON_VERSION:-}
  if [ -z "$TAG" ]; then
    TAG=$(git -C "$ROOT" describe --tags --abbrev=0 --match 'v[0-9]*' HEAD 2>/dev/null) || TAG=""
    [ -n "$TAG" ] || { echo "install.sh: no release tag (v*) in this checkout's history: set KTON_VERSION=vX.Y.Z, or KTON_BUILD=1 to build the cockpit from this tree" >&2; exit 2; }
    git -C "$ROOT" describe --tags --exact-match --match "$TAG" HEAD >/dev/null 2>&1 ||
      echo "note: this checkout is past $TAG; the cockpit is $TAG's release (KTON_BUILD=1 builds this tree's)" >&2
  fi
  sh "$ROOT/fetch-release.sh" "$TAG" "cockpit-$PRESET-$os-$arch" "$ROOT/.build/cockpit"
  chmod +x "$ROOT/.build/cockpit"
fi
sh "$ROOT/build.sh"
python3 -I "$ROOT/positron/pack.py" >/dev/null
put() { mkdir -p "$(dirname "$2")"; cp "$1" "$2.new.$$" && mv -f "$2.new.$$" "$2"; }
put "$ROOT/.build/libktontrace.so" "$PREFIX/lib/kton/libktontrace.so"
put "$ROOT/.build/ktonwatch" "$PREFIX/bin/ktonwatch"; chmod +x "$PREFIX/bin/ktonwatch"
(cd "$ROOT" && CGO_ENABLED=0 go build -o "$ROOT/.build/kton-call" ./cmd/kton-call)
put "$ROOT/.build/kton-call" "$PREFIX/bin/kton-call"; chmod +x "$PREFIX/bin/kton-call"
mkdir -p "$PREFIX/share/kton/stubs"
for t in nmfe74 nmfe75 nmfe76 execute vpc bootstrap scm sse bbi; do ln -sfn "$PREFIX/bin/kton-call" "$PREFIX/share/kton/stubs/$t"; done
# the cockpit itself, so that "publish" from the observations has a verb to call, with the recorder verbs the
# extension finds (cockpit recorder …). Which preset (ADR-033, recorder/presets/<P>, generated from
# cockpit/buildgen/catalog.json): $KTON_PRESET (recorder or full), else the recorder preset on a machine with
# no cockpit or with a recorder-preset one, and the full preset over any other cockpit: a machine that runs
# sessions, the index, the listener or push keeps them (MH 15.12.: the recorder preset is for recorder-only
# users; it never replaces a fuller cockpit). $PRESET is decided at the top; the release's binary was downloaded
# there, built here only with KTON_BUILD=1.
[ -z "$BUILD" ] || (cd "$ROOT" && go build -o "$ROOT/.build/cockpit" "./presets/$PRESET/cockpit")
put "$ROOT/.build/cockpit" "$PREFIX/bin/cockpit"; chmod +x "$PREFIX/bin/cockpit"
mkdir -p "$PREFIX/share/kton/r"
rm -rf "$PREFIX/share/kton/r.new.$$" && cp -r "$ROOT/r" "$PREFIX/share/kton/r.new.$$"
rm -rf "$PREFIX/share/kton/r" && mv "$PREFIX/share/kton/r.new.$$" "$PREFIX/share/kton/r"
# kton-R is the R interpreter path Positron starts; a checkout on ext4 keeps git's mode, set it here
chmod 755 "$PREFIX/share/kton/r/kton-R"
mkdir -p "$PREFIX/share/kton/python"
put "$ROOT/python/ktonrec.py" "$PREFIX/share/kton/python/ktonrec.py"
put "$ROOT/python/ktonpharmpy.py" "$PREFIX/share/kton/python/ktonpharmpy.py"
# ~/.ipython/profile_default/startup/50-kton.py: written by cockpit recorder install, at the end
# only the recorder's extension: the workgroup window is retired (MH 15.12.), not installed any more
for v in "$ROOT"/.build/kton-recorder-*.vsix; do put "$v" "$PREFIX/share/kton/$(basename "$v")"; done
# the flow is kton-web's graph viewer: remember its checkout ($KTON_WEB, or next to kton-cockpit)
WEB=${KTON_WEB:-$(cd "$ROOT/../.." && pwd)/kton-web}
if [ -f "$WEB/viewers/graph/app.js" ]; then echo "$WEB" > "$PREFIX/share/kton/web"
else echo "note: no kton-web at $WEB; ktonwatch serve then needs -web" >&2; fi
# recording a shell: recorder.sh, positron-settings.json and the rc line, and IPython's 50-kton.py, written by the
# cockpit installed above (one source: recordermod/install.go). It finds the shim and hooks just placed unchanged and
# keeps the ktonwatch program, then proves L1 with the doctor's probe. The rc line unless KTON_PROFILE=no.
case "${KTON_PROFILE:-yes}" in
  no) "$PREFIX/bin/cockpit" recorder install --shim "$ROOT/.build/libktontrace.so" --prefix "$PREFIX" ;;
  *) "$PREFIX/bin/cockpit" recorder install --shim "$ROOT/.build/libktontrace.so" --prefix "$PREFIX" --profile ;;
esac
echo "installed to $PREFIX: lib/kton/libktontrace.so, bin/ktonwatch, bin/kton-call, share/kton/ (recorder.sh: a new shell records)"
