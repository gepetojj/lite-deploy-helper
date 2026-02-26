#!/usr/bin/env bash
set -euo pipefail

ACTION="${1:-install}"
REPO_URL="${REPO_URL:-https://github.com/gepetojj/lite-deploy-helper.git}"
BRANCH="${BRANCH:-main}"
SRC_DIR="${SRC_DIR:-/opt/ldh-src}"
BINARY_PATH="${BINARY_PATH:-/usr/local/bin/ldh}"
SERVICE_PATH="${SERVICE_PATH:-/etc/systemd/system/ldh.service}"
CONFIG_DIR="${CONFIG_DIR:-/etc/ldh}"
CONFIG_PATH="${CONFIG_PATH:-/etc/ldh/config.json}"

require_root() {
  if [[ "$(id -u)" -ne 0 ]]; then
    echo "this script must run as root (sudo)"
    exit 1
  fi
}

ensure_deps() {
  command -v git >/dev/null || { echo "git not found"; exit 1; }
  command -v go >/dev/null || { echo "go not found"; exit 1; }
  command -v systemctl >/dev/null || { echo "systemctl not found"; exit 1; }
}

clone_or_update_repo() {
  mkdir -p "$(dirname "$SRC_DIR")"
  if [[ -d "$SRC_DIR/.git" ]]; then
    git -C "$SRC_DIR" remote set-url origin "$REPO_URL"
    git -C "$SRC_DIR" fetch --all --prune
    git -C "$SRC_DIR" checkout "$BRANCH"
    git -C "$SRC_DIR" reset --hard "origin/$BRANCH"
  else
    rm -rf "$SRC_DIR"
    git clone --branch "$BRANCH" "$REPO_URL" "$SRC_DIR"
  fi
}

install_binary() {
  echo "building ldh binary..."
  (cd "$SRC_DIR" && CGO_ENABLED=0 go build -o "$BINARY_PATH" ./cmd/ldh)
  chmod +x "$BINARY_PATH"
}

install_service() {
  cp "$SRC_DIR/systemd/ldh.service" "$SERVICE_PATH"
  systemctl daemon-reload
  systemctl enable ldh.service
}

ensure_config() {
  mkdir -p "$CONFIG_DIR"
  if [[ ! -f "$CONFIG_PATH" ]]; then
    cp "$SRC_DIR/examples/config.json" "$CONFIG_PATH"
    chmod 600 "$CONFIG_PATH"
    echo "config created at $CONFIG_PATH (edit this file before production)"
  else
    echo "config already exists at $CONFIG_PATH (preserved)"
  fi
}

restart_service() {
  systemctl restart ldh.service
  systemctl --no-pager --full status ldh.service || true
}

install_flow() {
  clone_or_update_repo
  install_binary
  install_service
  ensure_config
  restart_service
}

update_flow() {
  clone_or_update_repo
  install_binary
  install_service
  restart_service
}

reinstall_flow() {
  systemctl stop ldh.service || true
  clone_or_update_repo
  install_binary
  install_service
  ensure_config
  restart_service
}

# Se não estamos rodando a partir do repo (ex: curl | bash), atualiza o repo e
# reexecuta o script de lá para garantir que usamos a versão mais recente.
ensure_running_from_repo() {
  case "$ACTION" in
    install|update|reinstall)
      ;;
    *)
      return
      ;;
  esac

  if [[ "${LDH_RUN_FROM_REPO:-}" == "1" ]]; then
    return
  fi

  clone_or_update_repo
  if [[ ! -f "$SRC_DIR/scripts/install.sh" ]]; then
    echo "error: install.sh not found in repo at $SRC_DIR"
    exit 1
  fi
  echo "reexecuting from updated repo..."
  exec env LDH_RUN_FROM_REPO=1 REPO_URL="$REPO_URL" BRANCH="$BRANCH" SRC_DIR="$SRC_DIR" \
    BINARY_PATH="$BINARY_PATH" SERVICE_PATH="$SERVICE_PATH" CONFIG_DIR="$CONFIG_DIR" \
    CONFIG_PATH="$CONFIG_PATH" "$SRC_DIR/scripts/install.sh" "$ACTION"
}

main() {
  require_root
  ensure_deps
  ensure_running_from_repo

  case "$ACTION" in
    install)
      install_flow
      ;;
    update)
      update_flow
      ;;
    reinstall)
      reinstall_flow
      ;;
    *)
      echo "usage: $0 [install|update|reinstall]"
      exit 1
      ;;
  esac

  echo "ldh installed successfully."
  echo "commands:"
  echo "  ldh validate-config --config $CONFIG_PATH"
  echo "  journalctl -u ldh.service -f"
}

main "$@"
