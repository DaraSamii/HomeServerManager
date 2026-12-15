#!/usr/bin/env bash
# Installs HomeServerManager as a system service: one copy runs as root on one port, and each allowed Linux user
# signs in with their own user name and password and gets their own files and terminal. Run it as a normal user
# with sudo rights from the source folder; it asks for your sudo password.
#
#   ./install.sh                    install or update, on port 8787 or the next free one, for you
#   ./install.sh --users dara,parsa which Linux users may sign in (default: you, or the list already installed)
#   ./install.sh --port 8790        install or update on a given port
#   ./install.sh --uninstall        remove everything it installed (users' files are not touched)
#
# Afterwards, control it with hsmctl: status, start, stop, restart, port N, users [add|remove NAME], config,
# logs [-f], update, version, uninstall. Settings live in /etc/homeservermanager/homeservermanager.conf.
set -euo pipefail

NAME=homeservermanager
ROOT=${DESTDIR:-} # test hook: install below this folder, with no sudo and no service start
BIN="$ROOT/usr/local/bin/$NAME"
CTL="$ROOT/usr/local/bin/hsmctl"
UNIT="$ROOT/etc/systemd/system/$NAME.service"
CONF="$ROOT/etc/$NAME/$NAME.conf"
PAMF="$ROOT/etc/pam.d/$NAME"
ROT="$ROOT/etc/logrotate.d/$NAME"
PORT=""
USERS=""
SUDO=sudo
[ "$(id -u)" -eq 0 ] || [ -n "$ROOT" ] && SUDO=""
[ -n "$ROOT" ] && echo "note: DESTDIR is set, so this is a test install into $ROOT (unset DESTDIR for a real one)" >&2

say() { printf '\033[1m==> %s\033[0m\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
	case "$1" in
	--port) PORT="${2:?--port needs a number}"; shift 2 ;;
	--users) USERS="${2:?--users needs a list like dara,parsa}"; shift 2 ;;
	--uninstall) exec "$(dirname "$0")/hsmctl" uninstall ;;
	-h | --help) sed -n '2,12p' "$0"; exit 0 ;;
	*) die "unknown option $1 (try --help)" ;;
	esac
done

[ "$(id -u)" -eq 0 ] && [ -n "${SUDO_USER:-}" ] && die "run ./install.sh without sudo: it builds as you and calls sudo itself"
[ "$(uname -s)" = Linux ] || die "HomeServerManager runs on Linux only"
cd "$(dirname "$0")"
[ -f go.mod ] || die "run this from the HomeServerManager source folder"
command -v systemctl >/dev/null || die "systemd is missing; HomeServerManager runs as a systemd service"
# Find every missing package, then install them all with apt or dnf. Each entry: command, Debian/Ubuntu package, Fedora package.
apt="" dnf=""
for x in ss:iproute2:iproute ip:iproute2:iproute curl:curl:curl gcc:gcc:gcc go:golang-go:golang; do
	IFS=: read -r c a d <<<"$x"
	command -v "$c" >/dev/null || { [[ " $apt " == *" $a "* ]] || apt+=" $a"; [[ " $dnf " == *" $d "* ]] || dnf+=" $d"; }
done
[ -f /usr/include/security/pam_appl.h ] || { apt+=" libpam0g-dev"; dnf+=" pam-devel"; }
[ -n "$SUDO" ] && { command -v sudo >/dev/null || die "sudo is missing; run this as root instead"; }
if [ -n "$apt" ]; then
	if [ -z "$ROOT" ] && command -v apt-get >/dev/null; then
		say "Installing missing packages:$apt (sudo may ask for your password)"
		$SUDO apt-get update -q && $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -q $apt || die "could not install:$apt"
	elif [ -z "$ROOT" ] && command -v dnf >/dev/null; then
		say "Installing missing packages:$dnf (sudo may ask for your password)"
		$SUDO dnf install -y $dnf || die "could not install:$dnf"
	else
		die "missing packages; install them, then run this again:
    Debian/Ubuntu: sudo apt install$apt
    Fedora:        sudo dnf install$dnf"
	fi
	hash -r # find the commands just installed
