#!/usr/bin/env bash
# Installs HomeServerManager for the user who runs it (no root needed, except to open the firewall port):
# builds the binary into ~/.local/bin, asks for an app password, and starts a systemd user service that serves
# https://<this machine>:<port> on the local network. Each Linux user runs their own copy on their own port.
#
#   ./install.sh               install or update, on port 8787 or the next free one
#   ./install.sh --port 8790   install or update on a given port
#   ./install.sh --uninstall   stop and remove the service and binary (keeps ~/.config/homeservermanager)
set -euo pipefail

NAME=homeservermanager
BIN="$HOME/.local/bin/$NAME"
UNIT_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
UNIT="$UNIT_DIR/$NAME.service"
CONF="${XDG_CONFIG_HOME:-$HOME/.config}/$NAME"
PORT=""
ME=$(id -un) # $USER is not always set (su, containers), and set -u would stop the script

say() { printf '\033[1m==> %s\033[0m\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
	case "$1" in
	--port) PORT="${2:?--port needs a number}"; shift 2 ;;
	--uninstall)
		systemctl --user disable --now "$NAME.service" 2>/dev/null || true
		rm -f "$UNIT" "$BIN"
		systemctl --user daemon-reload || true
		say "Removed the service and $BIN. Your password and certificate stay in $CONF; delete that folder to remove them."
		exit 0 ;;
	-h | --help) sed -n '2,8p' "$0"; exit 0 ;;
	*) die "unknown option $1 (try --help)" ;;
	esac
done

[ "$(uname -s)" = Linux ] || die "HomeServerManager runs on Linux only"
[ "$(id -u)" -ne 0 ] || die "run this as the user whose files the dashboard should show, not as root"
systemctl --user show-environment >/dev/null 2>&1 || die "no systemd user session; log in as this user directly (not with su) and try again"
cd "$(dirname "$0")"
for c in ss ip curl; do command -v "$c" >/dev/null || die "$c is missing (Debian/Ubuntu: sudo apt install iproute2 curl)"; done
[ -f go.mod ] || die "run this from the HomeServerManager source folder"

# 1. Port: keep the one already installed, else the given one, else the first free one from 8787.
in_use() { ss -Htln "sport = :$1" | grep -q .; }
if [ -z "$PORT" ] && [ -f "$UNIT" ]; then
	PORT=$(sed -n 's/.*-addr 0\.0\.0\.0:\([0-9]*\).*/\1/p' "$UNIT")
fi
if [ -z "$PORT" ]; then
	PORT=8787
	while in_use "$PORT"; do PORT=$((PORT + 1)); done
fi
case "$PORT" in '' | *[!0-9]*) die "bad port '$PORT'" ;; esac
[ "$PORT" -ge 1024 ] && [ "$PORT" -le 65535 ] || die "port must be between 1024 and 65535"

[ -f "$CONF/password" ] || [ -t 0 ] || die "no password set yet; run this from a terminal so it can ask for one"

# 2. Build. Go 1.21 or newer can fetch the exact toolchain go.mod asks for (GOTOOLCHAIN=auto; some distros turn it off).
command -v go >/dev/null || die "Go is not installed. Install it (Debian/Ubuntu: sudo apt install golang-go, Fedora: sudo dnf install golang) or see https://go.dev/dl/, then run this again"
GOV=$(go env GOVERSION | sed 's/^go//')
[ "$(printf '%s\n1.21\n' "$GOV" | sort -V | head -1)" = 1.21 ] || die "Go $GOV is too old; install Go 1.21 or newer (https://go.dev/dl/)"
say "Building with Go $GOV (it may download a newer Go toolchain the first time)"
VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
mkdir -p "$(dirname "$BIN")"
GOTOOLCHAIN=auto go build -trimpath -ldflags "-X main.version=$VERSION" -o "$BIN.new" ./cmd/homeservermanager
mv -f "$BIN.new" "$BIN"

# 3. App password, asked once. It is separate from the Linux login password.
if [ ! -f "$CONF/password" ]; then
	say "Choose the password for signing in to the dashboard (at least 8 characters)"
	"$BIN" passwd
fi

# 4. Service: starts at boot (lingering) and restarts if it crashes.
mkdir -p "$UNIT_DIR"
cat >"$UNIT" <<EOF
[Unit]
Description=HomeServerManager for $ME

[Service]
ExecStart="$BIN" serve -addr 0.0.0.0:$PORT
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
EOF
systemctl --user daemon-reload
systemctl --user enable "$NAME.service" >/dev/null 2>&1
if systemctl --user is-active -q "$NAME.service"; then
	systemctl --user restart "$NAME.service"
else
	in_use "$PORT" && die "port $PORT is taken by another program; run again with --port <another port>"
	systemctl --user start "$NAME.service"
fi
if [ "$(loginctl show-user "$ME" -p Linger --value 2>/dev/null)" != yes ]; then
	loginctl enable-linger "$ME" || echo "warning: could not turn on lingering; the dashboard starts only after $ME logs in (ask an admin: sudo loginctl enable-linger $ME)"
fi

# 5. Firewall: open the port if firewalld or ufw is running (needs sudo).
fw=""
if systemctl is-active -q firewalld 2>/dev/null; then
	firewall-cmd -q --query-port="$PORT/tcp" 2>/dev/null || fw="firewall-cmd --permanent --add-port=$PORT/tcp && firewall-cmd --reload"
elif command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "Status: active"; then
	fw="ufw allow $PORT/tcp"
fi
if [ -n "$fw" ]; then
	say "Opening port $PORT/tcp in the firewall (sudo may ask for your password)"
	if ! { [ -t 0 ] && sudo sh -c "$fw"; }; then
		echo "warning: the port is still closed, so other computers cannot connect. Run: sudo sh -c '$fw'"
	fi
fi

# 6. Wait until it answers, then print what to type on the other computer.
for _ in $(seq 20); do
	curl -skf "https://127.0.0.1:$PORT/api/health" >/dev/null && break
	sleep 0.5
done
curl -skf "https://127.0.0.1:$PORT/api/health" >/dev/null || die "the service did not start; see: journalctl --user -u $NAME -n 50"
FP=$(openssl x509 -in "$CONF/cert.pem" -noout -fingerprint -sha256 2>/dev/null | cut -d= -f2 || true)

echo
say "HomeServerManager is running for $ME on port $PORT. Open one of these on a computer in the same network:"
ip -4 -o addr show scope global | awk '$2 !~ /^(docker|br-|veth|virbr|tun|wg|tailscale)/ {split($4, a, "/"); print "    https://" a[1] ":'"$PORT"'"}'
echo "    https://$(hostname).local:$PORT   (if the computer resolves .local names)"
echo
echo "The browser warns that the certificate is not trusted: the server made it itself. Before you accept, check that"
echo "the browser's SHA-256 fingerprint for it matches this one:"
echo "    ${FP:-(install openssl to print it, or see: journalctl --user -u $NAME | grep fingerprint)}"
command -v ffmpeg >/dev/null || echo "note: ffmpeg is not installed, so Files shows no video previews"
command -v pdftoppm >/dev/null || echo "note: pdftoppm (poppler-utils) is not installed, so Files shows no PDF previews"
