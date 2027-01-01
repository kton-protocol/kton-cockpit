#!/usr/bin/env bash
# The recorded flow as a person gets it: install the recorder as a person, open a new login shell that has only
# what the install wrote, work as usual (R, NONMEM), and let the recorder find the steps. No declared files, no
# hand-set trace: see README.md for the rules. One row per step: PASS, FAIL (the first Then that did not hold and
# the lane that fixes it), BLOCKED (a step it needs failed) or SKIP (why).
#
#   acceptance/recorded-flow/run.sh                     git backend, variants A (built from the source tree) and B (the beta way)
#   VARIANTS=A acceptance/recorded-flow/run.sh          one variant
#   BACKEND=improve acceptance/recorded-flow/run.sh     the improve backend (variant B), server from the environment
#   SRC=<kton-cockpit tree> acceptance/recorded-flow/run.sh   install from another source tree than this one
#
# Needs go, git, python3, gcc (or cc), bash, curl and Rscript. Writes below .work/ here and results/.
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
SRC="$(cd "${SRC:-$HERE/../..}" && pwd)"
BACKEND="${BACKEND:-git}"
WORK="$HERE/.work/$BACKEND"
case $BACKEND in
  git) VARIANTS="${VARIANTS:-A B}"; RESULTS="$HERE/results/RESULTS.md" ;;
  improve) VARIANTS="${VARIANTS:-B}"; RESULTS="$HERE/results/RESULTS-improve.md" ;;
  *) echo "BACKEND is git or improve" >&2; exit 2 ;;
esac
rm -rf "$WORK"; mkdir -p "$WORK" "$HERE/results"
: > "$WORK/results.tsv"; : > "$WORK/outputs.md"; : > "$WORK/notes.md"

# ---------------------------------------------------------------- report (as the other harnesses)
ROW="" FAILED="" WHY="" OWNER="" CASEREF="" OUTFILE="" BLOCKED_BY=""
declare -A STATE # row -> PASS/FAIL/BLOCKED/SKIP
begin() { # begin <row> <case it maps to> <what> [needs row ...]
  ROW=$1 CASEREF=$2; local what=$3; shift 3
  FAILED="" WHY="" OWNER="" BLOCKED_BY=""
  for n in "$@"; do [ "${STATE[$n]:-}" = PASS ] || { BLOCKED_BY=$n; break; }; done
  printf '\n=== %s (%s): %s\n' "$ROW" "$BACKEND" "$what"
  [ -n "$BLOCKED_BY" ] && printf '   blocked: %s did not pass\n' "$BLOCKED_BY"
  return 0
}
# then_ <owner> <what> <command...>: one Then; the row fails at the first that does not hold
then_() {
  local owner=$1 what=$2; shift 2
  [ -n "$BLOCKED_BY" ] && return 0
  [ -n "$FAILED" ] && { printf '   - (not checked) %s\n' "$what"; return 0; }
  if ( "$@" ) >"$WORK/then.out" 2>&1; then printf '   + %s\n' "$what"
  else
    FAILED=1 WHY=$what OWNER=$owner
    printf '   x %s  [%s]\n' "$what" "$owner"; sed 's/^/     | /' "$WORK/then.out" | head -12
    { printf '\n### %s: %s\n\nowner: %s\n\n```\n' "$ROW" "$what" "$owner"; head -c 6000 "$WORK/then.out"; printf '\n```\n'; } >> "$WORK/outputs.md"
  fi
}
end_() {
  local v=PASS
  [ -n "$FAILED" ] && v=FAIL
  [ -n "$BLOCKED_BY" ] && { v=BLOCKED; WHY="needs $BLOCKED_BY"; OWNER=""; }
  STATE[$ROW]=$v
  printf '%s\037%s\037%s\037%s\037%s\n' "$ROW" "$v" "$WHY" "$OWNER" "$CASEREF" >> "$WORK/results.tsv"
}
skip() { STATE[$1]=SKIP; printf '\n=== %s (%s): SKIP %s\n' "$1" "$BACKEND" "$3"; printf '%s\037SKIP\037%s\037\037%s\n' "$1" "$3" "$2" >> "$WORK/results.tsv"; }
blocked() { [ -n "$BLOCKED_BY" ]; }

json() { python3 -I -c 'import json,sys; j=json.load(open(sys.argv[1])); sys.exit(0 if eval(sys.argv[2]) else 1)' "$1" "$2" || { echo "does not hold: $2"; head -c 3000 "$1"; return 1; }; }
present() { [ -e "$1" ] || { echo "$1 missing"; return 1; }; }
same() { cmp -s "$1" "$2" || { echo "$1 differs from $2"; return 1; }; }

# ---------------------------------------------------------------- tools the harness itself needs
for t in go git python3 bash curl; do command -v $t >/dev/null || { echo "needs $t" >&2; exit 2; }; done
HAVE_R=1; command -v Rscript >/dev/null || HAVE_R=""
HAVE_CC=1; command -v cc >/dev/null || command -v gcc >/dev/null || HAVE_CC=""

