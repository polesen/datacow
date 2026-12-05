#!/usr/bin/env bash
# Report whether the pstack commit pinned in opencode.jsonc is behind upstream.
# Read-only: it never edits the pin. An update is a PR that changes the SHA.
set -euo pipefail

CONFIG="${1:-opencode.jsonc}"
REPO="https://github.com/michael-denyer/pstack-claude.git"
BRANCH="main"

pinned=$(sed -n 's/.*pstack-claude#\([0-9a-f]\{40\}\).*/\1/p' "$CONFIG" | head -1)
if [ -z "$pinned" ]; then
  echo "pstack: no full 40-character commit is pinned in $CONFIG." >&2
  echo "        Pin one before relying on this check." >&2
  exit 1
fi

if ! remote=$(git ls-remote "$REPO" "refs/heads/$BRANCH" 2>/dev/null | awk '{print $1}'); then
  echo "pstack: could not read upstream $BRANCH; skipping the update check."
  exit 0
fi
if [ -z "$remote" ]; then
  echo "pstack: could not read upstream $BRANCH; skipping the update check."
  exit 0
fi

if [ "$pinned" = "$remote" ]; then
  echo "pstack: pinned ${pinned:0:7} is the current $BRANCH commit."
  exit 0
fi

echo "pstack: pinned ${pinned:0:7}; upstream $BRANCH is ${remote:0:7}."
echo "An update is available. Review the upstream diff, then change the SHA in"
echo "$CONFIG in a PR, and update the Claude plugin in the same PR."
