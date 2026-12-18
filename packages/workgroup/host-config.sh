#!/bin/bash
# host-config.sh <session home> <cockpit-session>: prints the window config (.kton/local/host.json) that maps
# workgroup@4's host source and acts to command lines (ui-shell FORMATS-host.md section 4). <session home> is the
# session module instance the window shows (its KTON_SESSION_HOME). Host acts run where the window runs, so every
# path must exist there. argv only, never a shell string; ${hole} is filled inside one argv element. Not committed
# in the window and not signed: a window offers only the ids this file maps. A read-only window maps the source
# and leaves the acts out (edit the printed file), or reads a listing file instead (the README).
set -euo pipefail
[ $# -eq 2 ] || { echo "usage: host-config.sh <session home> <cockpit-session>" >&2; exit 2; }
python3 - "$1" "$2" <<'PY'
import json, sys
sh, cs = sys.argv[1:]
env = {"KTON_SESSION_HOME": sh}
def s(*a): return {"argv": [cs, "session", *a], "env": env}
print(json.dumps({"sources": {"workgroup/sessions": s("list", "--json")},
                  "actions": {"workgroup/start": s("start", "${name}"), "workgroup/stop": s("stop", "${name}"),
                              "workgroup/attach": s("attach", "${name}")}}, indent=2))
PY
