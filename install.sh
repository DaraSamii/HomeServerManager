#!/usr/bin/env bash
# Install HomeServerManager as a system service. Run it as a normal user with sudo rights.
#
#   ./install.sh                install or update (port 8787 or the next free port)
#   ./install.sh --port 8790    use this port
#   ./install.sh --users a,b    Linux users who can sign in (default: you, or the current list)
#   ./install.sh --uninstall    remove it (users' files stay)
#
# After install, use hsmctl (hsmctl help).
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
[ -n "$ROOT" ] && echo "note: DESTDIR is set: test install into $ROOT" >&2

say() { printf '\033[1m==> %s\033[0m\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
	case "$1" in
	--port) PORT="${2:?--port needs a number}"; shift 2 ;;
	--users) USERS="${2:?--users needs a list, e.g. user1,user2}"; shift 2 ;;
	--uninstall) exec "$(dirname "$0")/hsmctl" uninstall ;;
	-h | --help) sed -n '2,9s/^# \{0,1\}//p' "$0"; exit 0 ;;
	*) die "unknown option $1 (see --help)" ;;
	esac
done

[ "$(id -u)" -eq 0 ] && [ -n "${SUDO_USER:-}" ] && die "do not use sudo: run ./install.sh as your normal user"
[ "$(uname -s)" = Linux ] || die "Linux only"
cd "$(dirname "$0")"
[ -f go.mod ] || die "run this from the HomeServerManager source folder"
command -v systemctl >/dev/null || die "systemd not found"
# Find every missing package, then install them all with apt or dnf. Each entry: command, Debian/Ubuntu package, Fedora package.
apt="" dnf=""
for x in ss:iproute2:iproute ip:iproute2:iproute curl:curl:curl gcc:gcc:gcc go:golang-go:golang ffmpeg:ffmpeg:ffmpeg-free pdftoppm:poppler-utils:poppler-utils; do
	IFS=: read -r c a d <<<"$x"
	command -v "$c" >/dev/null || { [[ " $apt " == *" $a "* ]] || apt+=" $a"; [[ " $dnf " == *" $d "* ]] || dnf+=" $d"; }
done
[ -f /usr/include/security/pam_appl.h ] || { apt+=" libpam0g-dev"; dnf+=" pam-devel"; }
# Without firewalld, ufw guards the port (step 5). It is in /usr/sbin, which a normal user's PATH may not have.
systemctl is-active -q firewalld 2>/dev/null || command -v ufw >/dev/null || [ -x /usr/sbin/ufw ] || { apt+=" ufw"; dnf+=" ufw"; }
[ -n "$SUDO" ] && { command -v sudo >/dev/null || die "sudo not found: run as root instead"; }
if [ -n "$apt" ]; then
	if [ -z "$ROOT" ] && command -v apt-get >/dev/null; then
		say "Installing packages:$apt"
		$SUDO apt-get update -q && $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y -q $apt || die "could not install:$apt"
	elif [ -z "$ROOT" ] && command -v dnf >/dev/null; then
		say "Installing packages:$dnf"
		$SUDO dnf install -y $dnf || die "could not install:$dnf"
	else
		die "missing packages. Install them, then run again:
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
[ -n "$USERS" ] || die "user list is empty"

in_use() { [ -n "$(ss -Htln "sport = :$1")" ]; }
if [ -z "$PORT" ]; then
	PORT=8787
	while in_use "$PORT"; do PORT=$((PORT + 1)); done
fi
case "$PORT" in '' | *[!0-9]*) die "bad port '$PORT'" ;; esac
[ "$PORT" -ge 1024 ] && [ "$PORT" -le 65535 ] || die "port must be between 1024 and 65535"
if [ "$PORT" != "$OLD_PORT" ] && in_use "$PORT"; then die "port $PORT is in use: use --port N"; fi

