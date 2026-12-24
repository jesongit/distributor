#!/usr/bin/env bash
set -euo pipefail
test -n "$DIST_PUBLIC_KEYS"
flags=(--out out/snapshot/v1)
if [[ -n "$PROJECT" ]]; then flags+=(--project "$PROJECT"); fi
remote=$(git ls-remote origin refs/heads/dist)
if [[ -n "$remote" ]]; then
  git fetch origin refs/heads/dist
  git worktree add --detach out/snapshot FETCH_HEAD
  out/distributor verify-dist --out out/snapshot/v1
elif [[ "$ACTION" == bootstrap ]]; then
  git worktree add --detach out/snapshot HEAD
  git -C out/snapshot switch --orphan dist
  flags+=(--init)
else
  echo "缺少 dist，需显式初始化"
  exit 1
fi
if [[ "$ACTION" == dry-run ]]; then
  out/distributor publish "${flags[@]}" --dry-run
  exit
fi
rc=0
if [[ "$ACTION" != republish && "$ACTION" != sync ]]; then
  out/distributor publish "${flags[@]}" || rc=1
fi
out/distributor verify-dist --out out/snapshot/v1
git -C out/snapshot add -- v1
if ! git -C out/snapshot diff --cached --quiet; then
  git -C out/snapshot -c user.name=publisher -c user.email=publisher@example.com commit -m 'Update verified catalog'
  git -C out/snapshot push origin HEAD:refs/heads/dist
  echo deploy=yes >> "$GITHUB_OUTPUT"
elif [[ "$ACTION" == republish || "$ACTION" == sync ]]; then
  echo deploy=yes >> "$GITHUB_OUTPUT"
else
  exit "$rc"
fi
out/distributor push --out out/snapshot/v1 --project "$PROJECT" || rc=1
exit "$rc"
