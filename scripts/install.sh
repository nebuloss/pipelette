#!/bin/sh
# pipelette: install / update (the same command does both)
#
# Installs pipelette as a service and starts it. One static binary; its
# admin UI is inside it.
#
# Usage, as root (a minimal Alpine has wget but not curl):
#   wget -qO- https://raw.githubusercontent.com/nebuloss/pipelette/main/scripts/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/nebuloss/pipelette/main/scripts/install.sh | sh
#
# Pin a version, or choose the admin address and password on a first
# install:
#   ... | VERSION=v0.1.0 ADMIN_LISTEN=10.0.50.30:8080 ADMIN_PASSWORD=secret sh
#
# Install a binary built elsewhere instead of a release (scripts/deploy.sh
# does this):
#   BINARY_FILE=/tmp/pipelette BINARY_SHA256=<sum> sh install.sh
#
# An update checks the new binary runs before touching anything, snapshots
# the state directory, and puts the previous binary and state back if the
# new version does not come up.
#
# Systems: Alpine Linux (OpenRC), Debian/Ubuntu (systemd).
#
# Layout: settings, output, a platform layer holding every Alpine/Debian
# difference, the steps, and main() at the bottom, which reads as the list
# of what this script does.

set -eu

PATH="/usr/local/bin:/usr/sbin:/sbin:$PATH"
export PATH


# === Settings, all overridable from the environment ==========================

BIN_DIR="${BIN_DIR:-/usr/local/bin}"
STATE_DIR="${STATE_DIR:-/var/lib/pipelette}"
CONFIG_DIR="${CONFIG_DIR:-/etc/pipelette}"
CONFIG_FILE="${CONFIG_FILE:-$CONFIG_DIR/pipelette.yaml}"
SERVICE_NAME="${SERVICE_NAME:-pipelette}"
SERVICE_USER="${SERVICE_USER:-pipelette}"
GH_REPO="${GH_REPO:-nebuloss/pipelette}"
GH_API="${GH_API:-https://api.github.com}"
GH_DL="${GH_DL:-https://github.com}"
VERSION="${VERSION:-}"                     # install this tag instead of the newest
# First install only (an existing configuration is never rewritten): where
# the admin UI listens, and its password (generated and shown once if empty).
# It is plain HTTP: give it the container's address on a network you trust.
ADMIN_LISTEN="${ADMIN_LISTEN:-0.0.0.0:8080}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:-}"
BINARY_FILE="${BINARY_FILE:-}"             # a local binary instead of a release
BINARY_SHA256="${BINARY_SHA256:-}"         # its expected digest
BACKUPS_KEPT="${BACKUPS_KEPT:-5}"          # state snapshots kept; 0 takes none
BOOT_TIMEOUT="${BOOT_TIMEOUT:-30}"         # seconds for the new version to answer
QUIET="${QUIET:-0}"                        # 1 drops the progress dots

BINARY="$BIN_DIR/pipelette"
LOG_FILE="/var/log/${SERVICE_NAME}.log"
GENERATED_PASSWORD=""


# === Output ==================================================================

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
  GREEN='\033[0;32m'; YELLOW='\033[1;33m'; RED='\033[0;31m'
  BOLD='\033[1m'; DIM='\033[2m'; NC='\033[0m'
else
  GREEN=''; YELLOW=''; RED=''; BOLD=''; DIM=''; NC=''
fi

info() { printf "${GREEN}[+]${NC} %s\n" "$*"; }
warn() { printf "${YELLOW}[!]${NC} %s\n" "$*"; }
fail() { printf "${RED}[x]${NC} %s\n" "$*"; }
step() { printf "${DIM}    %s${NC}\n" "$*"; }
die()  { fail "$*"; exit 1; }

tick()    { [ "$QUIET" = "1" ] || printf '.'; }
endline() { [ "$QUIET" = "1" ] || printf '\n'; }

dump_logs() {
  printf '\n'
  warn "last log lines:"
  service_tail
}


# === Platform ================================================================
#
# The only place Alpine and Debian differ.

detect_platform() {
  if [ -f /etc/alpine-release ]; then
    OS=alpine
  elif [ -f /etc/debian_version ]; then
    OS=debian
  else
    die "unsupported system (needs Alpine or Debian/Ubuntu)"
  fi
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)  ASSET=pipelette-linux-amd64 ;;
    aarch64|arm64) ASSET=pipelette-linux-arm64 ;;
    *) die "no build for $(uname -m): amd64 and arm64 are published" ;;
  esac
}