# 2. Build as you, not as root. Go 1.21 or newer can fetch the toolchain go.mod asks for (GOTOOLCHAIN=auto; some distros turn it off).
GOV=$(go env GOVERSION | sed 's/^go//')
[ "$(printf '%s\n1.21\n' "$GOV" | sort -V | head -1)" = 1.21 ] || die "Go $GOV is too old: install Go 1.21 or newer (https://go.dev/dl/)"
say "Building (the first build may download a Go toolchain)"
VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
mkdir -p bin
CGO_ENABLED=1 GOTOOLCHAIN=auto go build -trimpath -ldflags "-X main.version=$VERSION" -o bin/$NAME ./cmd/homeservermanager

# 3. Install the files. `install` makes new files, so SELinux gives them the folder's label, not the home folder's.
say "Installing files"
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
	die "no /etc/pam.d/password-auth or common-auth: write $PAMF by hand"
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

[ -n "$ROOT" ] && { say "Test install done in $ROOT. No service started."; exit 0; }

# 4. Remove the older per-user install (one copy per user, with an app password), if this user has one.
if [ -f "$HOME/.config/systemd/user/$NAME.service" ]; then
	say "Removing the old per-user install"
	systemctl --user disable --now "$NAME.service" 2>/dev/null || true
	rm -f "$HOME/.config/systemd/user/$NAME.service" "$HOME/.local/bin/$NAME"
	systemctl --user daemon-reload 2>/dev/null || true
	echo "note: ~/.config/$NAME is not used any more. You can delete it."
fi

# 5. Start, open the firewall, and wait until it answers.
$SUDO systemctl daemon-reload
# Without firewalld: turn on ufw (deny other incoming), SSH allowed first so this session and later logins keep working.
if ! systemctl is-active -q firewalld 2>/dev/null; then
	ssh_ports="$($SUDO sshd -T 2>/dev/null | awk '/^port /{print $2}' || true) 22"
	for p in $ssh_ports; do $SUDO ufw allow "$p/tcp" >/dev/null || die "could not allow SSH in ufw"; done
	ufw_was=$($SUDO env LC_ALL=C ufw status)
	$SUDO ufw --force enable >/dev/null || die "could not enable ufw"
	if [[ $ufw_was == *inactive* ]]; then
		say "Turned on the ufw firewall. Allowed: SSH, and port $PORT from the LAN."
		# Other services listening on the network are now blocked: say which, and how to allow them.
		others=$(ss -tlnH | awk '{print $4}' | LC_ALL=C grep -Ev '^(127\.|\[::1\])' | sed 's/.*://' | sort -un | LC_ALL=C grep -vxE "$(echo $ssh_ports | tr ' ' '|')|$PORT${OLD_PORT:+|$OLD_PORT}" | tr '\n' ' ' || true)
		[ -n "$others" ] && echo "note: ufw now blocks these listening TCP ports: $others
      Allow one from the LAN: sudo ufw allow from 192.168.0.0/16 to any port N proto tcp"
	fi
fi
"$CTL" firewall open "$PORT" || echo "warning: could not open port $PORT in the firewall"
if [ -n "$OLD_PORT" ] && [ "$OLD_PORT" != "$PORT" ]; then "$CTL" firewall close "$OLD_PORT"; fi
if [ -n "$OLD_PORT" ] && ! systemctl is-enabled -q "$NAME" 2>/dev/null && ! systemctl is-active -q "$NAME"; then
	say "Updated. The service is off. Start it with: hsmctl start"
	exit 0
fi
$SUDO systemctl enable -q "$NAME"
if systemctl is-active -q "$NAME"; then $SUDO systemctl restart "$NAME"; else $SUDO systemctl start "$NAME"; fi
for _ in $(seq 20); do
	curl -skf "https://127.0.0.1:$PORT/api/health" >/dev/null && break
	sleep 0.5
done
curl -skf "https://127.0.0.1:$PORT/api/health" >/dev/null || die "the service did not start. See: hsmctl logs"

echo
say "Running on port $PORT. Users: $USERS"
"$CTL" url
echo
echo "It starts at boot. Manage it with hsmctl (hsmctl help). Add a user: hsmctl users add NAME"