fi

# 1. Users and port: keep what is installed unless told otherwise.
OLD_PORT=""
if [ -f "$CONF" ]; then
	OLD_PORT=$(sed -n 's/^PORT=//p' "$CONF")
	[ -n "$USERS" ] || USERS=$(sed -n 's/^USERS=//p' "$CONF")
elif [ -f "$UNIT" ]; then # installed before the settings file existed: the values sit in the unit
	OLD_PORT=$(sed -n 's/.*-addr 0\.0\.0\.0:\([0-9]*\).*/\1/p' "$UNIT")
	[ -n "$USERS" ] || USERS=$(sed -n 's/.*-users \([^ ]*\).*/\1/p' "$UNIT")
fi
[ -n "$PORT" ] || PORT=$OLD_PORT
[ -n "$USERS" ] || USERS=$(id -un)
list="" # rebuilt from the checked names, so "a b", "a,,b" and repeats become a clean a,b
for u in ${USERS//,/ }; do
	./hsmctl check-user "$u"
	[[ ",$list," == *",$u,"* ]] || list+=",$u"
done
USERS=${list#,}
[ -n "$USERS" ] || die "--users is empty"

in_use() { [ -n "$(ss -Htln "sport = :$1")" ]; }
if [ -z "$PORT" ]; then
	PORT=8787
	while in_use "$PORT"; do PORT=$((PORT + 1)); done
fi
case "$PORT" in '' | *[!0-9]*) die "bad port '$PORT'" ;; esac
[ "$PORT" -ge 1024 ] && [ "$PORT" -le 65535 ] || die "port must be between 1024 and 65535"
if [ "$PORT" != "$OLD_PORT" ] && in_use "$PORT"; then die "port $PORT is taken by another program; run again with --port <another port>"; fi

# 2. Build as you, not as root. Go 1.21 or newer can fetch the toolchain go.mod asks for (GOTOOLCHAIN=auto; some distros turn it off).
GOV=$(go env GOVERSION | sed 's/^go//')
[ "$(printf '%s\n1.21\n' "$GOV" | sort -V | head -1)" = 1.21 ] || die "Go $GOV is too old; install Go 1.21 or newer (https://go.dev/dl/)"
say "Building with Go $GOV (it may download a newer Go toolchain the first time)"
VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
mkdir -p bin
CGO_ENABLED=1 GOTOOLCHAIN=auto go build -trimpath -ldflags "-X main.version=$VERSION" -o bin/$NAME ./cmd/homeservermanager

# 3. Install the files. `install` makes new files, so SELinux gives them the folder's label, not the home folder's.
say "Installing (sudo may ask for your password)"
$SUDO mkdir -p "$(dirname "$BIN")" "$(dirname "$UNIT")" "$(dirname "$PAMF")" "$(dirname "$ROT")" "$(dirname "$CONF")"
$SUDO install -m 0755 bin/$NAME "$BIN"
$SUDO install -m 0755 hsmctl "$CTL"

# PAM: the same checks as a normal login (password, expiry, locked accounts), from the distribution's own stack.
if [ -f /etc/pam.d/password-auth ]; then
	pam="auth include password-auth
account include password-auth"
elif [ -f /etc/pam.d/common-auth ]; then
	pam="auth include common-auth
account include common-account"
else
	die "found neither /etc/pam.d/password-auth nor /etc/pam.d/common-auth; write $PAMF by hand"
fi
printf '#%%PAM-1.0\n# HomeServerManager sign-in; written by install.sh\n%s\n' "$pam" | $SUDO tee "$PAMF" >/dev/null

# Settings: the service reads them at every start (EnvironmentFile=), and hsmctl changes them.
$SUDO tee "$CONF" >/dev/null <<EOF
# HomeServerManager settings, read by the service when it starts.
# Change them with hsmctl (port N, users add|remove NAME). After editing by hand, run: hsmctl restart
PORT=$PORT
USERS=$USERS
# The source folder, used by hsmctl update
SRC=$PWD
EOF

# Service. No ProtectSystem, PrivateTmp or NoNewPrivileges: the terminal runs users' shells, and sudo must work there.
$SUDO tee "$UNIT" >/dev/null <<EOF
[Unit]
Description=HomeServerManager dashboard
After=network-online.target
Wants=network-online.target

[Service]
EnvironmentFile=/etc/$NAME/$NAME.conf
ExecStart="/usr/local/bin/$NAME" serve -addr 0.0.0.0:\${PORT} -users \${USERS}
Restart=on-failure
RestartSec=3
RuntimeDirectory=$NAME
RuntimeDirectoryMode=0700
StateDirectory=$NAME
StateDirectoryMode=0700
LogsDirectory=$NAME
LogsDirectoryMode=0750

[Install]
WantedBy=multi-user.target
EOF

$SUDO tee "$ROT" >/dev/null <<EOF
/var/log/$NAME/*.log {
	weekly
	rotate 8
	compress
	delaycompress
	missingok
	notifempty
	copytruncate
}
EOF

[ -n "$ROOT" ] && { say "Installed below $ROOT (test run: no service started)"; exit 0; }

# 4. Remove the older per-user install (one copy per user, with an app password), if this user has one.
if [ -f "$HOME/.config/systemd/user/$NAME.service" ]; then
	say "Removing your older per-user install"
	systemctl --user disable --now "$NAME.service" 2>/dev/null || true
	rm -f "$HOME/.config/systemd/user/$NAME.service" "$HOME/.local/bin/$NAME"
	systemctl --user daemon-reload 2>/dev/null || true
	echo "note: its app password and certificate stay in ~/.config/$NAME; they are not used any more"
fi

# 5. Start, open the firewall, and wait until it answers.
$SUDO systemctl daemon-reload
"$CTL" firewall open "$PORT" || echo "warning: could not open port $PORT in the firewall, so other computers cannot connect"
if [ -n "$OLD_PORT" ] && [ "$OLD_PORT" != "$PORT" ]; then "$CTL" firewall close "$OLD_PORT"; fi
if [ -n "$OLD_PORT" ] && ! systemctl is-enabled -q "$NAME" 2>/dev/null && ! systemctl is-active -q "$NAME"; then
	say "Updated. The service was turned off (hsmctl stop), so it stays off; run 'hsmctl start' to turn it on."
	exit 0
fi
$SUDO systemctl enable -q "$NAME"
if systemctl is-active -q "$NAME"; then $SUDO systemctl restart "$NAME"; else $SUDO systemctl start "$NAME"; fi
for _ in $(seq 20); do
	curl -skf "https://127.0.0.1:$PORT/api/health" >/dev/null && break
	sleep 0.5
done
curl -skf "https://127.0.0.1:$PORT/api/health" >/dev/null || die "the service did not start; see: hsmctl logs, or journalctl -u $NAME -n 50"

echo
say "HomeServerManager is running on port $PORT. These users can sign in: $USERS"
"$CTL" url
echo
cat <<EOF
It runs in the background as the system service '$NAME' and starts at every boot. Control it with hsmctl:
  hsmctl status                  is it running, and where
  hsmctl stop | start | restart  turn it off (also at boot), turn it on, restart it
  hsmctl port 8790               move it to another port
  hsmctl users add NAME          let another Linux user sign in (also: users, users remove NAME)
  hsmctl config                  show the settings in /etc/$NAME/$NAME.conf
  hsmctl logs [-f]               read or follow the log, /var/log/$NAME/$NAME.log
  hsmctl update                  get the newest version with git and reinstall
  hsmctl uninstall               remove it (users' files stay)
EOF
command -v ffmpeg >/dev/null || echo "note: ffmpeg is not installed, so Files shows no video previews"
command -v pdftoppm >/dev/null || echo "note: pdftoppm (poppler-utils) is not installed, so Files shows no PDF previews"
