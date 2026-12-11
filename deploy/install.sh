#!/usr/bin/env bash
# Installs or upgrades KAPSORA from a verified customer-test release.
# Layout: /opt/kapsora/bin (binaries), /opt/kapsora/web (static apps), /etc/kapsora (env),
# /var/lib/kapsora (state). Run as root. Idempotent; re-run for every release.
#
#   sudo deploy/install.sh /path/to/kapsora-customer-test-<version>.tar.gz [--no-restart] [--sha256 HEX | --sha256-file PATH]
#
# Upgrade order (ADR-016, forward-only): stop api/worker/scheduler → migrate → start.
set -euo pipefail

ARCHIVE="${1:-}"
[[ -n "$ARCHIVE" && -f "$ARCHIVE" ]] || { echo "usage: $0 <archive.tar.gz> [--no-restart] [--sha256 HEX | --sha256-file PATH]" >&2; exit 1; }
shift
NO_RESTART=0
CHECKSUM_ARGS=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --no-restart) NO_RESTART=1; shift ;;
    --sha256|--sha256-file)
      [[ $# -ge 2 && ${#CHECKSUM_ARGS[@]} -eq 0 ]] || { echo "invalid checksum options" >&2; exit 1; }
      CHECKSUM_ARGS=("$1" "$2"); shift 2 ;;
    *) echo "unknown option: $1" >&2; exit 1 ;;
  esac
done
[[ "$(id -u)" -eq 0 ]] || { echo "run as root" >&2; exit 1; }

HERE="$(cd "$(dirname "$0")" && pwd)"
PREFIX=/opt/kapsora
ETC=/etc/kapsora
STATE=/var/lib/kapsora
UNITS=(kapsora-migrate kapsora-api kapsora-worker kapsora-scheduler)
PREPARE_OWNED=0
cleanup() {
  if [[ "$PREPARE_OWNED" -eq 1 ]]; then
    for bin in api worker scheduler migrate seed keygen; do rm -f -- "$PREFIX/bin/$bin.new"; done
    for app in backoffice provider member; do rm -rf -- "$PREFIX/web/$app.new"; done
    for u in "${UNITS[@]}"; do rm -f -- "/etc/systemd/system/$u.service.new"; done
  fi
  rm -rf -- "$STAGE"
}

# Verify the complete archive before changing accounts, files, or services.
# The verifier copies the archive once into private storage; extraction uses
# those pinned bytes after checksum and manifest validation.
STAGE="$(mktemp -d)"
trap cleanup EXIT
python3 "$HERE/verify_customer_test_release.py" "$ARCHIVE" --stage "$STAGE" "${CHECKSUM_ARGS[@]}"

for path in /opt /etc /var /var/lib /etc/systemd "$PREFIX" "$PREFIX/bin" "$PREFIX/web" "$ETC" "$STATE" /etc/systemd/system; do
  [[ ! -L "$path" ]] || { echo "symlink destination refused: $path" >&2; exit 1; }
done
for bin in api worker scheduler migrate seed keygen; do
  [[ ! -L "$PREFIX/bin/$bin" && ! -e "$PREFIX/bin/$bin.new" && ! -L "$PREFIX/bin/$bin.new" ]] || { echo "unsafe binary destination: $bin" >&2; exit 1; }
  [[ ! -e "$PREFIX/bin/$bin" || -f "$PREFIX/bin/$bin" ]] || { echo "binary destination is not a file: $bin" >&2; exit 1; }
done
for app in backoffice provider member; do
  [[ ! -L "$PREFIX/web/$app" && ! -e "$PREFIX/web/$app.new" && ! -L "$PREFIX/web/$app.new" && ! -e "$PREFIX/web/$app.old" && ! -L "$PREFIX/web/$app.old" ]] || { echo "unsafe web destination: $app" >&2; exit 1; }
  [[ ! -e "$PREFIX/web/$app" || -d "$PREFIX/web/$app" ]] || { echo "web destination is not a directory: $app" >&2; exit 1; }
  if [[ -d "$PREFIX/web/$app" ]] && find "$PREFIX/web/$app" -type l -print -quit | grep -q .; then
    echo "symlink inside web destination: $app" >&2; exit 1
  fi
done
for u in "${UNITS[@]}"; do
  [[ ! -L "/etc/systemd/system/$u.service" && ! -e "/etc/systemd/system/$u.service.new" && ! -L "/etc/systemd/system/$u.service.new" ]] || { echo "unsafe unit destination: $u" >&2; exit 1; }
  [[ ! -e "/etc/systemd/system/$u.service" || -f "/etc/systemd/system/$u.service" ]] || { echo "unit destination is not a file: $u" >&2; exit 1; }
done
for env in api.env migrate.env; do
  [[ ! -L "$ETC/$env" ]] || { echo "symlink configuration refused: $env" >&2; exit 1; }
done

echo "==> user and directories"
id -u kapsora >/dev/null 2>&1 || useradd --system --home-dir "$STATE" --shell /usr/sbin/nologin kapsora
install -d -m 0755 "$PREFIX" "$PREFIX/bin" "$PREFIX/web"
install -d -m 0750 -o root -g kapsora "$ETC"
install -d -m 0750 -o kapsora -g kapsora "$STATE"

echo "==> prepare verified release"
PREPARE_OWNED=1
for bin in api worker scheduler migrate seed keygen; do
  install -m 0755 -o root -g root "$STAGE/bin/$bin" "$PREFIX/bin/$bin.new"
done
for app in backoffice provider member; do
  cp -a "$STAGE/web/$app" "$PREFIX/web/$app.new"
done
for u in "${UNITS[@]}"; do
  install -m 0644 "$STAGE/deploy/systemd/$u.service" "/etc/systemd/system/$u.service.new"
done

if [[ $NO_RESTART -eq 0 ]]; then
  echo "==> stop services before replacing binaries"
  for service in kapsora-api kapsora-worker kapsora-scheduler; do
    load_state="$(systemctl show -p LoadState --value "$service")"
    if [[ "$load_state" != "not-found" ]]; then
      systemctl stop "$service"
    fi
  done
fi

echo "==> install verified release"
for bin in api worker scheduler migrate seed keygen; do
  mv -f "$PREFIX/bin/$bin.new" "$PREFIX/bin/$bin"
done
for app in backoffice provider member; do
  if [[ -e "$PREFIX/web/$app" ]]; then
    mv "$PREFIX/web/$app" "$PREFIX/web/$app.old"
  fi
  mv "$PREFIX/web/$app.new" "$PREFIX/web/$app"
  if [[ -d "$PREFIX/web/$app.old" ]]; then rm -rf -- "$PREFIX/web/$app.old"; fi
done
for u in "${UNITS[@]}"; do
  mv -f "/etc/systemd/system/$u.service.new" "/etc/systemd/system/$u.service"
done

echo "==> configuration"
if [[ ! -f "$ETC/api.env" ]]; then
  cat >"$ETC/api.env" <<'EOF'
# KAPSORA runtime configuration (read by the systemd units). Keep 0640 root:kapsora.
KAPSORA_ENV=production
KAPSORA_LOG_LEVEL=info
KAPSORA_HTTP_ADDR=127.0.0.1:8080
# Enable only when this listener is reachable solely through the local proxy.
# Empty by default; for the shipped local nginx/Caddy proxy set 127.0.0.1/32,::1/128.
KAPSORA_TRUSTED_PROXY_CIDRS=
KAPSORA_DB_MAX_CONNS=20
KAPSORA_DATABASE_URL=postgres://kapsora_app:CHANGE_ME@127.0.0.1:5432/kapsora?sslmode=disable
KAPSORA_LOCAL_MASTER_KEY=CHANGE_ME_run_keygen
KAPSORA_COOKIE_SIGNING_KEY=CHANGE_ME_run_keygen
KAPSORA_COOKIE_SECURE=true
KAPSORA_SESSION_IDLE_MINUTES=30
KAPSORA_SESSION_ABSOLUTE_HOURS=8
KAPSORA_STEP_UP_MINUTES=10
EOF
  chmod 0640 "$ETC/api.env"; chown root:kapsora "$ETC/api.env"
  echo "    wrote $ETC/api.env — fill the CHANGE_ME values ($PREFIX/bin/keygen prints keys)"
fi
if [[ ! -f "$ETC/migrate.env" ]]; then
  cat >"$ETC/migrate.env" <<'EOF'
# Owner role for migrations only (kapsora-migrate.service). Keep 0640 root:kapsora.
KAPSORA_DATABASE_URL=postgres://kapsora_owner:CHANGE_ME@127.0.0.1:5432/kapsora?sslmode=disable
EOF
  chmod 0640 "$ETC/migrate.env"; chown root:kapsora "$ETC/migrate.env"
  echo "    wrote $ETC/migrate.env — fill the CHANGE_ME value"
fi

echo "==> systemd units"
if [[ $NO_RESTART -eq 0 ]]; then
  systemctl daemon-reload
  systemd-analyze verify /etc/systemd/system/kapsora-*.service
fi

if grep -q CHANGE_ME "$ETC/api.env" "$ETC/migrate.env"; then
  echo "!! $ETC/*.env still contain CHANGE_ME; finish the configuration, then:"
  echo "   systemctl enable --now kapsora-migrate kapsora-api kapsora-worker kapsora-scheduler"
  exit 0
fi

if [[ $NO_RESTART -eq 1 ]]; then
  echo "==> installed; services not restarted (--no-restart)"
  exit 0
fi

echo "==> upgrade: stop → migrate → start"
systemctl start kapsora-migrate
systemctl enable --now kapsora-api kapsora-worker kapsora-scheduler
sleep 2
if curl -fsS http://127.0.0.1:8080/health/ready >/dev/null; then
  echo "==> KAPSORA API ready"
else
  echo "!! API not ready; journalctl -u kapsora-api -n 100" >&2
  exit 1
fi