pkg_install() {
  case "$OS" in
    alpine)
      apk update -q >/dev/null 2>&1 || true
      apk add --no-cache "$@" >/dev/null || warn "apk reported an error"
      ;;
    debian)
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq >/dev/null 2>&1 || true
      apt-get install -y -qq "$@" >/dev/null || warn "apt reported an error"
      ;;
  esac
}

create_system_user() {
  case "$OS" in
    alpine)
      addgroup -S "$SERVICE_USER" >/dev/null 2>&1 || true
      adduser -S -D -H -s /sbin/nologin -G "$SERVICE_USER" "$SERVICE_USER" >/dev/null 2>&1 || true
      ;;
    debian)
      useradd --system --user-group --no-create-home --shell /usr/sbin/nologin \
        "$SERVICE_USER" >/dev/null 2>&1 || true
      ;;
  esac
}

run_as_service() {
  su -s /bin/sh "$SERVICE_USER" -c "$*"
}

service_stop() {
  case "$OS" in
    alpine) rc-service "$SERVICE_NAME" stop >/dev/null 2>&1 || true ;;
    debian) systemctl stop "$SERVICE_NAME" 2>/dev/null || true ;;
  esac
}

service_start() {
  case "$OS" in
    alpine) rc-service "$SERVICE_NAME" start >/dev/null 2>&1 ;;
    debian) systemctl start "$SERVICE_NAME" ;;
  esac
}

service_running() {
  case "$OS" in
    alpine) rc-service "$SERVICE_NAME" status >/dev/null 2>&1 ;;
    debian) systemctl is-active --quiet "$SERVICE_NAME" ;;
  esac
}

service_tail() {
  case "$OS" in
    alpine) tail -25 "$LOG_FILE" 2>/dev/null || true ;;
    debian) journalctl -u "$SERVICE_NAME" -n 25 --no-pager 2>/dev/null || true ;;
  esac
}

service_hints() {
  case "$OS" in
    alpine)
      step "logs:    tail -f $LOG_FILE"
      step "restart: rc-service $SERVICE_NAME restart"
      ;;
    debian)
      step "logs:    journalctl -u $SERVICE_NAME -f"
      step "restart: systemctl restart $SERVICE_NAME"
      ;;
  esac
}

service_install() {
  case "$OS" in
    alpine) write_openrc_service ;;
    debian) write_systemd_service ;;
  esac
}

# Nothing else rotates the OpenRC log file.
write_logrotate() {
  [ -d /etc/logrotate.d ] || return 0
  cat > "/etc/logrotate.d/$SERVICE_NAME" <<EOF
$LOG_FILE {
  weekly
  maxsize 32M
  rotate 8
  compress
  delaycompress
  missingok
  notifempty
  copytruncate
  su root root
  create 640 $SERVICE_USER root
}
EOF
}

write_openrc_service() {
  info "Installing the OpenRC service"
  # The log is opened after privileges are dropped: it must exist and be
  # the service's. Created only if absent, so an update keeps it.
  [ -f "$LOG_FILE" ] || : > "$LOG_FILE"
  chown "$SERVICE_USER" "$LOG_FILE"
  chmod 640 "$LOG_FILE"
  write_logrotate

  cat > "/etc/init.d/$SERVICE_NAME" <<EOF
#!/sbin/openrc-run
name="$SERVICE_NAME"
description="pipelette - multi-protocol terminal test server"
command="$BINARY"
command_args="run -config $CONFIG_FILE -state $STATE_DIR"
command_user="$SERVICE_USER:$SERVICE_USER"
directory="$STATE_DIR"
pidfile="/run/\$RC_SVCNAME.pid"
output_log="$LOG_FILE"
error_log="$LOG_FILE"
umask=0077

# Never root: the service user, with only the right to bind ports below
# 1024 (22, 23, the small services), as an ambient capability.
capabilities="^cap_net_bind_service"
no_new_privs="yes"

# Supervised: a crash is a five-second gap, not an outage.
supervisor="supervise-daemon"
respawn_delay=5
respawn_max=10
respawn_period=1800
retry="TERM/10/KILL/5"

# No check-config here: start_pre runs as root, and opening the database
# as root would leave it root's. run validates everything before serving.
start_pre() {
	checkpath -d -m 0700 -o $SERVICE_USER:$SERVICE_USER "$STATE_DIR"
}

depend() { need net; after firewall; }
EOF
  chmod +x "/etc/init.d/$SERVICE_NAME"
  rc-update add "$SERVICE_NAME" default >/dev/null 2>&1 || true
}

