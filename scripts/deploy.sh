#!/bin/sh
# Build a pushed commit on the build machine and install it on the
# pipelette host, through scripts/install.sh (which checks the binary
# runs, snapshots the state, and rolls back if the new version does not
# come up).
#
#   TARGET=root@<container-ip> scripts/deploy.sh            deploy HEAD over SSH
#   TARGET=root@<proxmox> PCT=<ctid> scripts/deploy.sh v0.1.0   through pct, a tag
#
# The commit is built from the remote repository, not this working tree,
# so it must be pushed first: what runs is then something anyone can
# check out and rebuild to the same bytes (make repro).
#
# Overridable:
#   TARGET       user@host to install on, or the Proxmox host with PCT (required)
#   PCT          container id on TARGET; empty: TARGET is the pipelette host
#   BUILD_HOST   user@host that builds              (guillaume@10.0.50.21)
#   BUILD_DIR    clone on the build host            (pipelette-deploy)
#   BUILD_WRAP   prefix for make on the build host  (rtk)
#   SKIP_CHECK   1 skips make verify before building
#   GOARCH       target architecture                (amd64)
#   INSTALL_ENV  extra variables for install.sh, e.g. "ADMIN_LISTEN=10.0.50.30:8080"

set -eu

TARGET="${TARGET:-}"
PCT="${PCT:-}"
BUILD_HOST="${BUILD_HOST:-guillaume@10.0.50.21}"
BUILD_DIR="${BUILD_DIR:-pipelette-deploy}"
BUILD_WRAP="${BUILD_WRAP-rtk}"
SKIP_CHECK="${SKIP_CHECK:-0}"
GOARCH="${GOARCH:-amd64}"
INSTALL_ENV="${INSTALL_ENV:-}"

[ -n "$TARGET" ] || { echo "deploy: set TARGET (root@<container>, or root@<proxmox> with PCT=<ctid>)" >&2; exit 2; }

# shellcheck disable=SC1007  # clearing CDPATH for this one command
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ref="${1:-HEAD}"
commit=$(git -C "$root" rev-parse --verify "$ref^{commit}")
repo=$(git -C "$root" remote get-url origin)

if ! git -C "$root" branch -r --contains "$commit" | grep -q . &&
   ! git -C "$root" tag --contains "$commit" | grep -q .; then
  echo "deploy: $commit is not on any remote branch: push it first" >&2
  exit 1
fi

echo "== build $commit on $BUILD_HOST"
if [ "$SKIP_CHECK" = 1 ]; then check=":"; else check="$BUILD_WRAP make verify"; fi
# shellcheck disable=SC2029  # expanded here on purpose
ssh "$BUILD_HOST" "set -e; . ~/.profile 2>/dev/null || true
  [ -d '$BUILD_DIR/.git' ] || git clone -q '$repo' '$BUILD_DIR'
  cd '$BUILD_DIR'
  git fetch -q --tags origin
  git checkout -q --detach '$commit'
  git clean -qfdx -e web/node_modules
  [ -d web/node_modules ] || make web-deps >/dev/null
  $check
  $BUILD_WRAP make web >/dev/null
  mkdir -p dist
  CGO_ENABLED=0 GOARCH='$GOARCH' go build -trimpath -buildvcs=false \
    -ldflags \"-s -w -buildid= -X github.com/nebuloss/pipelette/internal/version.Version=\$(git describe --tags --always --dirty)\" \
    -o dist/pipelette ./cmd/pipelette"

# shellcheck disable=SC2029
sum=$(ssh "$BUILD_HOST" "cd '$BUILD_DIR' && sha256sum dist/pipelette" | awk '{print $1}')
version=$(git -C "$root" describe --tags --always "$commit")
echo "== built $version ($GOARCH)"
echo "   sha256 $sum"

# Streamed from the build host to the target: the binary never lands here.
tmp="/tmp/pipelette-deploy-$commit"
echo "== copy to $TARGET${PCT:+ (container $PCT)}"
# shellcheck disable=SC2029
ssh "$BUILD_HOST" "cd '$BUILD_DIR' && tar -c dist/pipelette scripts/install.sh" |
  ssh "$TARGET" "rm -rf '$tmp' && mkdir -p '$tmp' && tar -x -C '$tmp'"

install="$INSTALL_ENV BINARY_FILE=/tmp/pipelette-deploy/dist/pipelette BINARY_SHA256=$sum QUIET=1 sh /tmp/pipelette-deploy/scripts/install.sh"
echo "== install"
if [ -n "$PCT" ]; then
  # shellcheck disable=SC2029
  ssh "$TARGET" "set -e
    pct exec $PCT -- mkdir -p /tmp/pipelette-deploy/dist /tmp/pipelette-deploy/scripts
    pct push $PCT '$tmp/dist/pipelette' /tmp/pipelette-deploy/dist/pipelette --perms 0755
    pct push $PCT '$tmp/scripts/install.sh' /tmp/pipelette-deploy/scripts/install.sh
    rm -rf '$tmp'
    status=0
    pct exec $PCT -- sh -c '$install' || status=\$?
    pct exec $PCT -- rm -rf /tmp/pipelette-deploy
    exit \$status"
else
  # shellcheck disable=SC2029
  ssh "$TARGET" "rm -rf /tmp/pipelette-deploy && mv '$tmp' /tmp/pipelette-deploy
    status=0; $install || status=\$?
    rm -rf /tmp/pipelette-deploy; exit \$status"
fi
echo "== deployed $version"
