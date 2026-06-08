#!/usr/bin/env bash

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [[ -f ".env.mysql.local" ]]; then
  set -a
  # shellcheck disable=SC1091
  source ".env.mysql.local"
  set +a
fi

export TODO_STORE_BACKEND="${TODO_STORE_BACKEND:-mysql}"
export TODO_MYSQL_DRIVER="${TODO_MYSQL_DRIVER:-mysql}"

if [[ -z "${TODO_MYSQL_DSN:-}" ]]; then
  cat <<'EOF'
missing TODO_MYSQL_DSN

Create .env.mysql.local from .env.mysql.local.example and fill in your real MySQL DSN, for example:
  cp .env.mysql.local.example .env.mysql.local
  TODO_MYSQL_DSN='root:your-password@tcp(127.0.0.1:3306)/todo?parseTime=true'
EOF
  exit 1
fi

exec go run . serve
