#!/usr/bin/env bash
set -euo pipefail

usage() {
    printf '用法: %s X.Y.Z [--dry-run]\n' "${0##*/}"
}

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    usage
    exit 0
fi

version=${1:-}
version_pattern='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
if [[ ! $version =~ $version_pattern || $# -gt 2 || ( $# -eq 2 && $2 != --dry-run ) ]]; then
    usage >&2
    exit 2
fi

cd "$(git rev-parse --show-toplevel)"
[[ $(git branch --show-current) == main ]] || fail '请在 main 分支发布。'
[[ -z $(git status --porcelain) ]] || fail '请先提交或移开工作区改动。'

manifest=client/nsgo.yaml
current=$(sed -n 's/^version: //p' "$manifest")
[[ $current =~ $version_pattern ]] || fail '客户端版本号无效。'
tag=v$version

# Compare decimal components by their lengths first, without shell integer overflow.
IFS=. read -r -a old_parts <<< "$current"
IFS=. read -r -a new_parts <<< "$version"
for i in 0 1 2; do
    old=${old_parts[i]}
    new=${new_parts[i]}
    if [[ $new == "$old" ]]; then
        continue
    fi
    if (( ${#new} < ${#old} )) || { (( ${#new} == ${#old} )) && [[ $new < $old ]]; }; then
        fail "发布版本必须大于或等于当前版本 $current。"
    fi
    break
done

if git show-ref --verify --quiet "refs/tags/$tag"; then
    [[ $(git rev-parse "$tag^{commit}") == "$(git rev-parse HEAD)" && $version == "$current" ]] ||
        fail "本地标签 $tag 已指向其他版本。"
fi

printf '客户端版本 %s → %s，发布标签 %s\n' "$current" "$version" "$tag"
if [[ ${2:-} == --dry-run ]]; then
    printf '预演完成。正式执行会检查 origin/main，并原子推送 main 与标签。\n'
    exit 0
fi

git fetch --no-tags origin main
git merge-base --is-ancestor FETCH_HEAD HEAD || fail '本地 main 落后于 origin/main，请先同步。'
remote_tag=$(git ls-remote --tags origin "refs/tags/$tag")
if [[ -n $remote_tag ]]; then
    fail "远端标签 $tag 已存在。构建失败时请在 GitHub Actions 重试对应运行。"
fi

if [[ $current != "$version" ]]; then
    # Use a backup suffix compatible with BSD and GNU sed.
    sed -i.bak "s/^version: .*/version: $version/" "$manifest"
    unlink "$manifest.bak"
    git commit -m "chore: release $tag" -- "$manifest"
fi

if ! git show-ref --verify --quiet "refs/tags/$tag"; then
    git tag -a "$tag" -m "PDF Workbench $tag"
fi

git push --atomic origin HEAD:refs/heads/main "refs/tags/$tag"
printf '已推送 %s，GitHub Actions 将构建和发布正式包。\n' "$tag"
