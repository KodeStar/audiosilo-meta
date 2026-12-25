#!/usr/bin/env bash
# require-on-main.sh - refuse to publish from a commit that is not on main.
#
# Usage: bash .github/scripts/require-on-main.sh "<what the operator should do>"
#
# Two workflows publish things the world then consumes from a ref a human chose:
# release.yml on `workflow_dispatch` (a data release becomes THE catalogue for
# every consumer the moment it lands, since they all select the newest release by
# asset presence) and image.yml on a `v*` tag push (a tag matches any commit on
# any branch, and the image is published under names people deploy from). Their
# other triggers are already main-only; these two doors take any ref, so the ref
# is checked rather than trusted. The guard was the same eight lines in both
# files, which is why it lives here.
#
# THE MECHANISM. Both checkouts are shallow (git history is not load-bearing in
# this repository - every record carries its own added_at), so main's commits
# have to be fetched before the question can be answered at all. They go into a bare
# repository of their own, TREELESS (--filter=tree:0): the question is
# reachability, which needs commit objects and nothing else.
#
# Not into the checkout: the runner's git aborts when a filtered fetch lands in
# an unfiltered shallow repository and main has moved past the tag ("BUG:
# builtin/pack-objects.c ... should_include_obj", v0.29.1 on 2026-12-25).
#
# HEAD is looked up in main's own list of commits rather than with merge-base:
# asked about a commit it does not hold, a treeless repository goes and downloads
# it, which stalled for minutes on an unmerged branch.
#
# The message names HEAD, because the ref that was dispatched is the one thing
# the operator has to change; $1 is the caller's own sentence about how.
set -euo pipefail

remedy="${1:-Publish from a commit that has been merged to main.}"

head="$(git rev-parse HEAD)"
history="$(mktemp -d)"
trap 'rm -rf "$history"' EXIT
git clone --quiet --bare --filter=tree:0 --no-tags --single-branch --branch main \
  "$(git remote get-url origin)" "$history"

git -C "$history" rev-list main > "$history/main-commits"
if ! grep -qxF "$head" "$history/main-commits"; then
  echo "::error::${head} is not on origin/main. ${remedy}"
  exit 1
fi
