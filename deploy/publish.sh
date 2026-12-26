#!/usr/bin/env bash
set -euo pipefail
test -n "$DIST_PUBLIC_KEYS"
protocol=v2
if [[ "$ACTION" == publish-v1 ]]; then
  if [[ "$GITHUB_EVENT_NAME" != workflow_dispatch || -z "$PROJECT" ]]; then
    echo "手动发布 v1 需要指定项目"
    exit 1
  fi
  protocol=v1
fi
flags=(--out out/snapshot/api/v1 --protocol "$protocol")
if [[ -n "$PROJECT" ]]; then flags+=(--project "$PROJECT"); fi
remote=$(git ls-remote origin refs/heads/dist)
if [[ -n "$remote" ]]; then
  git fetch origin refs/heads/dist
  git worktree add --detach out/snapshot FETCH_HEAD
  if [[ -d out/snapshot/v1 && ! -e out/snapshot/api ]]; then
    mkdir out/snapshot/api
    git -C out/snapshot mv v1 api/v1
  fi
  out/distributor verify-dist --out out/snapshot/api/v1
elif [[ "$ACTION" == bootstrap ]]; then
  git worktree add --detach out/snapshot HEAD
  git -C out/snapshot switch --orphan dist
  mkdir -p out/snapshot/api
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
unset DIST_SIGN_SEED
if [[ -z "$remote" && "$rc" != 0 ]]; then exit "$rc"; fi
out/distributor verify-dist --out out/snapshot/api/v1
# Public trust anchor for first contact. No signing material is exported.
printf '%s\n' "$DIST_PUBLIC_KEYS" > out/snapshot/publisher.pub
git -C out/snapshot add -- api/v1 publisher.pub
if [[ -d out/snapshot/api/v2 ]]; then
  git -C out/snapshot add -- api/v2
fi
if ! git -C out/snapshot diff --cached --quiet; then
  git -C out/snapshot -c user.name=publisher -c user.email=publisher@example.com commit -m 'Update verified catalog'
  git push origin "$(git -C out/snapshot rev-parse HEAD):refs/heads/dist"
  echo deploy=yes >> "$GITHUB_OUTPUT"
elif [[ "$ACTION" == republish || "$ACTION" == sync ]]; then
  echo deploy=yes >> "$GITHUB_OUTPUT"
else
  exit "$rc"
fi
push_flags=()
if [[ "$ACTION" != republish && "$ACTION" != sync ]]; then push_flags+=(--if-changed); fi
out/distributor push --out out/snapshot/api/v1 --project "$PROJECT" "${push_flags[@]}" || rc=1
exit "$rc"
