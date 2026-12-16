#!/usr/bin/env bash
# images.sh prepare|load <job> — the two halves of the ci-images action (action.yml says why it exists).
#
#   prepare  switches docker to the containerd image store if it is not on it, picks <job>'s lines from
#            .github/ci-images.txt and prints the cache key (a hash of those lines) to $GITHUB_OUTPUT.
#   load     loads the cached archive if there is one, pulls what is still missing (with retries, from
#            docker.io and then mirror.gcr.io for Docker Hub images), checks every image resolves by its
#            digest, and writes a new archive when it pulled anything (save=true in $GITHUB_OUTPUT).
set -euo pipefail

cmd="$1" job="$2"
dir="$RUNNER_TEMP/ci-images"
list="$(cd "$(dirname "$0")/../.." && pwd)/ci-images.txt"
mkdir -p "$dir"

# local_name <name[:tag]@sha256:…> — the name it is kept under: its tag, or pinned-<digest prefix>. A digest
# reference resolves through any local name of the same repository (containerd image store), and docker save
# keeps names, not digests.
local_name() {
  local ref="$1" name="${1%@*}" digest="${1#*@sha256:}"
  case "${name##*/}" in *:*) echo "$name" ;; *) echo "$name:pinned-${digest:0:12}" ;; esac
}
repo_of() { local n="${1%@*}"; case "${n##*/}" in *:*) echo "${n%:*}" ;; *) echo "$n" ;; esac; }

# sources <ref> — where to pull it from by digest: its own registry, and mirror.gcr.io for Docker Hub images.
sources() {
  local repo digest="${1#*@}"
  repo=$(repo_of "$1")
  echo "$repo@$digest"
  case "${repo%%/*}" in
    *.*|*:*|localhost) ;; # a registry host: no second source
    *) case "$repo" in */*) echo "mirror.gcr.io/$repo@$digest" ;; *) echo "mirror.gcr.io/library/$repo@$digest" ;; esac ;;
  esac
}

resolves() { docker image inspect "$(repo_of "$1")@${1#*@}" >/dev/null 2>&1; }

case "$cmd" in
prepare)
  # docker save/load in the classic store drops RepoDigests, so `alpine@sha256:…` would not resolve from the
  # archive and docker would pull again. The containerd image store keeps them; it is what current Docker
  # Desktop and fresh Docker Engine installs run.
  if ! docker info -f '{{json .DriverStatus}}' | grep -q io.containerd.snapshotter; then
    echo "switching docker to the containerd image store"
    f=/etc/docker/daemon.json
    { sudo cat "$f" 2>/dev/null || echo '{}'; } | jq '.features["containerd-snapshotter"] = true' > "$dir/daemon.json"
    sudo cp "$dir/daemon.json" "$f"
    sudo systemctl restart docker
    for _ in $(seq 30); do docker info >/dev/null 2>&1 && break; sleep 1; done
    docker info -f '{{json .DriverStatus}}' | grep -q io.containerd.snapshotter || { echo "docker is not on the containerd image store" >&2; exit 1; }
  fi
  grep -v '^#' "$list" | awk -v j="$job" '{for (i = 2; i <= NF; i++) if ($i == j) print $1}' > "$dir/refs"
  [ -s "$dir/refs" ] || { echo "no image in $list names the job $job" >&2; exit 1; }
  echo "images for $job:"; sed 's/^/  /' "$dir/refs"
  echo "key=ci-images-$job-$(sha256sum < "$dir/refs" | cut -c1-16)" >> "$GITHUB_OUTPUT"
  ;;
load)
  if [ -f "$dir/images.tar" ]; then
    echo "loading $(du -h "$dir/images.tar" | cut -f1) from the cache"
    docker load -q -i "$dir/images.tar"
  fi
  cached=0 pulled=0
  while read -r ref; do
    if resolves "$ref"; then cached=$((cached + 1)); continue; fi
    got=""
    for wait in 0 15 30 60 120; do
      [ "$wait" = 0 ] || { echo "  again in ${wait}s"; sleep "$wait"; }
      for src in $(sources "$ref"); do
        echo "pulling $src"
        if docker pull -q "$src" >/dev/null; then got="$src"; break 2; fi
      done
    done
    [ -n "$got" ] || { echo "could not pull $ref from any source" >&2; exit 1; }
    docker tag "$got" "$(local_name "$ref")"
    # A mirror's name is not one the tests use: drop it (the content stays under the local name).
    [ "$(repo_of "$got")" = "$(repo_of "$ref")" ] || docker rmi "$got" >/dev/null
    pulled=$((pulled + 1))
  done < "$dir/refs"
  # Every reference as the tests write it, by digest and by its local name, answered locally.
  while read -r ref; do
    resolves "$ref" || { echo "$ref does not resolve by its digest after loading" >&2; exit 1; }
    docker tag "$(repo_of "$ref")@${ref#*@}" "$(local_name "$ref")"
  done < "$dir/refs"
  echo "images: $cached from the cache, $pulled pulled"
  if [ "$pulled" -gt 0 ]; then
    rm -f "$dir/images.tar"
    # shellcheck disable=SC2046 # one name per line, none with spaces
    docker save -o "$dir/images.tar" $(while read -r ref; do local_name "$ref"; done < "$dir/refs")
    echo "save=true" >> "$GITHUB_OUTPUT"
  fi
  ;;
*) echo "usage: images.sh prepare|load <job>" >&2; exit 2 ;;
esac
