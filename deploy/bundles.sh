#!/usr/bin/env bash
set -euo pipefail
# Executed in the serialized publisher job, without the signing seed.
tag=dist-bundles-v1
root=out/snapshot/api/v1
out/distributor verify-dist --out "$root" >out/bundle-index.json
jq -r --arg project "$PROJECT" '.projects[] | select(.id == $project and .enabled and .latest) | [.id,.latest.sha256] | @tsv' out/bundle-index.json >out/bundle-list
[[ -s out/bundle-list ]] || exit 0
if ! gh release view "$tag" --json assets --jq '.assets[] | select(.state=="uploaded") | .name' >out/bundle-assets; then
  gh release create "$tag" --prerelease --latest=false --target "$(git rev-parse HEAD)" \
    --title 'Distributor · 节点同步包' --notes '节点自动同步使用。请通过官网获取当前版本，节点会核对签名和每个文件的摘要。'
  : >out/bundle-assets
fi
while IFS=$'\t' read -r project hash; do
  [[ "$project" =~ ^[a-z][a-z0-9-]{0,47}$ && "$hash" =~ ^[a-f0-9]{64}$ ]] || exit 1
  asset="$project-$hash.zip"
  if grep -Fxq "$asset" out/bundle-assets; then continue; fi
  out/distributor bundle --out "$root" --project "$project" --archive "out/$asset"
  sha256sum "out/$asset"
  gh release upload "$tag" "out/$asset"
done <out/bundle-list
