#!/usr/bin/env bash
# Sync the working tree to dev-build and run a command there.
#
#   scripts/remote.sh                 # make verify: gofmt -l, vet, test -race, tsc
#   scripts/remote.sh <command ...>   # run <command> in the remote tree
#
# dev-build is authoritative: a pass there is the only pass that counts.
set -euo pipefail

REMOTE_HOST=${REMOTE_HOST:-guillaume@10.0.50.21}
REMOTE_DIR=${REMOTE_DIR:-pipelette}

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

rsync -a --delete --exclude-from="$repo_root/scripts/rsync-excludes" \
	"$repo_root/" "$REMOTE_HOST:$REMOTE_DIR/"

if [ "$#" -eq 0 ]; then
	set -- make verify
fi

# shellcheck disable=SC2029
ssh "$REMOTE_HOST" "cd $REMOTE_DIR && $*"
