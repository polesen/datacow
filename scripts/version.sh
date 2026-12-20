#!/usr/bin/env bash
set -euo pipefail

fallback() {
  echo dev
  exit 0
}

tag="$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null)" || fallback
if ! [[ "$tag" =~ ^v?([0-9]+)\.([0-9]+)\.([0-9]+)(-([0-9A-Za-z.-]+))?$ ]]; then
  fallback
fi

major="${BASH_REMATCH[1]}"
minor="${BASH_REMATCH[2]}"
patch="${BASH_REMATCH[3]}"
suffix="${BASH_REMATCH[4]:-}"

if git describe --tags --abbrev=0 --exact-match --match 'v[0-9]*.[0-9]*.[0-9]*' >/dev/null 2>&1; then
  echo "${major}.${minor}.${patch}${suffix}"
elif [ -n "$suffix" ]; then
  echo "${major}.${minor}.${patch}-dev"
else
  echo "${major}.$((10#$minor + 1)).0-dev"
fi
