#!/usr/bin/env bash
set -euo pipefail

# Run one scoped story through pstack on the host. OpenCode is the default
# driver; pass --claude when you want Claude Code. The agent owns branching,
# worktrees, commits, and the PR through pstack's playbooks.

usage() {
  cat >&2 <<'EOF'
Usage: scripts/run-task.sh [options] [<story-file>]

Options:
  --claude              Use Claude Code instead of OpenCode
  --opencode            Use OpenCode (default)
  --model <model>       Pass a model to the driver
  --effort <level>      Claude only: low, medium, high, xhigh, max
  --worktree            Let the driver start in a fresh git worktree
  --force               Skip the host tooling check
  -h, --help            Show this help

Examples:
  scripts/run-task.sh plan/stories/my-story.md
  scripts/run-task.sh my-story.md
  scripts/run-task.sh --claude --effort high my-story.md
  scripts/run-task.sh                    # interactive OpenCode session
EOF
}

DRIVER="opencode"
MODEL=""
EFFORT=""
USE_WORKTREE=0
FORCE=0

while [ "${1:-}" != "" ]; do
  case "$1" in
    --claude)   DRIVER="claude"; shift ;;
    --opencode) DRIVER="opencode"; shift ;;
    --model)    MODEL="${2:-}"; [ -n "$MODEL" ] || { echo "--model needs a value" >&2; exit 1; }; shift 2 ;;
    --effort)   EFFORT="${2:-}"; [ -n "$EFFORT" ] || { echo "--effort needs a value" >&2; exit 1; }; shift 2 ;;
    --worktree) USE_WORKTREE=1; shift ;;
    --force)    FORCE=1; shift ;;
    -h|--help)  usage; exit 0 ;;
    --*)        echo "Unknown option: $1" >&2; usage; exit 1 ;;
    *)          break ;;
  esac
done

if [ "$#" -gt 1 ]; then
  usage
  exit 1
fi

STORY_FILE=""
if [ "$#" -eq 1 ]; then
  INPUT="${1#./}"
  if [[ "$INPUT" == /* || "$INPUT" == plan/* || "$INPUT" == docs/* ]]; then
    STORY_FILE="$INPUT"
  else
    STORY_FILE="plan/stories/$INPUT"
  fi
  if [ ! -r "$STORY_FILE" ]; then
    echo "Error: '$STORY_FILE' is not a readable file" >&2
    exit 1
  fi
fi

if [ "$FORCE" = 0 ]; then
  if ! bash scripts/check-tooling.sh; then
    echo "Fix the missing tools, or rerun with --force to start anyway." >&2
    exit 1
  fi
fi

if [ -n "$STORY_FILE" ] && [ "$USE_WORKTREE" = 0 ]; then
  branch="$(git branch --show-current 2>/dev/null || true)"
  if [ "$branch" = "main" ]; then
    target="story/$(basename "$STORY_FILE" .md)"
    if git show-ref --verify --quiet "refs/heads/$target"; then
      git checkout "$target"
    else
      git checkout -b "$target"
    fi
  fi
fi

if [ -n "$STORY_FILE" ]; then
  prompt="Read AGENTS.md. Start with pstack's poteto-mode skill (pstack-poteto-mode in OpenCode, /pstack:poteto-mode in Claude) and let it choose the playbook. Complete the story described in ${STORY_FILE}. Before opening a PR, run the project playbook at .agents/playbooks/finish.md. If the story and the repo rules disagree, stop and say so."
else
  prompt="Read AGENTS.md. Start with pstack's poteto-mode skill and work from there."
fi

case "$DRIVER" in
  opencode)
    args=(run --auto)
    [ -n "$MODEL" ] && args+=(--model "$MODEL")
    if [ "$USE_WORKTREE" = 1 ]; then
      if [ -n "$STORY_FILE" ]; then
        args+=(--worktree="story-$(basename "$STORY_FILE" .md)")
      else
        args+=(--worktree)
      fi
    fi
    if [ -n "$STORY_FILE" ]; then
      opencode "${args[@]}" "$prompt"
    else
      opencode
    fi
    ;;
  claude)
    args=(--dangerously-skip-permissions)
    [ -n "$MODEL" ] && args+=(--model "$MODEL")
    [ -n "$EFFORT" ] && args+=(--effort "$EFFORT")
    if [ -n "$STORY_FILE" ]; then
      if [ "$USE_WORKTREE" = 1 ]; then
        claude --worktree="story-$(basename "$STORY_FILE" .md)" -p "${args[@]}" "$prompt"
      else
        claude -p "${args[@]}" "$prompt"
      fi
    else
      if [ "$USE_WORKTREE" = 1 ]; then
        claude --worktree "${args[@]}"
      else
        claude "${args[@]}"
      fi
    fi
    ;;
esac