# The same unit as deploy/pipelette.service, with this install's paths.
write_systemd_service() {
  info "Installing the systemd service"
  cat > "/etc/systemd/system/$SERVICE_NAME.service" <<EOF
[Unit]
Description=pipelette multi-protocol terminal test server
Documentation=https://github.com/$GH_REPO
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStartPre=$BINARY check-config -config $CONFIG_FILE -state $STATE_DIR
ExecStart=$BINARY run -config $CONFIG_FILE -state $STATE_DIR
Restart=on-failure
RestartSec=2s
User=$SERVICE_USER
Group=$SERVICE_USER
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ReadWritePaths=$STATE_DIR
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
SystemCallFilter=~@privileged @resources
UMask=0077

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable "$SERVICE_NAME" >/dev/null 2>&1 || true
}


# === Steps ===================================================================

require_root() {
  [ "$(id -u)" -eq 0 ] || die "must be run as root"
  detect_platform
  info "System detected: $OS"
}

missing_tools() {
  out=""
  [ -n "$BINARY_FILE" ] || { command -v curl >/dev/null 2>&1 || out="$out curl"; }
  command -v sha256sum >/dev/null 2>&1 || out="$out coreutils"
  printf '%s' "$out"
}

ensure_tools() {
  missing="$(missing_tools)"
  [ -n "$missing" ] || return 0
  info "Installing:$missing"
  # shellcheck disable=SC2086
  pkg_install ca-certificates $missing
  [ -z "$(missing_tools)" ] || die "still missing after install:$(missing_tools)"
}

resolve_release_tag() {
  if [ -n "$VERSION" ]; then
    printf '%s' "$VERSION"
    return 0
  fi
  curl -fsSL "${GH_API}/repos/${GH_REPO}/releases/latest" |
    sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -1
}

# A download is checked against the release's SHA256SUMS: a mismatch is
# fatal, a release without the file only warned about.
verify_download() {
  file="$1"; name="$2"; tag="$3"
  sums="$(curl -fsSL "${GH_DL}/${GH_REPO}/releases/download/${tag}/SHA256SUMS" 2>/dev/null)" || sums=""
  if [ -z "$sums" ]; then
    warn "no SHA256SUMS in $tag: cannot verify $name"
    return 0
  fi
  want="$(printf '%s\n' "$sums" | awk -v n="$name" '$2 == n || $2 == "*"n {print $1; exit}')"
  [ -n "$want" ] || { warn "$name is not listed in SHA256SUMS"; return 0; }
  got="$(sha256sum "$file" | awk '{print $1}')"
  if [ "$got" != "$want" ]; then
    rm -f "$file"
    die "$name does not match its published checksum: refusing to install it"
  fi
  info "Checksum verified"
}

# "pipelette v0.1.0" -> v0.1.0; empty when the binary does not run here,
# which makes it the pre-flight check too.
binary_version() {
  [ -x "$1" ] || return 0
  "$1" version 2>/dev/null | awk '$1 == "pipelette" {print $2; exit}'
}

# Fetch the new binary into a temporary directory and prove it runs,
# touching nothing that serves. Sets NEW_BIN, NEW_VERSION, BEFORE.
fetch_binary() {
  BEFORE="$(binary_version "$BINARY")"
  NEW_DIR="$(mktemp -d)"
  NEW_BIN="$NEW_DIR/pipelette"
  if [ -n "$BINARY_FILE" ]; then
    [ -f "$BINARY_FILE" ] || die "BINARY_FILE=$BINARY_FILE does not exist"
    cp "$BINARY_FILE" "$NEW_BIN"
    if [ -n "$BINARY_SHA256" ]; then
      got="$(sha256sum "$NEW_BIN" | awk '{print $1}')"
      [ "$got" = "$BINARY_SHA256" ] || die "$BINARY_FILE does not match BINARY_SHA256: refusing to install it"
      info "Checksum verified"
    fi
    label="$BINARY_FILE"
  else
    tag="$(resolve_release_tag)"
    [ -n "$tag" ] || die "could not find the latest release of $GH_REPO"
    step "$(uname -m) -> $ASSET $tag"
    url="${GH_DL}/${GH_REPO}/releases/download/${tag}/${ASSET}"
    curl -fsSL "$url" -o "$NEW_BIN" || { rm -rf "$NEW_DIR"; die "download failed: $url"; }
    verify_download "$NEW_BIN" "$ASSET" "$tag"
    label="$tag"
  fi
  chmod 755 "$NEW_BIN"
  NEW_VERSION="$(binary_version "$NEW_BIN")"
  if [ -z "$NEW_VERSION" ]; then
    rm -rf "$NEW_DIR"
    die "the new binary ($label) does not run on this machine: nothing was changed"
  fi
  if [ -n "$BEFORE" ]; then
    info "Updating $BEFORE -> $NEW_VERSION"
  else
    info "Installing $NEW_VERSION"
  fi
}

