#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "usage: scripts/release.sh <patch|minor|major|X.Y.Z|X.Y.Z-prerelease> [--dry-run] [--skip-build]" >&2
  exit 2
}

fail() {
  echo "release: $1" >&2
  exit 1
}

dry_run=false
skip_build=false
arg=""

for a in "$@"; do
  case "$a" in
    --dry-run) dry_run=true ;;
    --skip-build) skip_build=true ;;
    --*) usage ;;
    *)
      if [ -n "$arg" ]; then
        usage
      fi
      arg="$a"
      ;;
  esac
done
[ -n "$arg" ] || usage

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(git rev-parse --show-toplevel)" || fail "not inside a git repository"
cd "$repo_root"

explicit="$arg"
case "$explicit" in
  v[0-9]*) explicit="${explicit#v}" ;;
esac

is_bump=false
case "$explicit" in
  patch|minor|major) is_bump=true ;;
esac

if [ "$is_bump" = false ] && ! [[ "$explicit" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$ ]]; then
  usage
fi

git fetch --quiet origin || fail "cannot fetch origin"
git fetch --quiet --tags origin || fail "cannot fetch tags from origin"

head_sha="$(git rev-parse HEAD)"

tuple_gt() {
  local lhs_major lhs_minor lhs_patch rhs_major rhs_minor rhs_patch
  IFS=. read -r lhs_major lhs_minor lhs_patch <<< "$1"
  IFS=. read -r rhs_major rhs_minor rhs_patch <<< "$2"
  lhs_major=$((10#$lhs_major))
  lhs_minor=$((10#$lhs_minor))
  lhs_patch=$((10#$lhs_patch))
  rhs_major=$((10#$rhs_major))
  rhs_minor=$((10#$rhs_minor))
  rhs_patch=$((10#$rhs_patch))
  [ "$lhs_major" -gt "$rhs_major" ] && return 0
  [ "$lhs_major" -eq "$rhs_major" ] && [ "$lhs_minor" -gt "$rhs_minor" ] && return 0
  [ "$lhs_major" -eq "$rhs_major" ] && [ "$lhs_minor" -eq "$rhs_minor" ] && [ "$lhs_patch" -gt "$rhs_patch" ] && return 0
  return 1
}

scan_stable_tags() {
  local exclude_tag="$1" skip_at_head="$2"
  local best_tag="" best_major=0 best_minor=0 best_patch=0
  local t maj min pat
  while IFS= read -r t; do
    [ -n "$t" ] || continue
    if [[ "$t" =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
      maj=$((10#${BASH_REMATCH[1]}))
      min=$((10#${BASH_REMATCH[2]}))
      pat=$((10#${BASH_REMATCH[3]}))
    else
      continue
    fi
    [ "$t" = "$exclude_tag" ] && continue
    if [ "$skip_at_head" = 1 ] && [ "$(git rev-list -n 1 "$t")" = "$head_sha" ]; then
      continue
    fi
    if [ -z "$best_tag" ] || tuple_gt "$maj.$min.$pat" "$best_major.$best_minor.$best_patch"; then
      best_tag="$t"
      best_major="$maj"
      best_minor="$min"
      best_patch="$pat"
    fi
  done <<< "$(git tag --list)"
  [ -n "$best_tag" ] && printf '%s %s %s %s\n' "$best_major" "$best_minor" "$best_patch" "$best_tag"
  return 0
}

highest_stable_tag() { scan_stable_tags "" 0; }
highest_stable_tag_except() { scan_stable_tags "$1" 0; }
highest_stable_tag_not_at_head() { scan_stable_tags "" 1; }

read -r latest_major latest_minor latest_patch latest_stable <<< "$(highest_stable_tag)"

head_tag=""
head_major=0
head_minor=0
head_patch=0
for t in $(git tag --points-at HEAD); do
  if [[ "$t" =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
    maj=$((10#${BASH_REMATCH[1]}))
    min=$((10#${BASH_REMATCH[2]}))
    pat=$((10#${BASH_REMATCH[3]}))
  else
    continue
  fi
  if [ -z "$head_tag" ] || tuple_gt "$maj.$min.$pat" "$head_major.$head_minor.$head_patch"; then
    head_tag="$t"
    head_major="$maj"
    head_minor="$min"
    head_patch="$pat"
  fi
done

base_stable="$latest_stable"
base_major="$latest_major"
base_minor="$latest_minor"
base_patch="$latest_patch"
if [ -n "$head_tag" ] && [ "$head_tag" = "$latest_stable" ] \
  && [ -z "$(git ls-remote --tags origin "refs/tags/${head_tag}")" ]; then
  read -r base_major base_minor base_patch base_stable <<< "$(highest_stable_tag_not_at_head)"
fi

if [ "$is_bump" = true ]; then
  if [ -z "$base_stable" ]; then
    fail "no stable tag exists; an explicit version is required"
  fi
  target_major="$base_major"
  target_minor="$base_minor"
  target_patch="$base_patch"
  case "$arg" in
    patch) target_patch=$((target_patch + 1)) ;;
    minor)
      target_minor=$((target_minor + 1))
      target_patch=0
      ;;
    major)
      target_major=$((target_major + 1))
      target_minor=0
      target_patch=0
      ;;
  esac
  target_version="${target_major}.${target_minor}.${target_patch}"
else
  target_version="$explicit"
  IFS=. read -r target_major target_minor target_patch <<< "${explicit%%-*}"
  target_major=$((10#$target_major))
  target_minor=$((10#$target_minor))
  target_patch=$((10#$target_patch))
fi
tag="v${target_version}"

branch="$(git branch --show-current)"
[ "$branch" = "main" ] || fail "not on branch main; switch to main first"

[ -z "$(git status --porcelain)" ] || fail "working tree is dirty; commit or stash changes first"

git rev-parse --verify --quiet refs/remotes/origin/main >/dev/null || fail "origin/main is missing; fetch from origin first"

origin_sha="$(git rev-parse refs/remotes/origin/main)"
[ "$head_sha" = "$origin_sha" ] || fail "head does not match origin/main; push or pull first"

if [ -n "$(git ls-remote --tags origin "refs/tags/${tag}")" ]; then
  fail "${tag} is already released"
fi

read -r prev_major prev_minor prev_patch prev_tag <<< "$(highest_stable_tag_except "$tag")"
if [ -n "$prev_tag" ]; then
  tuple_gt "$target_major.$target_minor.$target_patch" "$prev_major.$prev_minor.$prev_patch" \
    || fail "version ${target_version} is not greater than the latest stable ${prev_tag}"
fi

resume=false
if git rev-parse -q --verify "refs/tags/${tag}" >/dev/null; then
  tagged_sha="$(git rev-list -n 1 "$tag")"
  if [ "$tagged_sha" != "$head_sha" ]; then
    fail "local tag ${tag} already exists at a different commit than head; resolve it manually"
  fi
  resume=true
fi

if [ "$dry_run" = true ]; then
  echo "tag: ${tag}"
  echo "latest stable: ${base_stable:-none}"
  echo "head: $(git rev-parse --short HEAD)"
  if [ "$resume" = true ]; then
    echo "resume: local tag ${tag} already exists at head"
  fi
  echo "dry-run: no tag created, nothing pushed"
  exit 0
fi

if [ "$skip_build" = false ]; then
  go build ./...
fi

if [ "$resume" = true ]; then
  echo "release: resuming; local tag ${tag} already exists at head, pushing it"
else
  git tag -a "$tag" -m "release ${tag}"
fi

current="$(bash "${script_dir}/version.sh")"
if [ "$current" != "$target_version" ]; then
  fail "version mismatch: scripts/version.sh printed ${current}, want ${target_version}; not pushing"
fi

git push origin "refs/tags/${tag}"

echo "tag: ${tag} pushed"
