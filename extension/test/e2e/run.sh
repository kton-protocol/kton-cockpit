#!/bin/sh
# e2e of the shell (the PR gate flows S1–S7, S9, S10, C1, C2 and W, the workbench views): seed a throwaway registry, start
# code-server with the packaged VSIX, drive it with Playwright, check the registry. Everything runs in
# containers (--rm), from images pinned by digest.
#
#   test/e2e/run.sh <work dir (absolute, scratch)> <cockpit binary> [<vocabulary folder>]
#   TRANSPORT=stdio …   the window talks to the cockpit over cockpit serve --stdio (default: the command line)
#   KTONPKG_HOST_REF=<ref>   a ktonpkg ref whose scope CLI knows host sources and host acts (default v0.11.0; an explicit
#                       empty value turns it off). The package qa.hostacts is built with that scope CLI only (the others keep
#                       theirs), the window's host.json is written, and flow W's steps 10 and 11 run; the cockpit under test
#                       must list host sources (otherwise they say so and pass without checks). Empty: qa.hostacts is not
#                       built, no host.json, and W.10 and W.11 are skipped.
#
# SECURITY: the code-server and sidecar containers get the host's docker socket (the cockpit starts
# its SPARQL engine through docker). Access to the socket is root on the host. Run this only on a
# dedicated, throwaway machine or runner, never on a shared one. The work dir and its test keys are
# discarded at the end (KEEP=1 keeps them for debugging).
#
# The work dir is mounted at the SAME path in every container: the engine's bind mounts are host paths.
set -eu
# Bounds (a test window must not take its host down): every container of the run gets --memory TEST_MEMORY, the
# window's also --cpus CS_CPUS; POLL_SECONDS is the window's poll (the steps' waits grow with it); INDEX_MEMORY is the
# index.memory a seed may give a registry it configures.
TEST_MEMORY="${TEST_MEMORY:-4g}"; CS_CPUS="${CS_CPUS:-2}"; POLL_SECONDS="${POLL_SECONDS:-30}"; INDEX_MEMORY="${INDEX_MEMORY:-4g}"
WORK="$1"; COCKPIT="$2"
# unset: the default ref; set but empty: off (${VAR-default} substitutes only an unset variable)
KTONPKG_HOST_REF="${KTONPKG_HOST_REF-v0.11.0}"
HERE=$(cd "$(dirname "$0")" && pwd)
VOCAB="${3:-$HERE/vocabulary}"
EXT=$(cd "$HERE/../.." && pwd)
OUTDIR="$HERE/out"
PORT=${PORT:-18099}
# Container names carry the run so two runs can share a machine (they also need different PORTs).
RUN_ID=$(basename "$WORK" | tr -c 'a-zA-Z0-9-' '-' | cut -c1-40)
UIDGID="$(id -u):$(id -g)"
DOCKER_GID=$(stat -c %g /var/run/docker.sock)
NODE_IMAGE=node:22@sha256:3218f0d1b9e4b63def322e9ae362d581fbeac1ef21b51fc502ef91386667ce92
CS_IMAGE=codercom/code-server:4.96.4@sha256:f93810f7f6636b3af3b1a750faf612349cddb89fbb6d28d69123a214fc75ee9e
PW_IMAGE=mcr.microsoft.com/playwright:v1.49.1-jammy@sha256:019b822658965bf5f6d509472802797554360f2940e677b2afb0f17748d0d0e3
# A static docker CLI from a pinned image, never the host's /usr/bin/docker.
DOCKER_CLI_IMAGE=docker:27-cli@sha256:851f91d241214e7c6db86513b270d58776379aacc5eb9c4a87e5b47115e3065c
VSIX="$EXT/out/kton-workbench.vsix"
[ -f "$VSIX" ] || { echo "no $VSIX: run npm run package first" >&2; exit 1; }

