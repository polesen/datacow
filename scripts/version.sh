#!/usr/bin/env bash
set -euo pipefail

fallback() {
  echo dev
  exit 0
}

tag="$(git describe --tags --abbrev=0 2>/dev/null)" || fallback
if ! [[ "$tag" =~ ^v?([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
  fallback
fi

major="${BASH_REMATCH[1]}"
minor="${BASH_REMATCH[2]}"
patch="${BASH_REMATCH[3]}"

if git describe --tags --abbrev=0 --exact-match >/dev/null 2>&1; then
  echo "${major}.${minor}.${patch}"
else
  echo "${major}.$((10#$minor + 1)).0-dev"
fi