ensure_user() {
  id "$SERVICE_USER" >/dev/null 2>&1 && return 0
  info "Creating the system user $SERVICE_USER"
  create_system_user
  id "$SERVICE_USER" >/dev/null 2>&1 || die "could not create the user $SERVICE_USER"
}

ensure_dirs() {
  mkdir -p "$STATE_DIR" "$CONFIG_DIR" "$BIN_DIR"
  chown "$SERVICE_USER:$SERVICE_USER" "$STATE_DIR"
  chmod 700 "$STATE_DIR"
}

random_password() {
  # 18 random bytes, base64 without the characters a shell or URL minds.
  head -c 18 /dev/urandom | base64 | tr -d '\n/+=' | cut -c1-20
}

# Written once: an existing file is the operator's, comments and all.
write_config_file() {
  if [ -f "$CONFIG_FILE" ]; then
    info "Keeping $CONFIG_FILE"
    return 0
  fi
  info "Writing $CONFIG_FILE"
  pw="$ADMIN_PASSWORD"
  if [ -z "$pw" ]; then
    pw="$(random_password)"
    GENERATED_PASSWORD="$pw"
  fi
  hash="$(printf '%s\n' "$pw" | "$NEW_BIN" hash-password)" || die "could not hash the admin password"
  umask 027
  cat > "$CONFIG_FILE" <<EOF
# pipelette configuration, written by install.sh on $(date -u +%Y-%m-%d).
# pipelette never writes this file. Servers and accounts are not here:
# they live in $STATE_DIR/pipelette.db and are edited in the admin UI.
# Every field: docs/CONFIGURATION.md.

state_dir: $STATE_DIR

log:
  level: info    # debug | info | warn | error
  format: text

admin:
  # Plain HTTP: keep it on a network you trust.
  listen: "$ADMIN_LISTEN"
  # Change it: read -rs p; printf '%s\\n' "\$p" | pipelette hash-password
  password: "$hash"
  session_hours: 8

files:
  quota_bytes: 67108864
EOF
  umask 022
  chown "root:$SERVICE_USER" "$CONFIG_FILE"
  chmod 640 "$CONFIG_FILE"
}

# A tar of the state directory (database, host keys) with the service
# stopped, so it is consistent; the newest BACKUPS_KEPT are kept.
backup_state() {
  BACKUP_FILE=""
  [ -n "$BEFORE" ] || return 0
  [ -f "$STATE_DIR/pipelette.db" ] || return 0
  [ "$BACKUPS_KEPT" != 0 ] || { warn "BACKUPS_KEPT=0: no snapshot before updating"; return 0; }
  dir="$STATE_DIR/backups"
  mkdir -p "$dir"
  chmod 700 "$dir"
  BACKUP_FILE="$dir/pre-$NEW_VERSION-$(date -u +%Y%m%d-%H%M%S).tar.gz"
  # Every entry but backups/, listed rather than --exclude'd: BusyBox tar
  # may be built without --exclude. The names are pipelette's own.
  # shellcheck disable=SC2046,SC2012
  (cd "$STATE_DIR" && tar -czf "$BACKUP_FILE" $(ls -A | grep -vx backups)) ||
    die "could not snapshot $STATE_DIR: the previous version was stopped, start it again with the service command"
  info "State backed up: $BACKUP_FILE"
  # Names are ours, without spaces: ls is safe here.
  # shellcheck disable=SC2012
  ls -1t "$dir"/pre-*.tar.gz 2>/dev/null | tail -n +$((BACKUPS_KEPT + 1)) | while read -r old; do
    rm -f "$old"
  done
}