case "$WORK" in /*) ;; *) echo "the work dir must be absolute" >&2; exit 1;; esac
[ ! -e "$WORK" ] || { echo "$WORK exists; pass a fresh work dir" >&2; exit 1; }
mkdir -p "$WORK/tmp" "$WORK/cs/data/User" "$WORK/cs/ext" "$WORK/pw" "$WORK/bin" "$WORK/rpc" "$WORK/faults" "$OUTDIR"
find "$OUTDIR" -maxdepth 1 -type f \( -name '*.png' -o -name '*.json' \) -delete
# from here on the run cleans up after itself, also when the seed or a build fails
cleanup() {
  docker stop kton-wb-e2e-$RUN_ID >/dev/null 2>&1 || true
  docker stop kton-wb-e2e-sidecar-$RUN_ID >/dev/null 2>&1 || true
  # the cockpit's index containers for this run's registries (persistent index, mounts under the work dir)
  for c in $(docker ps -aq --filter name=kton-cockpit-index); do
    docker inspect "$c" --format '{{range .Mounts}}{{.Source}} {{end}}' 2>/dev/null | grep -q "$WORK/" && docker rm -f "$c" >/dev/null 2>&1 || true
  done
  # Discard the throwaway registry and its test keys unless KEEP=1.
  [ "${KEEP:-0}" = 1 ] || rm -r -f -- "$WORK"
}
trap cleanup EXIT

echo "== docker CLI from $DOCKER_CLI_IMAGE"
docker run --memory "$TEST_MEMORY" --rm --entrypoint cat "$DOCKER_CLI_IMAGE" /usr/local/bin/docker > "$WORK/bin/docker"
chmod +x "$WORK/bin/docker"
DOCKER_MOUNT="-v $WORK/bin/docker:/usr/local/bin/docker:ro"

# The cockpit runs its SPARQL engine through docker; pull the pinned image first, so the first asks on a cold
# runner do not wait for the pull (seed.sh pins the same digest in the repo's cockpit.config.json).
ENGINE_IMAGE=oxigraph/oxigraph@sha256:10677fb643f8c5a7bfb03dd8f7971c79a84b01e795c24201c8cfa12fd569f1c0
echo "== engine image"
# Only when it is not here: a pull asks the registry even then (CI loads it from its cache, .github/ci-images.txt).
docker image inspect "$ENGINE_IMAGE" >/dev/null 2>&1 || docker pull -q "$ENGINE_IMAGE" >/dev/null

# ktonpkg v0.9.11's scope CLI builds the test packages (entry scopes on review-view entries need v0.9.11 in the
# cockpit too), from a golang image pinned by digest.
GO_IMAGE=golang:1.25@sha256:699337d620559a59b4a2bb298ad59611e535d2ee755a34cf2d2a98f37578dc80
echo "== ktonpkg v0.9.11 scope CLI"
mkdir -p "$WORK/go"
docker run --memory "$TEST_MEMORY" --rm --network host -u "$UIDGID" -e HOME=/tmp -e GOPATH="$WORK/go" -e GOCACHE="$WORK/go/cache" -e CGO_ENABLED=0 -e GOTOOLCHAIN=local -e GOFLAGS=-modcacherw \
  -v "$WORK:$WORK" "$GO_IMAGE" \
  sh -c "GOBIN=$WORK/bin go install github.com/gitmick/ktonpkg/cmd/scope@v0.9.11"

# ktonpkg v0.9.13's scope CLI for flow W's packages: an act through another package's control (from: a pinned head)
echo "== ktonpkg v0.9.13 scope CLI"
mkdir -p "$WORK/go/bin-0913"
docker run --memory "$TEST_MEMORY" --rm --network host -u "$UIDGID" -e HOME=/tmp -e GOPATH="$WORK/go" -e GOCACHE="$WORK/go/cache" -e CGO_ENABLED=0 -e GOTOOLCHAIN=local -e GOFLAGS=-modcacherw \
  -v "$WORK:$WORK" "$GO_IMAGE" \
  sh -c "GOBIN=$WORK/go/bin-0913 go install github.com/gitmick/ktonpkg/cmd/scope@v0.9.13"
cp "$WORK/go/bin-0913/scope" "$WORK/bin/scope-0913"

# ktonpkg's scope CLI at KTONPKG_HOST_REF, only for qa.hostacts (host acts need it; ktonpkg v0.11.0 and later have them)
if [ -n "${KTONPKG_HOST_REF:-}" ]; then
  echo "== ktonpkg $KTONPKG_HOST_REF scope CLI (host acts)"
  mkdir -p "$WORK/go/bin-host"
  docker run --memory "$TEST_MEMORY" --rm --network host -u "$UIDGID" -e HOME=/tmp -e GOPATH="$WORK/go" -e GOCACHE="$WORK/go/cache" -e CGO_ENABLED=0 -e GOTOOLCHAIN=local -e GOFLAGS=-modcacherw \
    -v "$WORK:$WORK" "$GO_IMAGE" \
    sh -c "GOBIN=$WORK/go/bin-host go install github.com/gitmick/ktonpkg/cmd/scope@$KTONPKG_HOST_REF"
  cp "$WORK/go/bin-host/scope" "$WORK/bin/scope-host"
fi

echo "== seed"
# EXTRA_FLOWS (optional): a folder with more flows from outside this repository, run on top of these:
#   hooks.sh   sourced here, before the seed: it may take snapshots (snapshot <name> <git repository>, below) and set
#              EXTRA_SEED_ARGS (docker arguments of the seed container), EXTRA_CS_ARGS (of the sidecar and code-server)
#              and EXTRA_PW_ENV (of the Playwright container), e.g. read-only mounts and their env;
#   seed.sh    sourced at the end of seed.sh (mounted at /extra); it sets EXTRA_SEED_JSON (seed.json's "extra");
#   flows.mjs  its default export runs further steps with smoke.mjs's helpers, after the flows here.
# Every git repository a hook reads should be a SNAPSHOT taken once here: a local clone at the source's current HEAD
# under $WORK/snap, mounted read-only, so nothing moves under a run's steps.
SNAP="$WORK/snap"; mkdir -p "$SNAP"
snapshot() { # snapshot <name> <git repository>: prints the snapshot's path
  git -C "$2" rev-parse --verify -q HEAD >/dev/null || { echo "$2 is no git repository with a HEAD" >&2; exit 1; }
  # the clone keeps the source's own remote (the cockpit reads the registry's owner/repo from origin; never pushed to)
  git clone -q --local "$2" "$SNAP/$1" && git -C "$SNAP/$1" remote set-url origin "$(git -C "$2" remote get-url origin)" && echo "  snapshot $1: $2 at $(git -C "$SNAP/$1" rev-parse --short HEAD)" >&2
  echo "$SNAP/$1"
}
EXTRA_SEED_ARGS=""; EXTRA_CS_ARGS=""; EXTRA_PW_ENV=""; EXTRA_MOUNT=""
if [ -n "${EXTRA_FLOWS:-}" ]; then
  EXTRA_FLOWS=$(cd "$EXTRA_FLOWS" && pwd)
  EXTRA_MOUNT="-v $EXTRA_FLOWS:/extra:ro"
  # shellcheck disable=SC1091
  [ ! -f "$EXTRA_FLOWS/hooks.sh" ] || . "$EXTRA_FLOWS/hooks.sh"
fi
# The seed, the sidecar and code-server share one index daemon (HOME=$WORK/home: the cockpit's index directory and
# daemon.json), published on the host's loopback only. All three run on the host network: a cockpit on a bridge network
# cannot reach that address, takes the daemon for dead and starts it again (docker rm -f, then run), which killed every
# load the window's asks were waiting for (the index restarted every ~35 s while the sidecar asked; the seed's warm-up
# never reached the window's index). The seed gets the docker socket too, so its warm-up asks build that same index.
docker run --memory "$TEST_MEMORY" --rm --network host -u "$UIDGID" --group-add "$DOCKER_GID" -v /var/run/docker.sock:/var/run/docker.sock $DOCKER_MOUNT -v "$WORK:$WORK" -v "$HERE/seed.sh:/seed.sh:ro" $EXTRA_MOUNT $EXTRA_SEED_ARGS -e INDEX_MEMORY="$INDEX_MEMORY" \
  -v "$COCKPIT:/usr/local/bin/cockpit:ro" -v "$VOCAB:/vocab:ro" -v "$HERE/../../../packages:/neutral:ro" -v "$HERE:/e2e:ro" -v "$HERE/../../packages/workbench-architecture:/e2e-arch:ro" -e ARCH_QUERIES=/e2e-arch/queries \
  "$NODE_IMAGE" sh /seed.sh "$WORK" /vocab /neutral

# W step 10, host actions: the window's own config maps two of qa.hostacts' three acts to harmless command lines (argv,
# never a shell); the third (purge) is left out and must not be offered. It is local to the folder, as the identity file is.
if [ -n "${KTONPKG_HOST_REF:-}" ]; then
mkdir -p "$WORK/repo-w/.kton/local"
cat > "$WORK/repo-w/.kton/local/host.json" <<'HOSTJSON'
{
  "actions": {
    "qa.hostacts/stop": { "argv": ["/bin/echo", "stopped", "${name}"] },
    "qa.hostacts/attach": { "argv": ["/bin/echo", "attached", "${name}", "${mode}"] }
  },
  "sources": {
    "qa.hostacts/sessions": { "argv": ["/bin/cat", ".kton/local/sessions.json"] },
    "qa.hostacts/status": { "argv": ["/bin/echo", "status line one"] },
    "qa.hostacts/broken": { "argv": ["/bin/false"] },
    "qa.nbs/sessions": { "argv": ["/bin/cat", ".kton/local/surface-sessions.json"] }
  },
  "reviewsWaiting": {
    "qa.hostacts/commits": { "reviews": "qa.decide/no-such-query", "repos": [ { "lane": "", "repo": "app", "head": "main" } ] }
  }
}
HOSTJSON
# W step 11, the side-bar tree: the host source `sessions` reads this file (cwd is the window's folder); `lost` is not mapped on purpose (its tree must not show at all); `broken` is mapped to a command that fails (its tree shows one failure row)
cat > "$WORK/repo-w/.kton/local/sessions.json" <<'SESSIONSJSON'
[
  {"name": "s1", "state": "idle", "dir": "/w/1", "group": "alpha", "owner": "lane-x"},
  {"name": "s2", "state": "gone", "dir": "/w/2", "group": "alpha", "owner": "lane-y"},
  {"name": "s3", "state": "busy", "dir": "/w/3", "group": "beta", "owner": "lane-x", "extra": true}
]
SESSIONSJSON
# the rows of qa.nbs' side-bar tree (flow W step 17): the sessions of two surfaces
cat > "$WORK/repo-w/.kton/local/surface-sessions.json" <<'SURFACESJSON'
[
  {"name": "core-1", "state": "idle"},
  {"name": "core-2", "state": "busy"},
  {"name": "ops-1", "state": "idle"}
]
SURFACESJSON
fi

# W step 22, the job monitor: synthetic runs in the jobs journal (the cockpit reads the lines of any writer), only for a cockpit that lists the feature `runs`
# (kton-cockpit #562); without it the step says so and passes. Two runs the shell started are running (one queued), one cancelled, one started on the command
# line, one done: the status item counts the first two only.
if "$COCKPIT" version --json 2>/dev/null | grep -q '"runs"'; then
  mkdir -p "$WORK/repo-w/.kton/local/jobs"
  O='{"kind":"act","package":"qa.decide","composition":"decision","part":"run","act":"render","identity":"qa-decider"}'
  cat > "$WORK/repo-w/.kton/local/jobs/e2e.jsonl" <<JOBS
{"id":"run-e2e-1","kind":"workflow","origin":$O,"state":"queued","at":"2026-12-09T10:00:00Z"}
{"id":"run-e2e-1","kind":"workflow","state":"running","at":"2026-12-09T10:00:05Z"}
{"id":"run-e2e-2","kind":"workflow","origin":$O,"state":"queued","at":"2026-12-09T10:01:00Z"}
{"id":"run-e2e-3","kind":"workflow","origin":$O,"state":"cancelled","at":"2026-12-09T10:02:00Z","error":"the serve connection ended"}
{"id":"run-e2e-4","kind":"workflow","origin":{"kind":"cli"},"state":"running","at":"2026-12-09T10:03:00Z"}
{"id":"run-e2e-5","kind":"workflow","origin":$O,"state":"succeeded","at":"2026-12-09T10:04:00Z"}
JOBS
  : > "$WORK/repo-w/.kton/local/runs-feature"
fi

# S7: one stand-in that answers through the real cockpit unless $WORK/faults/mode says otherwise.
# Listings (say --json) always pass through: the shell keeps reading its templates.
# TRANSPORT=stdio: the window runs "cockpit-faults serve --stdio", which hands the connection to stdio-faults.mjs, a
# proxy in front of the real "cockpit serve --stdio" that injects the same faults per method (code-server's node runs it).
cp "$HERE/stdio-faults.mjs" "$WORK/bin/stdio-faults.mjs"
cat > "$WORK/bin/cockpit-faults" <<EOF
#!/bin/sh
if [ "\$1" = serve ]; then exec /usr/lib/code-server/lib/node "$WORK/bin/stdio-faults.mjs" "$WORK" "\$@"; fi
MODE=\$(cat "$WORK/faults/mode" 2>/dev/null || echo normal)
if [ "\$1" = say ] && [ "\${2:-}" != --json ]; then
  case "\$MODE" in
    say-refuse) echo '{"code":"template.not-allowed","reason":"the template decides is not allowed here"}'; exit 2;;
    say-garbage) echo "this is not json"; exit 0;;
    say-slow) sleep 120; exec /usr/local/bin/cockpit "\$@";;
    say-locked) if [ -e "$WORK/faults/registry.lock" ]; then echo '{"code":"store.busy","clause":"store","reason":"the registry is busy (git lock held); nothing was signed"}'; exit 2; fi;;
    say-gone) kill -9 \$\$;;
    say-stdin-closed) exec 0<&-; echo "cockpit: its stdin was closed before it answered" >&2; exit 1;;
    say-pending) /usr/local/bin/cockpit "\$@" | sed '0,/{/s//{"pending":{"code":"store.busy","reason":"the registry was busy; the next write commits it"},/'; exit 0;;
  esac
fi
# every ask is logged (what the narrowed-view step reads: which scopes a view's ask was narrowed to, and how often it asked)
if [ "\$1" = ask ]; then printf '%s\\n' "\$*" >> "$WORK/faults/asks.log"; fi
if [ "\$1" = ask ] && [ "\$MODE" = ask-garbage ]; then echo "this is not json"; exit 0; fi
# TEST ONLY: while $WORK/faults/session-open exists, \`version --json\` lists session.open and session.take-refresh after the core's words, as a build with the
# session module does (kton-cockpit #617; cockpit-session v0.5.31; a build that lists it already is not changed); each such call is logged to faults/session.log
if [ "\$1" = version ] && [ -e "$WORK/faults/session-open" ]; then
  printf '%s\\n' "\$*" >> "$WORK/faults/session.log"
  # a build with the module lists the word itself: its answer is passed on as it is (the word once). The stand-in below answers
  # take --refresh, so a build that lists session.open but not session.take-refresh (the module before its take refresh) gets that word added after it
  V=\$(/usr/local/bin/cockpit "\$@"); RC=\$?
  case "\$V" in *'"session.take-refresh"'*) printf '%s\\n' "\$V"; exit \$RC;; esac
  case "\$V" in *'"session.open"'*) printf '%s\\n' "\$V" | sed -e 's/"session\\.open"/"session.open", "session.take-refresh"/'; exit \$RC;; esac
  printf '%s\\n' "\$V" | sed -e 's/"features": *\\[\\]/"features": ["session.open","session.take-refresh"]/' -e 't' -e 's/"features": *\\[/"features": ["session.open","session.take-refresh",/'
  exit 0
fi
# TEST ONLY: stand-ins for the session module's open (kton-cockpit #613) and attach, which the e2e's cockpit build does not have (flow W step 25):
# while $WORK/faults/session-open exists, \`session help\` lists open, and take, open, handover and release answer in the module's shapes (handover prints nothing, as the module does);
# attach prints session-attach <name> and waits in the shell's own read until its terminal closes (a client attached to the session)
# (take --refresh answers the take as a take does: the window sends --as before --refresh, so \$5 is the owner)
# (each logged to faults/session.log); with faults/session-open-refuse, open says no as the module does (exit 1, its error line).
# The tab's program keeps the conversation id as a word of its command line (sh -c SCRIPT c0ffee stays the process), as the agent resumed with that id does;
# it then waits in the shell's own read (no child process), so a closed window's conversation it stands for looks idle (an idle agent has no child);
# open answers an env (kton-cockpit #655) and the program writes the variable it got to faults/tab-env.
if [ "\$1" = session ] && [ -e "$WORK/faults/session-open" ]; then
  case "\${2:-}" in
    help) printf '%s\\n' "\$*" >> "$WORK/faults/session.log"; echo "  cockpit session open       <name> [--home H]: hand its conversation to a window (JSON: dir, id, program, args)"; exit 0;;
    take|open|handover|release|attach) printf '%s\\n' "\$*" >> "$WORK/faults/session.log";;
  esac
  case "\${2:-}" in
    take) printf '{"take":"t1","node":"%s","by":"%s","since":"now"}\\n' "\$3" "\$5"; exit 0;;
    open) if [ -e "$WORK/faults/session-open-refuse" ]; then echo "cockpit: session.busy: \$3 is in a turn; left running" >&2; exit 1; fi
      printf '{"dir":"%s","id":"c0ffee","program":"sh","args":["-c","echo session-tab-open; printf %%s \\"\$KTON_TAB_PROBE\\" > %s/faults/tab-env; read _","c0ffee"],"env":{"KTON_TAB_PROBE":"from-session-open"}}\\n' "$WORK/repo-w" "$WORK"; exit 0;;
    handover) exit 0;;
    attach) echo "session-attach \$3"; read _; exit 0;;
    release) printf '{"released":"%s","free":["%s"],"kept":{"%s":2}}\\n' "\$3" "\$3" "\$3"; exit 0;;
  esac
fi
# TEST ONLY: a stand-in for the session module's control tree, which the e2e's cockpit build does not have (its recorder build does):
# while $WORK/faults/session-tree.json exists, \`session tree\` prints it, in the shape \`cockpit session tree\` prints (kton-cockpit #481).
if [ "\$1" = session ] && [ "\${2:-}" = tree ] && [ -e "$WORK/faults/session-tree.json" ]; then cat "$WORK/faults/session-tree.json"; exit 0; fi
# S5.3 version skew, in this test harness only: a newer package names a slot this shell does not know. The
# listing is the real one, with one entry added to hostile-good (code-server's own node does the JSON).
if [ "\$1" = ui ] && [ "\${2:-}" = list ]; then
  OUT=\$(/usr/local/bin/cockpit "\$@"); RC=\$?
  [ \$RC -eq 0 ] || { printf '%s' "\$OUT"; exit \$RC; }
  printf '%s' "\$OUT" | /usr/lib/code-server/lib/node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const l=JSON.parse(s);const p=l.packages.find(x=>x.name==="hostile-good"&&Array.isArray(x.ui));if(p)p.ui.push({file:"ui/sidebar.json",slot:"sidebar-ad",label:"Sidebar ad",when:{kind:"claim"}});process.stdout.write(JSON.stringify(l));})'
  exit 0
fi
exec /usr/local/bin/cockpit "\$@"
EOF
chmod +x "$WORK/bin/cockpit-faults"
echo normal > "$WORK/faults/mode"

# No person tiers: the window's person is recognised only by its key id (from qa-decider-claims.pub,
# checked against doctor), so every decision step depends on it, never on a tier or a label.
cat > "$WORK/cs/data/User/settings.json" <<EOF
{
  "kton.cockpit.path": "$WORK/bin/cockpit-faults",
  "kton.cockpit.timeoutSeconds": 60,
  "kton.cockpit.transport": "${TRANSPORT:-cli}",
  "kton.queries.dir": "$WORK/queries",
  "kton.identity.personKey": "qa-decider",
  "kton.identity.agentKey": "qa-decider-agent",
  "kton.identity.personTiers": [],
  "kton.poll.seconds": $POLL_SECONDS,
  "kton.sessions.orphanLookSeconds": 1,
  "kton.sources.dir": "$WORK/mirrors",
  "kton.sideBar.hide": ["qa.hostacts/waiting"],
  "kton.artifacts.dir": "$WORK/artifacts",
  "security.workspace.trust.enabled": false,
  "workbench.startupEditor": "none",
  "telemetry.telemetryLevel": "off",
  "extensions.autoCheckUpdates": false
}
EOF

echo "== sidecar (registry side)"
SIDE=$(docker run --memory "$TEST_MEMORY" -d --rm --network host --name kton-wb-e2e-sidecar-$RUN_ID -u "$UIDGID" --group-add "$DOCKER_GID" -e HOME="$WORK/home" -e TMPDIR="$WORK/tmp" \
  -v "$WORK:$WORK" $EXTRA_CS_ARGS -v /var/run/docker.sock:/var/run/docker.sock $DOCKER_MOUNT -v "$COCKPIT:/usr/local/bin/cockpit:ro" \
  -v "$HERE/sidecar.mjs:/sidecar.mjs:ro" "$NODE_IMAGE" node /sidecar.mjs "$WORK")

echo "== code-server"
CS_COMMON="-u $UIDGID --group-add $DOCKER_GID --network host -e HOME=$WORK/home -e TMPDIR=$WORK/tmp \
  -v $WORK:$WORK $EXTRA_CS_ARGS -v /var/run/docker.sock:/var/run/docker.sock $DOCKER_MOUNT \
  -v $COCKPIT:/usr/local/bin/cockpit:ro -v $EXT/out:/vsix:ro -v $HERE:$HERE:ro --entrypoint code-server"
docker run --memory "$TEST_MEMORY" --rm $CS_COMMON "$CS_IMAGE" --user-data-dir "$WORK/cs/data" --extensions-dir "$WORK/cs/ext" \
  --install-extension /vsix/kton-workbench.vsix
CID=$(docker run --memory "$TEST_MEMORY" -d --rm --name kton-wb-e2e-$RUN_ID --cpus "$CS_CPUS" $CS_COMMON "$CS_IMAGE" --user-data-dir "$WORK/cs/data" --extensions-dir "$WORK/cs/ext" \
  --auth none --bind-addr "127.0.0.1:$PORT" --disable-telemetry --disable-update-check --disable-workspace-trust "$WORK/repo")
i=0; until curl -sf "http://127.0.0.1:$PORT/healthz" >/dev/null; do i=$((i+1)); [ $i -lt 60 ] || { docker logs "$CID" | tail -20; exit 1; }; sleep 1; done

echo "== playwright (npm ci from the committed lockfile)"
cp "$HERE/package.json" "$HERE/package-lock.json" "$HERE/smoke.mjs" "$HERE/runrecord.mjs" "$WORK/pw/"
[ -z "${EXTRA_FLOWS:-}" ] || [ ! -f "$EXTRA_FLOWS/flows.mjs" ] || cp "$EXTRA_FLOWS/flows.mjs" "$WORK/pw/extra-flows.mjs"
# SHOTS_DIR=<absolute dir>: PNGs of each surface the flows open, at the full width and at 400 px (off by default)
SHOTS_ARGS=""
if [ -n "${SHOTS_DIR:-}" ]; then
  case "$SHOTS_DIR" in /*) ;; *) echo "SHOTS_DIR must be absolute" >&2; exit 1;; esac
  mkdir -p "$SHOTS_DIR"; SHOTS_ARGS="-e SHOTS_DIR=/shots -v $SHOTS_DIR:/shots"
fi
# flow W step 17 needs the vendored kton-web mirror to know tree.bySurface (ktonpkg v0.11.2); until it does, the shell refuses to place such a tree
MIRROR_BYSURFACE=0
grep -q '"bySurface"' "$EXT/media/kton-web/base/plan/plan.js" && MIRROR_BYSURFACE=1
RC=0
docker run --memory "$TEST_MEMORY" --rm --network host -e MIRROR_BYSURFACE="$MIRROR_BYSURFACE" -u "$UIDGID" -e HOME=/tmp -e CS_URL="http://127.0.0.1:$PORT/?folder=$WORK/repo" -e OUT=/out -e FAILFAST="${FAILFAST:-0}" -e TRANSPORT="${TRANSPORT:-cli}" -e ONLY="${ONLY:-}" -e POLL_SECONDS="$POLL_SECONDS" $EXTRA_PW_ENV $SHOTS_ARGS \
  -e WORK="$WORK" -v "$WORK:$WORK" -v "$OUTDIR:/out" -w "$WORK/pw" "$PW_IMAGE" \
  sh -c "npm ci --no-audit --no-fund >/dev/null && node smoke.mjs" || RC=$?

echo "== out/: only PNG and JSON"
if find "$OUTDIR" -maxdepth 1 -type f ! -name '*.png' ! -name '*.json' | grep -q .; then
  echo "out/ holds something other than PNG and JSON:"; find "$OUTDIR" -maxdepth 1 -type f ! -name '*.png' ! -name '*.json'; RC=1
fi
if grep -l -r -e "PRIVATE KEY" -e "\.key\"" "$OUTDIR" >/dev/null 2>&1; then echo "a key reference reached out/"; RC=1; fi
exit $RC
