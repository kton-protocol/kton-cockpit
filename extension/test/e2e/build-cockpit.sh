#!/bin/sh
# Build the cockpit of this checkout for the e2e (v0.5.3 and later link ktonpkg v0.9.5, which the test packages'
# layouts need). The build runs on a copy of HEAD; nothing in the checkout changes. It is the build the tests run,
# internal/devbuild/cockpit (cmd/cockpit is the minimal preset since ADR-033); a commit before that has cmd/cockpit.
#
#   test/e2e/build-cockpit.sh <out file (absolute)>
#   REF=<commit> test/e2e/build-cockpit.sh <out file>   another commit of this repository (an unmerged cockpit PR)
#
# Then: test/e2e/run.sh <work dir> <out file>
set -eu
OUT="$1"
case "$OUT" in /*) ;; *) echo "the out file must be absolute" >&2; exit 1;; esac
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../../.." && pwd)
GO_IMAGE=golang:1.25@sha256:699337d620559a59b4a2bb298ad59611e535d2ee755a34cf2d2a98f37578dc80
SRC=$(mktemp -d)
trap 'rm -r -f -- "$SRC"' EXIT
git -C "$ROOT" archive "${REF:-HEAD}" | tar -x -C "$SRC"
mkdir -p "$(dirname "$OUT")"
docker run --rm --network host -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOPATH=/tmp/go -e CGO_ENABLED=0 -e GOTOOLCHAIN=local \
  -v "$SRC:/src" -v "$(dirname "$OUT"):/out" -w /src "$GO_IMAGE" \
  sh -c "if [ -d internal/devbuild/cockpit ]; then pkg=./internal/devbuild/cockpit; else pkg=./cmd/cockpit; fi; go build -o /out/$(basename "$OUT") \$pkg"
echo "built $OUT (cockpit at $(git -C "$ROOT" rev-parse --short "${REF:-HEAD}"))"
