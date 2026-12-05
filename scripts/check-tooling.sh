#!/usr/bin/env bash
# Host tool check for datacow. This replaces the old devcontainer preflight:
# it verifies the tools the repo expects on PATH and prints install hints for
# anything missing. It never installs software.
#
#   make doctor
#   bash scripts/check-tooling.sh --strict   # warnings become failures
set -uo pipefail

STRICT=0
if [ "${1:-}" = "--strict" ]; then
  STRICT=1
fi

POSTGRES_HOST="${POSTGRES_HOST:-127.0.0.1}"
MYSQL_HOST="${MYSQL_HOST:-127.0.0.1}"

pass=0
missing=0
warned=0

ok() { printf '  \033[32m[ok]\033[0m   %s\n' "$1"; pass=$((pass + 1)); }
bad() { printf '  \033[31m[miss]\033[0m %-22s %s\n' "$1" "$2"; missing=$((missing + 1)); }
warn() { printf '  \033[33m[warn]\033[0m %-22s %s\n' "$1" "$2"; warned=$((warned + 1)); }

need() { # name, install hint, required (1/0)
  local name="$1" hint="$2" required="${3:-1}"
  if command -v "$name" >/dev/null 2>&1; then
    ok "$name"
  elif [ "$required" = 1 ]; then
    bad "$name" "$hint"
  else
    warn "$name" "$hint"
  fi
}

echo "==> Core"
need go "brew install go (1.26+)"
need gotestsum "go install gotest.tools/gotestsum@latest"
need staticcheck "go install honnef.co/go/tools/cmd/staticcheck@latest"
if command -v staticcheck >/dev/null 2>&1; then
  scver=$(staticcheck -version 2>/dev/null | sed -n 's/.*(v\([0-9][0-9.]*\)).*/\1/p')
  case "$scver" in
    0.[0-6].*) bad "staticcheck version" "v$scver is too old for Go 1.26; reinstall @latest" ;;
    "") : ;;
    *) ok "staticcheck v$scver" ;;
  esac
fi
need golangci-lint "brew install golangci-lint"
need gofumpt "go install mvdan.cc/gofumpt@latest"
need python3 "brew install python"
need docker "Docker Desktop or colima"
if command -v docker >/dev/null 2>&1; then
  if docker compose version >/dev/null 2>&1; then
    ok "docker compose"
  else
    bad "docker compose" "install Docker Compose v2"
  fi
fi
need psql "brew install postgresql@16"
need pg_isready "brew install postgresql@16"
need mysql "brew install mysql-client"
need mysqladmin "brew install mysql-client"
need gh "brew install gh, then gh auth login"

if ! command -v gh >/dev/null 2>&1; then
  :
elif gh auth status >/dev/null 2>&1; then
  ok "gh auth"
else
  bad "gh auth" "run: gh auth login"
fi

if command -v git >/dev/null 2>&1; then
  if git config --get user.name >/dev/null 2>&1 && git config --get user.email >/dev/null 2>&1; then
    ok "git identity"
  else
    warn "git identity" "set git config --global user.name and user.email"
  fi
fi

echo ""
echo "==> Agent driver"
need opencode "curl -fsSL https://opencode.ai/install | bash" 0
need claude "curl -fsSL https://claude.ai/install.sh | bash" 0
if ! command -v opencode >/dev/null 2>&1 && ! command -v claude >/dev/null 2>&1; then
  bad "agent driver" "install opencode (main) or claude (optional)"
fi

echo ""
echo "==> Optional dev tools"
need gopls "go install golang.org/x/tools/gopls@latest" 0
need dlv "go install github.com/go-delve/delve/cmd/dlv@latest" 0
need gomodifytags "go install github.com/fatih/gomodifytags@latest" 0
need expect "macOS ships it; otherwise brew install expect" 0
need uvx "brew install uv (or pipx install uv)" 0
need npx "install Node.js (for the context7 MCP)" 0

echo ""
echo "==> Databases"
if command -v pg_isready >/dev/null 2>&1; then
  if pg_isready -h "$POSTGRES_HOST" -p 5432 -U datacow -q >/dev/null 2>&1; then
    ok "postgres reachable"
  else
    warn "postgres reachable" "start: docker compose -f docker-compose.dev.yml up -d"
  fi
fi
if command -v mysqladmin >/dev/null 2>&1; then
  if MYSQL_PWD=datacow mysqladmin ping -h "$MYSQL_HOST" -u datacow --silent >/dev/null 2>&1; then
    ok "mysql reachable"
  else
    warn "mysql reachable" "start: docker compose -f docker-compose.dev.yml up -d"
  fi
fi

echo ""
if [ "$missing" -gt 0 ]; then
  echo "MISSING: $missing required tool(s). Install the hinted packages and rerun 'make doctor'."
  exit 1
fi
if [ "$warned" -gt 0 ] && [ "$STRICT" = 1 ]; then
  echo "STRICT: $warned warning(s). Rerun without --strict to allow optional gaps."
  exit 1
fi
echo "OK: $pass check(s) passed."
if [ "$warned" -gt 0 ]; then
  echo "$warned optional check(s) need attention; see the warnings above."
fi
if command -v go >/dev/null 2>&1; then
  echo "Note: 'go install' writes to $(go env GOPATH)/bin; keep that on PATH."
fi
