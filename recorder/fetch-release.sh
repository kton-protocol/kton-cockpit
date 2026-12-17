#!/bin/sh
# Downloads one asset of a kton-cockpit release and checks it against that release's SHA256SUMS:
#   sh fetch-release.sh <tag> <asset> <out>
# <out> is written only when the asset's sha256 is the one SHA256SUMS lists for it. Refused (exit 1, <out> left
# as it was): SHA256SUMS or the asset cannot be downloaded, SHA256SUMS has no line for the asset, or the sha256
# differs. KTON_RELEASE_URL is where the releases are, <url>/<tag>/<asset> (default: the GitHub releases of
# kton-protocol/kton-cockpit); a file:// URL serves a local copy (the tests use one). Needs curl (or wget for
# http(s)) and sha256sum (or shasum).
set -eu
[ $# -eq 3 ] || { echo "usage: fetch-release.sh <tag> <asset> <out>" >&2; exit 2; }
tag=$1 asset=$2 out=$3
base=${KTON_RELEASE_URL:-https://github.com/kton-protocol/kton-cockpit/releases/download}
fetch() {
  if command -v curl >/dev/null 2>&1; then curl -fsSL --retry 2 -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then wget -q -O "$2" "$1"
  else echo "fetch-release.sh: needs curl or wget" >&2; return 1; fi
}
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
  else shasum -a 256 "$1" | cut -d' ' -f1; fi
}
sums=$out.SHA256SUMS.$$ dl=$out.download.$$
trap 'rm -f "$sums" "$dl"' EXIT
fetch "$base/$tag/SHA256SUMS" "$sums" || { echo "fetch-release.sh: no SHA256SUMS for $tag at $base" >&2; exit 1; }
# "<sha256>  <name>" (or "<sha256> *<name>", binary mode); the name exactly, no pattern
want=$(awk -v a="$asset" '$2 == a || $2 == "*" a { print $1; exit }' "$sums")
[ -n "$want" ] || { echo "fetch-release.sh: SHA256SUMS of $tag has no line for $asset; refused" >&2; exit 1; }
fetch "$base/$tag/$asset" "$dl" || { echo "fetch-release.sh: cannot download $asset of $tag from $base" >&2; exit 1; }
got=$(sha256 "$dl")
[ "$got" = "$want" ] || { echo "fetch-release.sh: $asset of $tag has sha256 $got, SHA256SUMS says $want; refused" >&2; exit 1; }
mv -f "$dl" "$out"
echo "$asset of $tag: sha256 $got, as SHA256SUMS says"