# Copied beside the old one and renamed over it: the rename is atomic and
# the previous binary is kept for a rollback.
swap_binary() {
  if [ -f "$BINARY" ]; then
    cp -p "$BINARY" "$BINARY.previous"
  fi
  cp "$NEW_BIN" "$BINARY.new"
  chmod 755 "$BINARY.new"
  mv -f "$BINARY.new" "$BINARY"
  rm -rf "$NEW_DIR"
}

# The admin port from the configuration, or empty.
admin_addr() {
  sed -n '/^admin:/,/^[^ #]/s/^[[:space:]]*listen:[[:space:]]*"\{0,1\}\([^"#[:space:]]*\).*/\1/p' "$CONFIG_FILE" | head -1
}

# Up means: the service runs and, when the admin UI is on, it answers.
wait_ready() {
  addr="$(admin_addr)"
  url=""
  if [ -n "$addr" ]; then
    host="${addr%:*}"; port="${addr##*:}"
    case "$host" in ""|0.0.0.0|"[::]") host=127.0.0.1 ;; esac
    url="http://$host:$port/api/session"
  fi
  i=0
  while [ "$i" -lt "$BOOT_TIMEOUT" ]; do
    if service_running; then
      if [ -z "$url" ]; then
        # No admin UI to ask: running for three seconds will do.
        sleep 3
        service_running && { endline; return 0; }
      elif probe "$url"; then
        endline
        return 0
      fi
    fi
    tick
    sleep 1
    i=$((i + 1))
  done
  endline
  return 1
}

probe() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsS -o /dev/null --max-time 2 "$1" 2>/dev/null
  else
    wget -q -O /dev/null -T 2 "$1" 2>/dev/null
  fi
}

# The new version did not come up: the previous binary and state go back.
rollback() {
  fail "$NEW_VERSION did not come up"
  dump_logs
  service_stop
  if [ -f "$BINARY.previous" ]; then
    mv -f "$BINARY.previous" "$BINARY"
    if [ -n "${BACKUP_FILE:-}" ] && [ -f "$BACKUP_FILE" ]; then
      find "$STATE_DIR" -mindepth 1 -maxdepth 1 ! -name backups -exec rm -rf {} +
      tar -xzf "$BACKUP_FILE" -C "$STATE_DIR"
      chown -R "$SERVICE_USER:$SERVICE_USER" "$STATE_DIR"
      step "state restored from $BACKUP_FILE"
    fi
    if service_start && wait_ready; then
      warn "rolled back to $BEFORE"
    else
      fail "$BEFORE did not come back either"
    fi
  else
    fail "no previous version to go back to"
  fi
  return 1
}

print_summary() {
  printf '\n'
  info "${BOLD}pipelette $NEW_VERSION is running${NC}"
  addr="$(admin_addr)"
  if [ -n "$addr" ]; then
    host="${addr%:*}"
    case "$host" in
      # The address the default route leaves from: hostname -i answers
      # 127.0.1.1 on a container whose /etc/hosts says so.
      ""|0.0.0.0|"[::]") host="$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)"; host="${host:-<this host>}" ;;
    esac
    step "admin UI: http://$host:${addr##*:}/"
  fi
  if [ -n "$GENERATED_PASSWORD" ]; then
    warn "admin password (shown once, only its hash is stored): $GENERATED_PASSWORD"
  fi
  [ -n "$BEFORE" ] || step "a new database starts with the usual servers (22, 23, 2222, 2323, 5000-5002, 7, 9, 13, 19, 37) and a guest account"
  service_hints
}

main() {
  require_root
  [ -n "$BINARY_FILE" ] || detect_arch
  ensure_tools

  # Nothing that serves is touched until the new binary has run here.
  fetch_binary
  ensure_user
  ensure_dirs
  write_config_file
  service_install

  if [ -n "$BEFORE" ] && service_running; then
    info "Stopping $SERVICE_NAME"
    service_stop
  fi
  backup_state
  swap_binary

  info "Starting $SERVICE_NAME"
  ready=0
  if service_start && wait_ready; then
    ready=1
    rm -f "$BINARY.previous"
    print_summary
  else
    rollback || true
  fi
  [ "$ready" = 1 ]
}

[ "${INSTALL_SH_SOURCED:-0}" = 1 ] || main "$@"
