#!/bin/bash
# host-config.sh <p> [session home] [kw] [status script]: prints the window config (.kton/local/host.json) that maps
# workgroup@2's host sources and acts to command lines for persona p's window (ui-shell FORMATS-host.md section 4).
# argv only, never a shell string; ${hole} is filled inside one argv element. The persona windows run a stock
# cockpit without the session module, so the lines call the session module's own binary by its path.
# Not committed in the window and not signed: a window offers only the ids this file maps.
set -euo pipefail
p=$1
SH=${2:-/home/lanes/.local/state/kton-session-$p}
KW=${3:-/home/lanes/kton-coordination/kw}
ST=${4:-/home/lanes/kton-coordination/tools/status.sh}
CS=${COCKPIT_SESSION:-/home/lanes/.local/bin/cockpit-session}
python3 - "$SH" "$KW" "$ST" "$CS" <<'PY'
import json, sys
sh, kw, st, cs = sys.argv[1:]
env = {"KTON_SESSION_HOME": sh}
def s(*a): return {"argv": [cs, "session", *a], "env": env}
print(json.dumps({
  "sources": {
    "workgroup/sessions": s("list"),
    "workgroup/lanes":    {"argv": [kw, "list", "--json"]},
    "workgroup/status":   {"argv": ["sh", st]},
  },
  "actions": {
    "workgroup/start":     s("start", "${name}"),
    "workgroup/stop":      s("stop", "${name}"),
    "workgroup/attach":    s("attach", "${name}"),
    "workgroup/kw-start":  {"argv": [kw, "start", "${surface}", "${lane}"]},
    "workgroup/kw-stop":   {"argv": [kw, "stop", "${lane}"]},
    "workgroup/kw-attach": {"argv": [kw, "attach", "${surface}", "${lane}"]},
  }}, indent=2))
PY
