#!/usr/bin/env bash
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
  echo "Please run as root (e.g. sudo bash deploy/systemd/install.sh)" >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

BIN_SRC=""
if [ -x "${REPO_ROOT}/bin/zetnix-linux-amd64" ] && [ "$(uname -m)" = "x86_64" ]; then
  BIN_SRC="${REPO_ROOT}/bin/zetnix-linux-amd64"
elif [ -x "${REPO_ROOT}/bin/zetnix" ]; then
  BIN_SRC="${REPO_ROOT}/bin/zetnix"
elif command -v go >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
  echo "Building Zetnix UI + binary from source..."
  make -C "${REPO_ROOT}" build
  BIN_SRC="${REPO_ROOT}/bin/zetnix"
else
  echo "No compiled binary found in bin/ and Go/Node.js are not installed." >&2
  echo "Either build bin/zetnix-linux-amd64 with 'make cross-linux' first, or install Go 1.26+ & Node.js 20+." >&2
  exit 1
fi

echo "Installing binary from ${BIN_SRC} -> /usr/local/bin/zetnix"
install -m 0755 "${BIN_SRC}" /usr/local/bin/zetnix

mkdir -p /etc/zetnix /var/lib/zetnix
chmod 0700 /etc/zetnix /var/lib/zetnix

if [ ! -f /etc/zetnix/zetnix.env ]; then
  GENERATED_PASS=""
  if command -v openssl >/dev/null 2>&1; then
    GENERATED_PASS="$(openssl rand -hex 16)"
  else
    GENERATED_PASS="$(tr -dc 'A-Za-z0-9' </dev/urandom | head -c 24 || true)"
  fi
  if [ -z "${GENERATED_PASS}" ]; then
    GENERATED_PASS="change-me-immediately"
  fi

  cp "${SCRIPT_DIR}/zetnix.env.example" /etc/zetnix/zetnix.env
  sed -i "s|replace-with-a-strong-password|${GENERATED_PASS}|" /etc/zetnix/zetnix.env
  chmod 0600 /etc/zetnix/zetnix.env
  CREATED_ENV=1
else
  echo "Keeping existing /etc/zetnix/zetnix.env"
  CREATED_ENV=0
fi

install -m 0644 "${SCRIPT_DIR}/zetnix.service" /etc/systemd/system/zetnix.service

systemctl daemon-reload
systemctl enable zetnix
systemctl restart zetnix

echo ""
echo "Zetnix systemd service is active:"
systemctl --no-pager -l status zetnix | head -n 12
echo ""
if [ "${CREATED_ENV}" -eq 1 ]; then
  echo "Generated initial config at /etc/zetnix/zetnix.env (chmod 600)."
  echo "Bootstrap login: admin / ${GENERATED_PASS}"
  echo "Update /etc/zetnix/zetnix.env if you want to change listen addr, kubeconfig, or password, then run:"
  echo "  sudo systemctl restart zetnix"
else
  echo "Service restarted using /etc/zetnix/zetnix.env."
fi
