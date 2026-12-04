#!/bin/bash
# host-config.sh <session home> <kw> <status script> <cockpit-session>: prints the window config
# (.kton/local/host.json) that maps workgroup@2's host sources and acts to command lines (ui-shell FORMATS-host.md
# section 4). <session home> is the session module instance the window shows (its KTON_SESSION_HOME).
# argv only, never a shell string; ${hole} is filled inside one argv element. The persona windows run a stock
# cockpit without the session module, so the lines call the session module's own binary by its path.
# Not committed in the window and not signed: a window offers only the ids this file maps.
set -euo pipefail
[ $# -eq 4 ] || { echo "usage: host-config.sh <session home> <kw> <status script> <cockpit-session>" >&2; exit 2; }
SH=$1 KW=$2 ST=$3 CS=$4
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