# ---------------------------------------------------------------- a person
# A person is a fresh HOME with what a new account gets (/etc/skel, else the stock ~/.profile that sources
# ~/.bashrc and puts ~/.local/bin on the PATH) and a git identity. person_sh runs a command in a NEW login shell of
# that person: env -i, so nothing of this harness's environment reaches it except the base PATH (plus the
# stand-in NONMEM on git, which is "NONMEM installed"), the Go caches (so variant A's go build needs no download),
# the improve sign-in for that person, and KTON_WATCH when the watcher cannot have its default port. Everything
# the recorder needs must come from what install wrote into the HOME.
BASEPATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
GOBIN_DIR=$(dirname "$(command -v go)")
case ":$BASEPATH:" in *":$GOBIN_DIR:"*) ;; *) BASEPATH="$BASEPATH:$GOBIN_DIR" ;; esac
RBIN_DIR=""; [ -n "$HAVE_R" ] && RBIN_DIR=$(dirname "$(command -v Rscript)")
[ -n "$RBIN_DIR" ] && case ":$BASEPATH:" in *":$RBIN_DIR:"*) ;; *) BASEPATH="$BASEPATH:$RBIN_DIR" ;; esac
[ "$BACKEND" = git ] && BASEPATH="$HERE/nonmem:$BASEPATH"
GOENV_PASS=(GOCACHE="$(go env GOCACHE)" GOMODCACHE="$(go env GOMODCACHE)" GOPRIVATE="$(go env GOPRIVATE)" GOTOOLCHAIN="$(go env GOTOOLCHAIN)" GOFLAGS="$(go env GOFLAGS)")
declare -A PHOME PEXTRA
new_person() { # new_person <id> <name>
  local h="$WORK/home-$1"; mkdir -p "$h"
  # the distribution's three shell files only: a CI image adds its own (GitHub's runner puts a .bash_profile, .cargo,
  # .nvm … into /etc/skel), and a ~/.bash_profile makes a login bash skip ~/.profile, so neither ~/.local/bin nor
  # ~/.bashrc would be read: not what a new account on the distribution gets
  if [ -f /etc/skel/.profile ]; then for f in .profile .bashrc .bash_logout; do [ -f "/etc/skel/$f" ] && cp "/etc/skel/$f" "$h/"; done
  else
    printf '%s\n' 'if [ -n "$BASH_VERSION" ] && [ -f "$HOME/.bashrc" ]; then . "$HOME/.bashrc"; fi' \
      'if [ -d "$HOME/bin" ]; then PATH="$HOME/bin:$PATH"; fi' 'if [ -d "$HOME/.local/bin" ]; then PATH="$HOME/.local/bin:$PATH"; fi' > "$h/.profile"
    : > "$h/.bashrc"
  fi
  touch "$h/.hushlogin" # no login banners (the sudo hint) in the outputs
  PHOME[$1]=$h; PEXTRA[$1]=""
  HOME="$h" git config --global user.name "$2"; HOME="$h" git config --global user.email "$2@example.invalid"
  HOME="$h" git config --global init.defaultBranch main
}
person_sh() { # person_sh <id> <dir> <command>: in a new login shell of that person
  local id=$1 d=$2 c=$3 extra=() errf
  errf=$(mktemp "$WORK/person-err.XXXXXX") # one per call: the watcher runs in a person's shell beside the others
  [ -n "${PEXTRA[$id]}" ] && read -r -a extra <<<"${PEXTRA[$id]}"
  env -i HOME="${PHOME[$id]}" USER="$id" LOGNAME="$id" SHELL=/bin/bash TERM=dumb LANG=C.UTF-8 PATH="$BASEPATH" \
    "${GOENV_PASS[@]}" ${WATCH_ENV:+"$WATCH_ENV"} "${extra[@]}" \
    bash -l -i -c "cd '$d' && { $c ; }" 2> "$errf"
  local rc=$?
  # bash -i without a terminal says so on stderr; the rest of stderr is the command's, kept whole and in order
  # (a process substitution here could still be writing when the caller reads the output: an empty failure)
  grep -v -e 'cannot set terminal process group' -e 'no job control in this shell' "$errf" >&2; rm -f "$errf"
  return $rc
}
# on_path <id>: a new login shell of the person finds a cockpit with the recorder verbs; when not, what that shell has
on_path() {
  person_sh "$1" / 'command -v cockpit && cockpit recorder help >/dev/null' > "$WORK/out" 2>&1 && return 0
  echo "exit $? from: command -v cockpit && cockpit recorder help"; cat "$WORK/out"
  echo "--- the new login shell of $1:"
  person_sh "$1" / 'echo "PATH=$PATH"; echo "shell flags: $-"; type cockpit 2>&1; ls -la ~/.local/bin 2>&1 | head -20
    for f in ~/.bash_profile ~/.bash_login ~/.profile ~/.bashrc; do [ -e "$f" ] && { echo "== $f (non-comment lines with PATH, local, kton, return, exit)"; grep -n -E "PATH|local|kton|return|exit" "$f" | grep -v "^[0-9]*:[[:space:]]*#" | head -20; }; done
    echo "== /etc/skel"; ls -A /etc/skel 2>&1' 2>&1
  return 1
}
# runs_as <id> <dir> <command>: holds when the command succeeds; its output stays in $WORK/out
runs_as() { person_sh "$1" "$2" "$3" > "$WORK/out" 2>&1 || { cat "$WORK/out"; return 1; }; }
# capture <id> <dir> <command> <file>: stdout into file, stderr into file.err; holds when the command succeeds
capture() { person_sh "$1" "$2" "$3" > "$4" 2> "$4.err" || { echo "exit $?"; cat "$4.err"; head -c 4000 "$4"; return 1; }; }
install_both() { # install_both <a> <b> <command> <log>
  person_sh "$1" / "$3" > "$4" 2>&1 || { tail -40 "$4"; return 1; }
  person_sh "$2" / "$3" >> "$4" 2>&1 || { tail -40 "$4"; return 1; }
}
has_words() { # has_words <file> <text...>: the file holds every text
  local f=$1 miss=""; shift
  for w in "$@"; do grep -qF -- "$w" "$f" || miss="$miss | $w"; done
  [ -z "$miss" ] || { echo "missing:$miss"; head -c 4000 "$f"; return 1; }
}
names_all() { # names_all <file> <text...>: the file names every text (a record id is matched by its hex)
  local f=$1 miss=""; shift
  [ $# -ge 1 ] || { echo "no records to look for"; return 1; }
  for w in "$@"; do grep -qF -- "${w#sha256:}" "$f" || miss="$miss | $w"; done
  [ -z "$miss" ] || { echo "not named:$miss"; head -c 4000 "$f"; return 1; }
}
watch_story() { # watch_story <project> <file> <out>: ktonwatch's /api/story of the file, with the recorded steps
  curl -fsS -G "http://127.0.0.1:$WATCH_PORT/api/story" --data-urlencode "project=$1" --data-urlencode "path=$1/$2" > "$3" || return 1
  python3 -I -c 'import json,sys; c=json.dumps(json.load(open(sys.argv[1])).get("steps",[])); sys.exit(0 if "qc.R" in c and "gof.R" in c else 1)' "$3" || { echo "the story lacks qc.R or gof.R:"; head -c 3000 "$3"; return 1; }
}
hashed_write() { # hashed_write <home> <project> <file>: a trace log has the file's write with the sha256 of its bytes now
  local logs=("$1"/.cache/kton-cockpit/trace/*.tsv "$2"/.kton/local/trace*.tsv) sum
  sum=$(sha256sum "$2/$3" | cut -d' ' -f1)
  local have=(); for l in "${logs[@]}"; do [ -f "$l" ] && have+=("$l"); done # a glob without a match stays a word
  [ ${#have[@]} -gt 0 ] && awk -F'\t' -v p="$2/$3" -v h="sha256=$sum" '$4=="closew" && $6==p && $NF==h {f=1} END {exit !f}' "${have[@]}" && return 0
  echo "no trace log has a closew of $3 with its sha256 ($sum). What the logs say of it:"
  grep -h -F "$2/$3" "${logs[@]}" 2>/dev/null | awk -F'\t' '{print $4, $5, $NF}' | head -5
  echo "trace log headers (hash= is what the shim hashes):"; head -qn1 "${logs[@]}" 2>/dev/null | sort | uniq -c | head -3
  echo "KTON_TRACE_HASH's list ($1/.cache/kton-cockpit/watched): $(cat "$1/.cache/kton-cockpit/watched" 2>&1 | head -3)"
  return 1
}
r_hook_saw() { # r_hook_saw <home> <project> <script>: one trace log has the R hook's ENV and TASK lines and its SOURCE of the script
  local logs=("$1"/.cache/kton-cockpit/trace/*.tsv "$2"/.kton/local/trace*.tsv) l
  for l in "${logs[@]}"; do
    [ -f "$l" ] || continue
    awk -F'\t' -v s="$2/$3" '$4=="ENV"{e=1} $4=="TASK"{t=1} $4=="SOURCE" && $6==s {o=1} END {exit !(e && t && o)}' "$l" && return 0
  done
  echo "no trace log has the R hook's ENV, TASK and SOURCE $2/$3 lines; R hook lines seen:"
  cat "${logs[@]}" 2>/dev/null | awk -F'\t' '$4=="ENV"||$4=="TASK"||$4=="SOURCE"{print $4, $6}' | head -8
  return 1
}
absent_files() { # absent_files <dir> <file...>
  local d=$1; shift
  for f in "$@"; do [ ! -e "$d/$f" ] || { echo "$f is already there"; return 1; }; done
}
watch_settled() { # watch_settled <project>: wait (at most 30 s) until ktonwatch lists a session of the project and all are closed
  local i
  for i in $(seq 1 60); do
    curl -fsS "http://127.0.0.1:$WATCH_PORT/api/sessions" 2>/dev/null | python3 -I -c 'import json,sys; s=[x for x in json.load(sys.stdin) if x.get("project","").startswith(sys.argv[1])]; sys.exit(0 if s and all(x.get("closed") for x in s) else 1)' "$1" && return 0
    sleep 0.5
  done
  echo "   (ktonwatch lists no closed session of $1 after 30 s)"
}
key_id() { # key_id <home>: the display key id of the person's signing key, as kton names a signer (plankton
  # core.KeyIDHex: the first 16 hex of sha256 of the Ed25519 public key), from the .pub their keygen wrote
  local f
  for f in "$1"/.kton-keys/*.pub; do case $f in *-claims.pub) continue ;; esac
    [ -f "$f" ] && python3 -I -c 'import hashlib,sys; print(hashlib.sha256(bytes.fromhex(open(sys.argv[1]).read().strip())).hexdigest()[:16])' "$f" && return 0
  done
  return 1
}
signed_by() { # signed_by <story.json> <key id> <other key id> <record...>: each record's step names the key id as its signer, not the other
  local f=$1 want=$2 other=$3; shift 3
  [ -n "$want" ] || { echo "no key id of the publisher (no .pub of its keygen)"; return 1; }
  [ $# -ge 1 ] || { echo "no records to look for"; return 1; }
  python3 -I - "$f" "$want" "$other" "$@" <<'PY2'
import json, sys
f, want, other, recs = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4:]
steps = {s.get("id"): s for s in json.load(open(f)).get("steps", [])}
bad = []
for r in recs:
    s = steps.get(r)
    if s is None: bad.append(f"{r}: not a step of the story")
    elif s.get("signer") != want: bad.append(f"{r}: signer {s.get('signer')!r}, not user-a's {want}" + (" (it is user-b's own key)" if s.get("signer") == other else ""))
if bad: print("\n".join(bad)); sys.exit(1)
PY2
}
owned_by() { # owned_by <story-a.json> <story-b.json> <notes> <label> <record...>: on improve, each record's step
  # belongs to user-a's account: user-a's own story names the owner as mine, user-b's names the same owner, not
  # mine, from the backend. The key that signed user-b's record is noted: the publisher's signature does not
  # come along with a rebuild (a gap of its own, named in the results, not a failure of this row).
  python3 -I - "$@" <<'PY4'
import json, sys
fa, fb, notes, label, recs = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5:]
sa = {s.get("id"): s for s in json.load(open(fa)).get("steps", [])}
sb = {s.get("id"): s for s in json.load(open(fb)).get("steps", [])}
bad, signers = [], set()
for r in recs:
    a, b = sa.get(r), sb.get(r)
    if a is None or b is None: bad.append(f"{r}: not a step of {'user-a' if a is None else 'user-b'}'s story"); continue
    oa, ob = a.get("owner") or {}, b.get("owner") or {}
    if not oa.get("mine"): bad.append(f"{r}: user-a's story does not name the step as user-a's: {oa}")
    elif ob.get("id") != oa.get("id") or ob.get("mine") or ob.get("from") != "backend":
        bad.append(f"{r}: user-b's story gives owner {ob}, not user-a's {oa.get('name')!r} (id {oa.get('id')}), not mine, from the backend")
    signers.add(str(b.get("signer")))
if bad: print("\n".join(bad)); sys.exit(1)
with open(notes, "a") as n:
    n.write(f"- {label}: each step is user-a's in improve (owner.name {oa.get('name')!r}, mine false for user-b), but user-b's records "
            f"are signed by {', '.join(sorted(signers))}: the publisher's signature does not come along with a rebuild (a gap of its own).\n")
PY4
}
# wf_reproduce <id> <dir> <variant>: the workflow reproduce of gof.png in improve, JSON lines into $V-wf.jsonl;
# exit 1 (some step differs) still holds here, the next Then judges the steps
wf_reproduce() {
  person_sh "$1" "$2" "cockpit improve reproduce --workflow gof.png --tree repro-flow-$3 --json" > "$WORK/$3-wf.jsonl" 2> "$WORK/$3-wf.err"
  local rc=$?
  [ "$rc" -le 1 ] || { echo "exit $rc"; cat "$WORK/$3-wf.err"; head -c 3000 "$WORK/$3-wf.jsonl"; return 1; }
}
same_files() { # same_files <dir a> <dir b> <file...>
  local a=$1 b=$2; shift 2
  for f in "$@"; do cmp -s "$a/$f" "$b/$f" || { echo "$f is not user-a's"; ls -la "$b"; return 1; }; done
}

# the watcher's address: the default port when it is free (CI), else a free one, told through KTON_WATCH
WATCH_PORT=8378; WATCH_ENV=""
if (exec 3<>/dev/tcp/127.0.0.1/8378) 2>/dev/null; then
  WATCH_PORT=$(python3 -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  WATCH_ENV="KTON_WATCH=http://127.0.0.1:$WATCH_PORT"
fi
WATCH_PIDS=()
cleanup() { for p in "${WATCH_PIDS[@]}"; do kill "$p" 2>/dev/null; done; }
trap cleanup EXIT

# ---------------------------------------------------------------- the beta download (variant B)
# What the person downloads: the cockpit binary built as the release builds it (buildgen, the recorder preset; for
# improve with the improve module, as kton-cockpit-improve's release/beta-build.sh does). Built once per run.
DOWNLOAD="$WORK/download"
build_download() {
  mkdir -p "$DOWNLOAD"
  local with=()
  [ "$BACKEND" = improve ] && with=(--with "improve=${IMPROVE_MODULE:-github.com/gitmick/kton-cockpit-improve/improvemod@main}")
  # the improve module is a private repository (README.md): Go must fetch it directly, with the git credentials of
  # whoever runs this
  local gp; gp=$(go env GOPRIVATE); [ "$BACKEND" = improve ] && case ",$gp," in *github.com/gitmick/*) ;; *) gp="${gp:+$gp,}github.com/gitmick/*" ;; esac
  ( cd "$SRC" && GOPRIVATE="$gp" GOWORK=off go run ./cmd/buildgen --preset recorder "${with[@]}" --from . -o "$DOWNLOAD/cockpit-linux-amd64" ) > "$DOWNLOAD/build.out" 2>&1
}

# ---------------------------------------------------------------- improve settings (variant improve)
improve_ready() {
  local v missing=""
  for v in IMPROVE_URL IMPROVE_PARENT IMPROVE_USER_A_TOKEN_FILE IMPROVE_CLI IMPROVE_TOOLS; do [ -n "${!v:-}" ] || missing="$missing $v"; done
  [ -z "$missing" ] || { echo "not set:$missing (README.md)"; return 1; }
  [ -r "$IMPROVE_USER_A_TOKEN_FILE" ] || { echo "IMPROVE_USER_A_TOKEN_FILE is not readable"; return 1; }
  [ -x "$IMPROVE_CLI" ] || { echo "IMPROVE_CLI is not an executable"; return 1; }
}
IROOT=""
improve_settings() {
  python3 -I -c 'import json,sys; print(json.dumps({"steps": "per-foton", "tree": "flow", "cli": sys.argv[1], "tools": json.loads(sys.argv[2])}))' "$IMPROVE_CLI" "$IMPROVE_TOOLS"
}
q() { printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")"; } # sh single quotes

# the person's words, one pair per step; check-in names a step by a file it wrote
D_QC="drops the rows without a concentration"; R_QC="NONMEM needs complete records"
D_RUN1="one-compartment base model"; R_RUN1="start from the simplest model the data supports"
D_GOF="goodness of fit of run1"; R_GOF="check run1 before building on it"
WORDS=("$D_QC" "$R_QC" "$D_GOF" "$R_GOF")
[ "$BACKEND" = git ] && WORDS+=("$D_RUN1" "$R_RUN1")
SCRATCH_RE='(^|/)(INTER|LINK\.LNK|PRSIZES\.f90|FSUBS[^/]*|FDATA|gfortran\.txt|nmprd4p\.mod|.*\.LNK)$'

# ---------------------------------------------------------------- the flow, for one variant
flow() {
  local V=$1 A="user-a-$1" B="user-b-$1" BEFORE_CHECKIN=""
  local PA="$WORK/$V/project-a" PB="$WORK/$V/project-b" ORIGIN="$WORK/$V/origin.git"
  mkdir -p "$WORK/$V"
  new_person "$A" user-a; new_person "$B" user-b
  if [ "$BACKEND" = improve ]; then
    PEXTRA[$A]="IMPROVE_TOKEN_FILE=$IMPROVE_USER_A_TOKEN_FILE"
    [ -n "${IMPROVE_USER_B_TOKEN_FILE:-}" ] && PEXTRA[$B]="IMPROVE_TOKEN_FILE=$IMPROVE_USER_B_TOKEN_FILE"
  fi
  local install_cmd
  case $V in
    # variant A tests this tree: the recorder preset (what install.sh chose for a HOME without a cockpit; install.sh
    # is removed, MH 18.12., #877) built from it, then cockpit recorder install, which builds the shim with cc.
    A) install_cmd="cd $(q "$SRC/recorder") && go build -o ~/.local/bin/cockpit ./presets/recorder/cockpit && ~/.local/bin/cockpit recorder install --profile" ;;
    B) install_cmd="mkdir -p ~/.local/bin && install -m 0755 $(q "$DOWNLOAD/cockpit-linux-amd64") ~/.local/bin/cockpit && ~/.local/bin/cockpit recorder install --profile" ;;
  esac

  # 1 install
  begin "$V.1 install" "T36 (doctor), BETA.md 1" "install the recorder as a person ($( [ "$V" = A ] && echo 'go build of presets/recorder/cockpit from the source tree + cockpit recorder install --profile' || echo 'the beta cockpit + cockpit recorder install --profile'))"
  if [ "$V" = B ]; then then_ "kton-cockpit (buildgen)" "the beta cockpit builds (buildgen, recorder preset$( [ "$BACKEND" = improve ] && echo ' + improve module'))" sh -c "test -x '$DOWNLOAD/cockpit-linux-amd64' || { cat '$DOWNLOAD/build.out'; exit 1; }"
    then_ "cockpit-runtime (PR #771)" "the beta cockpit has the verb: cockpit recorder install" sh -c "'$DOWNLOAD/cockpit-linux-amd64' recorder install --help 2>&1 | grep -q -- '-profile' || { '$DOWNLOAD/cockpit-linux-amd64' recorder install --help 2>&1 | head -5; exit 1; }"
  fi
  then_ cockpit-runtime "the install runs for user-a and user-b" install_both "$A" "$B" "$install_cmd" "$WORK/$V-install.out"
  then_ cockpit-runtime "a cockpit with the recorder verbs is on the person's PATH in a new login shell" on_path "$A"
  end_

  # 2 the shell
  begin "$V.2 shell" "BETA.md 1 (Recording)" "a new login shell records the programs it starts, from what install wrote alone" "$V.1 install"
  blocked || {
  then_ cockpit-runtime "install wrote the rc line that evaluates cockpit recorder env (PR #905)" runs_as "$A" / 'grep -lF "recorder env)\" # kton recorder (cockpit recorder install)" ~/.bashrc ~/.profile ~/.bash_profile ~/.zshrc 2>/dev/null | head -1 | grep -q . || { echo "no rc file of the person has the line install --profile writes; its kton lines:"; grep -n "kton" ~/.bashrc ~/.profile ~/.bash_profile ~/.zshrc 2>&1; exit 1; }'
  then_ cockpit-runtime "install wrote no share/kton/recorder.sh (PR #905)" runs_as "$A" / '[ ! -e ~/.local/share/kton/recorder.sh ] || { echo "~/.local/share/kton/recorder.sh is there:"; head -3 ~/.local/share/kton/recorder.sh; exit 1; }'
  then_ cockpit-runtime "in that shell the shim is preloaded (LD_PRELOAD names libktontrace) and KTON_TRACE_LOG is set" runs_as "$A" / 'case ":${LD_PRELOAD:-}:" in *libktontrace*) ;; *) echo "LD_PRELOAD=${LD_PRELOAD:-}"; exit 1 ;; esac; [ -n "${KTON_TRACE_LOG:-}" ] || { echo "KTON_TRACE_LOG is not set"; exit 1; }'
  }
  end_

  # 3 the watcher, started as the README and BETA.md say (the extension starts it the same way)
  begin "$V.3 ktonwatch" "README (Install and use)" "ktonwatch serve runs for user-a" "$V.1 install"
  blocked || {
    ( person_sh "$A" / "echo \$\$ > '$WORK/$V-watch.pid'; exec ktonwatch serve -listen 127.0.0.1:$WATCH_PORT" > "$WORK/$V-watch.log" 2>&1 ) &
    local i; for i in $(seq 1 40); do [ -s "$WORK/$V-watch.pid" ] && break; sleep 0.25; done
    [ -s "$WORK/$V-watch.pid" ] && WATCH_PIDS+=("$(cat "$WORK/$V-watch.pid")")
    for i in $(seq 1 40); do curl -fsS "http://127.0.0.1:$WATCH_PORT/api/sessions" >/dev/null 2>&1 && break; sleep 0.25; done
    then_ cockpit-runtime "ktonwatch answers at 127.0.0.1:$WATCH_PORT" sh -c "curl -fsS 'http://127.0.0.1:$WATCH_PORT/api/sessions' >/dev/null || { cat '$WORK/$V-watch.log' '$WORK'/person-err.* 2>/dev/null; exit 1; }"
  }
  end_

  # 4 the project
  if [ "$BACKEND" = git ]; then
    begin "$V.4 project" "T1" "a git project with an origin: cockpit init, keygen user-a, the person's files" "$V.1 install"
    blocked || {
    git init -q --bare -b main "$ORIGIN"
    then_ "kton-cockpit (core)" "clone, cockpit init, cockpit keygen user-a, commit, push" runs_as "$A" "$WORK/$V" \
      "git clone -q $(q "$ORIGIN") project-a && cd project-a && cockpit init && cockpit keygen user-a && cp -r $(q "$HERE/project")/. . && git add -A && git commit -qm 'the project' && git push -q -u origin main"
    }
    end_
  else
    begin "$V.4 project" "P1.1, BETA.md 3" "an improve project: cockpit improve setup in a new root below IMPROVE_PARENT" "$V.1 install"
    blocked || {
    then_ "kton-cockpit-improve" "cockpit improve setup --root $IROOT" runs_as "$A" "$WORK/$V" \
      "cockpit improve setup --server $(q "$IMPROVE_URL") --root $(q "$IROOT") --dir $(q "$PA") --improve $(q "$(improve_settings)") && cp -r $(q "$HERE/project")/. $(q "$PA")/"
    }
    end_
  fi

  # 5 record on
  begin "$V.5 record on" "T27, T36" "cockpit recorder record on; the project admits the person's words (describes, rationale)" "$V.4 project"
  blocked || {
  then_ cockpit-runtime "cockpit recorder record on" runs_as "$A" "$PA" "cockpit recorder record on"
  local tmplowner="cockpit-runtime (record on)"; [ "$BACKEND" = improve ] && tmplowner="kton-cockpit-improve (setup) / cockpit-runtime (record on)"
  then_ "$tmplowner" "claims.allowedTemplates admits describes and rationale, and both templates are in .kton/templates" json "$PA/.kton/cockpit.config.json" \
    "{'describes','rationale'} <= set(j.get('claims',{}).get('allowedTemplates',[])) and all(__import__('os').path.exists('$PA/.kton/templates/'+t+'.json') for t in ('describes','rationale'))"
  [ "$BACKEND" = git ] && then_ "kton-cockpit (core)" "commit and push what record on changed" runs_as "$A" "$PA" "git add -A .kton && { git diff --cached --quiet || git commit -qm 'record on'; } && git push -q"
  [ "$BACKEND" = git ] && BEFORE_CHECKIN=$(git -C "$PA" rev-parse HEAD 2>/dev/null)
  }
  end_

  # 6 doctor
  begin "$V.6 doctor" "T36" "doctor --json: L1 works, publish works" "$V.5 record on"
  blocked || {
  then_ cockpit-runtime "cockpit recorder doctor --json answers" capture "$A" "$PA" "cockpit recorder doctor --json" "$WORK/$V-doctor.json"
  then_ cockpit-runtime "the L1 row says works" json "$WORK/$V-doctor.json" "any(c.get('area')=='L1' and c.get('verdict')=='works' for c in j.get('checks',[]))"
  then_ cockpit-runtime "every publish row says works (and there is one)" json "$WORK/$V-doctor.json" "[c for c in j.get('checks',[]) if c.get('area')=='publish'] and all(c.get('verdict')=='works' for c in j['checks'] if c.get('area')=='publish')"
  }
  end_

  # 7 work as usual
  local nm="nmfe75 run1.mod run1.lst"; [ "$BACKEND" = improve ] && nm="cockpit improve nmfe75 run1.mod run1.lst"
  begin "$V.7 work" "P1, T20" "work as usual in that shell: Rscript qc.R; $nm; Rscript gof.R run1" "$V.5 record on"
  if [ -z "$HAVE_R" ]; then FAILED=1 WHY="Rscript is not installed (the gate needs R)" OWNER="(environment)"; fi
  blocked || {
  then_ "cockpit-runtime (shim)" "Rscript qc.R writes nm_data.csv" runs_as "$A" "$PA" "Rscript qc.R && test -s nm_data.csv"
  then_ "$( [ "$BACKEND" = improve ] && echo kton-cockpit-improve || echo 'cockpit-runtime (shim) / the stand-in nmfe75')" "$nm writes run1.lst" runs_as "$A" "$PA" "$nm && test -s run1.lst"
  then_ "cockpit-runtime (shim)" "Rscript gof.R run1 writes gof.png" runs_as "$A" "$PA" "Rscript gof.R run1 && test -s gof.png"
  watch_settled "$PA" # ktonwatch closes a session a few seconds after its processes exit
  }
  end_

  # 8 the R console
  begin "$V.8 R console" "P5 (L2)" "an R-console style source(\"eda.R\") is recorded through the R hook" "$V.7 work" "$V.2 shell"
  blocked || {
  then_ "cockpit-runtime (shim)" "Rscript -e 'source(\"eda.R\")' writes eda.csv" runs_as "$A" "$PA" "Rscript -e 'source(\"eda.R\")' && test -s eda.csv"
  then_ cockpit-runtime "the R hook wrote its own lines for it: ENV, TASK and SOURCE of eda.R (L2, not only the shim)" r_hook_saw "${PHOME[$A]}" "$PA" eda.R
  then_ cockpit-runtime "check-in eda.csv --json answers" capture "$A" "$PA" "cockpit recorder check-in eda.csv --json" "$WORK/$V-eda.json"
  then_ cockpit-runtime "the new step that writes eda.csv is the source of eda.R" json "$WORK/$V-eda.json" "[s for s in j.get('new',[]) if any(f.get('path')=='eda.csv' for f in s.get('outputs',[])) and 'eda.R' in s.get('command','')+json.dumps(s.get('inputs',[]))]"
  }
  end_

  # 9 the check-in preview
  local want_new="qc, run1, gof" ; [ "$BACKEND" = improve ] && want_new="only gof (cockpit improve nmfe75 checked in the qc step and its own run1 already)"
  begin "$V.9 preview" "T20, P5.0" "cockpit recorder check-in gof.png --json lists exactly $want_new as new steps, no NONMEM scratch files" "$V.7 work" "$V.2 shell"
  blocked || {
  then_ cockpit-runtime "the recording has gof.png's write with its hash (the folder is one the shim hashes after record on)" hashed_write "${PHOME[$A]}" "$PA" gof.png
  then_ cockpit-runtime "check-in gof.png --json answers" capture "$A" "$PA" "cockpit recorder check-in gof.png --json" "$WORK/$V-ci.json"
  if [ "$BACKEND" = git ]; then
    then_ cockpit-runtime "exactly three new steps: Rscript qc.R, nmfe75 run1.mod, Rscript gof.R" json "$WORK/$V-ci.json" \
      "len(j.get('new',[]))==3 and sorted([('qc.R' in s['command'])*1+('run1.mod' in s['command'])*2+('gof.R' in s['command'])*4 for s in j['new']])==[1,2,4]"
  else
    then_ "cockpit-runtime (#782: the shim's run is checked in)" "exactly one new step, Rscript gof.R; the qc.R step (nm_data.csv) and the nmfe75 run1 step (run1.lst) are listed as checked in" json "$WORK/$V-ci.json" \
      "len(j.get('new',[]))==1 and 'gof.R' in j['new'][0]['command'] and any(c.get('path')=='nm_data.csv' and 'qc.R' in c.get('command','') for c in j.get('checkedIn',[])) and any(c.get('path')=='run1.lst' and 'nmfe75' in c.get('command','') for c in j.get('checkedIn',[]))"
  fi
  then_ cockpit-runtime "no NONMEM scratch file (INTER, *.LNK, PRSIZES.f90, FDATA, gfortran.txt, nmprd4p.mod) is an output or input of a step" python3 -I -c '
import json, re, sys
j = json.load(open(sys.argv[1])); bad = []
for s in j.get("new", []):
    for f in s.get("outputs", []) + s.get("inputs", []):
        if re.search(sys.argv[2], f.get("path", "")): bad.append(f["path"])
print("scratch files in the steps:", bad) if bad else None
sys.exit(1 if bad else 0)' "$WORK/$V-ci.json" "$SCRATCH_RE"
  then_ cockpit-runtime "the chain is linked: gof.R's run1.lst and nm_data.csv come from the steps that wrote them" python3 -I -c '
import json, sys
j = json.load(open(sys.argv[1])); ids = {}
for s in j.get("new", []):
    for f in s.get("outputs", []): ids[f["path"]] = s["id"]
for c in j.get("checkedIn", []):  # a step checked in already is named by its record
    if c.get("path") and c.get("id"): ids.setdefault(c["path"], c["id"])
gof = [s for s in j.get("new", []) if "gof.R" in s["command"]]
if not gof: print("no gof step"); sys.exit(1)
ins = {f["path"]: f.get("from", "") for f in gof[0].get("inputs", [])}
bad = [p for p in ("run1.lst", "nm_data.csv") if not ins.get(p) or ins.get(p) != ids.get(p)]
if bad: print("inputs of gof.R not from the step that wrote them:", bad, ins, ids); sys.exit(1)' "$WORK/$V-ci.json"
  }
  end_

  # 10 check-in with words
  # on improve the qc step is checked in already (by cockpit improve nmfe75) without words: check-in gives them to it
  local words="--describe nm_data.csv=$(q "$D_QC") --rationale nm_data.csv=$(q "$R_QC") --describe gof.png=$(q "$D_GOF") --rationale gof.png=$(q "$R_GOF")"
  [ "$BACKEND" = git ] && words="$words --describe run1.lst=$(q "$D_RUN1") --rationale run1.lst=$(q "$R_RUN1")"
  begin "$V.10 check-in" "T20, T17" "check-in gof.png with --describe/--rationale; the story (CLI) shows the words" "$V.9 preview"
  blocked || {
  then_ "cockpit-runtime$( [ "$BACKEND" = improve ] && echo ' (runtime/checkin-words: words for a checked-in step)')" "check-in gof.png with the words of each step$( [ "$BACKEND" = improve ] && echo ', the checked-in qc step too')" runs_as "$A" "$PA" "cockpit recorder check-in gof.png $words"
  then_ cockpit-runtime "afterwards check-in gof.png --json answers" capture "$A" "$PA" "cockpit recorder check-in gof.png --json" "$WORK/$V-ci2.json"
  then_ cockpit-runtime "it has no new step and lists gof.png's step as checked in" json "$WORK/$V-ci2.json" "not j.get('new') and any(c.get('path')=='gof.png' for c in j.get('checkedIn',[]))"
  then_ cockpit-runtime "cockpit recorder story gof.png answers" capture "$A" "$PA" "cockpit recorder story gof.png" "$WORK/$V-story-a.txt"
  then_ cockpit-runtime "the story shows every description and rationale" has_words "$WORK/$V-story-a.txt" "${WORDS[@]}"
  [ "$BACKEND" = git ] && then_ "kton-cockpit (core)" "git push" runs_as "$A" "$PA" "git push -q origin HEAD"
  }
  end_
  local GOF="" FOTONS=""
  [ -f "$WORK/$V-ci2.json" ] && GOF=$(python3 -I -c 'import json,sys; j=json.load(open(sys.argv[1])); print(next((c["id"] for c in j.get("checkedIn",[]) if c.get("path")=="gof.png"),""))' "$WORK/$V-ci2.json" 2>/dev/null)
  [ -f "$WORK/$V-ci2.json" ] && FOTONS=$(python3 -I -c 'import json,sys; j=json.load(open(sys.argv[1])); print(" ".join(sorted({c["id"] for c in j.get("checkedIn",[]) if c.get("id")})))' "$WORK/$V-ci2.json" 2>/dev/null)
  echo "   gof.png's step: ${GOF:-?}; checked in: ${FOTONS:-?}"

  # 11 what the extension reads
  begin "$V.11 ktonwatch story" "extension (REPORT F7)" "ktonwatch /api/story of gof.png shows the steps as checked in" "$V.10 check-in" "$V.3 ktonwatch"
  blocked || {
  then_ cockpit-runtime "GET /api/story?project=…&path=…/gof.png answers with the recorded steps" watch_story "$PA" gof.png "$WORK/$V-wstory.json"
  then_ cockpit-runtime "it names each checked-in step's record, so the extension does not offer them again" names_all "$WORK/$V-wstory.json" $FOTONS
  }
  end_

  # 12 the second person
  if [ "$BACKEND" = improve ] && [ -z "${IMPROVE_USER_B_TOKEN_FILE:-}" ]; then
    skip "$V.12 checkout" "T5" "no second improve account: IMPROVE_USER_B_TOKEN_FILE is not set"
  else
  begin "$V.12 checkout" "T5, P2.1" "user-b (own key) checks out gof.png's step" "$V.10 check-in"
  blocked || {
  if [ "$BACKEND" = git ]; then
    # user-b's branch starts at the commit before user-a's check-in (row 5's), so gof.png, run1.lst and
    # nm_data.csv can only come from the checkout, not from the clone (a git publish commits its outputs)
    then_ "kton-cockpit (core)" "user-b: clone, own branch at the commit before user-a's check-in, cockpit keygen user-b, push" runs_as "$B" "$WORK/$V" \
      "test -n '$BEFORE_CHECKIN' && git clone -q $(q "$ORIGIN") project-b && cd project-b && git checkout -q -b user-b '$BEFORE_CHECKIN' && cockpit keygen user-b && git add .kton && git commit -qm 'keys of user-b' && git push -q -u origin user-b"
    # the person's verb for reading a colleague's work: a federation source naming user-a's branch (README.md)
    then_ "kton-cockpit (core)" "user-b: cockpit federation add user-a <origin> --branch main, committed with the keys" runs_as "$B" "$PB" \
      "cockpit federation add user-a $(q "$ORIGIN") --branch main && git add .kton && git commit -qm 'read user-a' && git push -q"
  else
    then_ "kton-cockpit-improve" "user-b: cockpit improve setup on the same root, rebuild --no-files" runs_as "$B" "$WORK/$V" \
      "cockpit improve setup --server $(q "$IMPROVE_URL") --root $(q "$IROOT") --dir $(q "$PB") --improve $(q "$(improve_settings)") && cd $(q "$PB") && cockpit improve rebuild --no-files"
  fi
  then_ "(harness)" "before the checkout user-b's folder holds none of gof.png, run1.lst, nm_data.csv" absent_files "$PB" gof.png run1.lst nm_data.csv
  then_ cockpit-runtime "cockpit recorder checkout <gof.png's step>" runs_as "$B" "$PB" "test -n '$GOF' && cockpit recorder checkout '$GOF'"
  then_ cockpit-runtime "gof.png, run1.lst and nm_data.csv are user-a's bytes" same_files "$PA" "$PB" gof.png run1.lst nm_data.csv
  }
  end_
  begin "$V.13 story (user-b)" "T17" "user-b's story names the publisher's records and words" "$V.12 checkout"
  blocked || {
  then_ cockpit-runtime "cockpit recorder story gof.png --json answers" capture "$B" "$PB" "cockpit recorder story gof.png --json" "$WORK/$V-story-b.json"
  then_ cockpit-runtime "it names every record user-a checked in (gof and its upstream steps)" names_all "$WORK/$V-story-b.json" $FOTONS
  if [ "$BACKEND" = improve ]; then
  # On improve user-b's records are rebuilt from the steps and signed with user-b's key; whose work it is comes
  # from the step's owner (recordermod.StepOwner, kton-cockpit#1105 with kton-cockpit-improve#55).
  then_ cockpit-runtime "  (user-a's story as JSON, for the owner)" capture "$A" "$PA" "cockpit recorder story gof.png --json" "$WORK/$V-story-a.json"
  then_ kton-cockpit-improve "each of those steps is user-a's in improve: owner user-a, not mine, from the backend (the signer is noted)" \
    owned_by "$WORK/$V-story-a.json" "$WORK/$V-story-b.json" "$WORK/notes.md" "$V.13" $FOTONS
  else
  then_ cockpit-runtime "each of those steps is signed by user-a's key (the id of the .pub user-a's keygen wrote), not user-b's" \
    signed_by "$WORK/$V-story-b.json" "$(key_id "${PHOME[$A]}")" "$(key_id "${PHOME[$B]}")" $FOTONS
  fi
  then_ cockpit-runtime "and every description and rationale" has_words "$WORK/$V-story-b.json" "${WORDS[@]}"
  }
  end_
  if [ "$BACKEND" = improve ]; then
  # On improve the chain is rerun in improve, where its tools are (NONMEM on the run server): a workflow reproduce
  # into a tree of its own. A step whose output differs stays visible: it is noted in the results, never passed
  # silently (cockpit-runtime 01.01.).
  begin "$V.14 reproduce" "P1.8, T37" "user-b: cockpit improve reproduce --workflow gof.png: qc and run1 reproduce in improve; a differing step is noted" "$V.12 checkout"
  blocked || {
  then_ kton-cockpit-improve "cockpit improve reproduce --workflow gof.png --json runs (exit 0 all reproduce, 1 some differ)" wf_reproduce "$B" "$PB" "$V"
  then_ kton-cockpit-improve "  (qc.R and run1 reproduce, nothing failed, gof.R reproduces or differs; a difference is noted)" python3 -I - "$WORK/$V-wf.jsonl" "$WORK/notes.md" "$V.14" <<'PY3'
import json, sys
last = {}
for line in open(sys.argv[1]):
    try: ev = json.loads(line)
    except ValueError: continue
    if ev.get("event") == "step": last[ev.get("call", "")] = ev
def state(call): return last.get(call, {}).get("state", "missing")
bad = [f"{c}: {state(c)}" for c in ("Rscript qc.R", "nmfe75 run1.mod run1.lst") if state(c) != "reproduces"]
bad += [f"{c}: {e.get('state')} {e.get('detail', '')}" for c, e in last.items() if e.get("state") not in ("reproduces", "differs")]
g = last.get("Rscript gof.R run1", {})
if g.get("state") not in ("reproduces", "differs"): bad.append(f"Rscript gof.R run1: {g.get('state', 'missing')}")
if bad: print("\n".join(bad)); sys.exit(1)
if g.get("state") == "differs":
    note = f"Rscript gof.R run1 differs when rerun in improve ({g.get('detail', '')})"
    print("   ~ " + note)
    open(sys.argv[2], "a").write(f"- {sys.argv[3]}: {note}\n")
PY3
  if [ -s "$WORK/notes.md" ]; then sed 's/^- /   ~ /' "$WORK/notes.md"; fi
  }
  end_
  else
  begin "$V.14 reproduce" "P1.8, T37" "user-b: cockpit recorder reproduce <gof.png's step> gives the same" "$V.12 checkout"
  blocked || {
  then_ cockpit-runtime "cockpit recorder reproduce <gof.png's step> --json answers" capture "$B" "$PB" "cockpit recorder reproduce '$GOF' --json" "$WORK/$V-repro.json"
  then_ cockpit-runtime "every step of the chain (at least 3) reproduces, same" json "$WORK/$V-repro.json" "len(j.get('steps',[]))>=3 and all(x.get('result')=='same' for x in j['steps'])"
  }
  end_
  fi
  fi

  # 15 the improve tree
  if [ "$BACKEND" = improve ]; then
    begin "$V.15 improve tree" "T33, P1.3 (#770 double publish)" "cockpit improve tree: qc, run1 and gof as steps, run1 once; tree --check: parents by the version rule, links, words" "$V.10 check-in"
    blocked || {
    then_ kton-cockpit-improve "cockpit improve tree answers" capture "$A" "$PA" "cockpit improve tree" "$WORK/$V-tree.txt"
    then_ "cockpit-runtime / kton-cockpit-improve (#770)" "run1 is one step, not published twice" sh -c "n=\$(grep -E '^ST-[0-9]+ +under ' '$WORK/$V-tree.txt' | grep -c 'run1.mod'); [ \"\$n\" = 1 ] || { echo \"run1 steps: \$n\"; cat '$WORK/$V-tree.txt'; exit 1; }"
    then_ kton-cockpit-improve "qc.R, run1 and gof.R are each a step of the tree" python3 -I -c '
import re, sys
cmds = [m.group(1) for m in (re.match(r"^ST-\d+\s+under\s+\S+\s+(.*)$", l.rstrip("\n")) for l in open(sys.argv[1])) if m]
miss = [c for c in ("Rscript qc.R", "nmfe75 run1.mod run1.lst", "Rscript gof.R run1") if c not in cmds]
if miss: print("no step:", miss); print(open(sys.argv[1]).read())
sys.exit(1 if miss else 0)' "$WORK/$V-tree.txt"
    # A step's parent shows versions, not data flow (MH 11.11., the improve module's parent rule): qc, run1 and gof
    # have no earlier versions here, so each is a root step, and the data flow is in the links. tree --check reads
    # every step from improve and reports a MISMATCH (parent not by that rule), a LINK problem (an input that another
    # step made is not a link to that step's output: run1's nm_data.csv to qc's, gof's run1.lst and nm_data.csv to
    # run1's and qc's) and DOCUMENTATION (the step does not carry the description and rationale said for it).
    then_ kton-cockpit-improve "cockpit improve tree --check answers" capture "$A" "$PA" "cockpit improve tree --check" "$WORK/$V-treecheck.txt"
    then_ kton-cockpit-improve "  parents by the version rule, inputs linked to the outputs that made them, the words on the steps (0 mismatch(es), no parent left unchecked)" sh -c "grep -qE '^[0-9]+ step\(s\), 0 mismatch\(es\)\$' '$WORK/$V-treecheck.txt' && ! grep -qE '^ +(LINK|DOCUMENTATION|DUPLICATE):' '$WORK/$V-treecheck.txt' || { cat '$WORK/$V-treecheck.txt'; exit 1; }"
    }
    end_
  fi
}

# ---------------------------------------------------------------- run
stop_watch() { # the watcher this run started for the variant, and only that one
  [ -s "$WORK/$1-watch.pid" ] || return 0
  local p; p=$(cat "$WORK/$1-watch.pid"); kill "$p" 2>/dev/null
  for _ in $(seq 1 20); do kill -0 "$p" 2>/dev/null || break; sleep 0.25; done
}
echo "recorded-flow: $BACKEND, variants $VARIANTS, source $SRC ($(cd "$SRC" && git rev-parse --short HEAD 2>/dev/null))"
[ -n "$WATCH_ENV" ] && echo "port 8378 is taken here: ktonwatch listens on $WATCH_PORT, the person's shell has $WATCH_ENV"
if [ "$BACKEND" = improve ] && ! why=$(improve_ready); then
  skip "B.*" "all" "no improve test server: $why"
else
  if [ "$BACKEND" = improve ]; then
    IROOT="${IMPROVE_PARENT%/}/recorded-flow-$(date -u +%Y%m%dT%H%M%SZ)"; echo "improve root: $IROOT"
  fi
  case " $VARIANTS " in *" B "*) echo "building the beta download ..."; build_download ;; esac
  for V in $VARIANTS; do flow "$V"; stop_watch "$V"; done
fi

# ---------------------------------------------------------------- results
{
  echo "# Recorded flow ($BACKEND): acceptance results"
  echo
  echo "Made by \`acceptance/recorded-flow/run.sh\`$( [ "$BACKEND" = improve ] && echo ' (BACKEND=improve)') from \`$(cd "$SRC" && git rev-parse --short HEAD 2>/dev/null)\`$( [ -n "$(cd "$HERE" && git status --porcelain -- . ':!results' 2>/dev/null)" ] && echo ' (with changes to acceptance/recorded-flow not committed there)') on $(date -u +%Y-%m-%d)$( [ -n "$IROOT" ] && echo ", improve root \`$IROOT\` (created by row B.4 when it runs)")."
  echo "Variant A installs with \`go build ./presets/recorder/cockpit\` from the source tree and \`cockpit recorder install --profile\`, variant B with the beta cockpit and \`cockpit recorder install --profile\`."
  echo "A row fails at the first Then that does not hold; **owner** is the lane that fixes it; BLOCKED rows need a row that"
  echo "did not pass. The rules are in README.md: nothing is declared and nothing of the recorder's environment is set by hand."
  echo
  echo "| step | result | first Then that did not hold | owner | case |"
  echo "|---|---|---|---|---|"
  while IFS=$'\037' read -r r v w o c; do echo "| $r | $v | $w | $o | $c |"; done < "$WORK/results.tsv"
  if [ -s "$WORK/notes.md" ]; then echo; echo "## Noted, not failed"; echo; cat "$WORK/notes.md"; fi
  if [ -s "$WORK/outputs.md" ]; then echo; echo "## What the failing Thens printed"; cat "$WORK/outputs.md"; fi
} > "$WORK/results.md"
# no machine's paths or server names in the results: the gate's folder, the source tree, the server and the token
# files are named by placeholders
python3 -I - "$WORK/results.md" "$RESULTS" "$HERE" "$SRC" "${IMPROVE_URL:-}" "${IMPROVE_USER_A_TOKEN_FILE:-}" "${IMPROVE_USER_B_TOKEN_FILE:-}" "${IMPROVE_CLI:-}" "${HOME:-}" "${IMPROVE_PARENT:-}" <<'PY'
import sys
src, dst, here, tree, url, ta, tb, cli, home, parent = sys.argv[1:11]
t = open(src, encoding="utf-8", errors="replace").read()
# the improve root lies below IMPROVE_PARENT: the server's folder names stay out of the results (kton-review)
for v, ph in ((parent.rstrip("/"), "<IMPROVE_PARENT>"), (url, "<IMPROVE_URL>"), (ta, "<IMPROVE_USER_A_TOKEN_FILE>"), (tb, "<IMPROVE_USER_B_TOKEN_FILE>"), (cli, "<IMPROVE_CLI>"),
              (here, "<gate>"), (tree, "<source tree>"), (home, "<home>")):
    if v and len(v) > 1:
        t = t.replace(v, ph)
open(dst, "w", encoding="utf-8").write(t)
PY
echo; cat "$RESULTS"
grep -q $'\037FAIL\037' "$WORK/results.tsv" && exit 1 || exit 0
