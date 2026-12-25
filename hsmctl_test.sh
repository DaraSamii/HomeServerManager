#!/usr/bin/env bash
# Checks how hsmctl treats a service on the network (HTTPS) and one behind a reverse proxy (plain HTTP on 127.0.0.1).
# Runs with stub commands in a temporary folder; it touches no real service or firewall.
set -euo pipefail
cd "$(dirname "$0")"
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/etc/homeservermanager" "$T/etc/systemd/system"
printf 'PORT=8787\nUSERS=demo\nSRC=/nowhere\n' >"$T/etc/homeservermanager/homeservermanager.conf"
touch "$T/etc/systemd/system/homeservermanager.service"
cat >"$T/bin/systemctl" <<'S'
#!/bin/sh
[ "$1" = show ] && echo "{ argv[]=homeservermanager serve -addr $ADDR:\${PORT} ; }"
exit 0
S
cat >"$T/bin/curl" <<'S'
#!/bin/sh
case "$2" in "$SCHEME"://127.0.0.1:8787/api/health) exit 0 ;; esac
exit 1
S
cat >"$T/bin/firewall-cmd" <<'S'
#!/bin/sh
echo "$*" >>"$FWLOG"
case "$*" in *--query-port*) exit 1 ;; esac
S
printf '#!/bin/sh\n' >"$T/bin/sleep"
cp "$T/bin/sleep" "$T/bin/openssl"
chmod +x "$T"/bin/*
export PATH="$T/bin:$PATH" DESTDIR="$T" FWLOG="$T/fw"
fail() { echo "FAIL: $*" >&2; exit 1; }

: >"$FWLOG"
export ADDR=127.0.0.1 SCHEME=http
./hsmctl restart >/dev/null 2>&1 || fail "restart behind a proxy"
./hsmctl wait-up 8787 || fail "wait-up behind a proxy"
[[ "$(./hsmctl url 2>/dev/null)" == *"reverse proxy"* ]] || fail "url behind a proxy"
./hsmctl firewall open 8787
[ ! -s "$FWLOG" ] || fail "opened the firewall for a loopback service"

export ADDR=0.0.0.0 SCHEME=https
./hsmctl restart >/dev/null 2>&1 || fail "restart on the network"
[[ "$(./hsmctl url 2>/dev/null)" == *"https://"* ]] || fail "url on the network"
./hsmctl firewall open 8787
grep -q -- --add-port=8787/tcp "$FWLOG" || fail "did not open the firewall"
SCHEME=none
if ./hsmctl restart >/dev/null 2>&1; then fail "restart passed with no answer"; fi

# The firewall step of install.sh, with ufw instead of firewalld.
cat >"$T/bin/systemctl" <<'S'
#!/bin/sh
[ "$1" = show ] && echo "{ argv[]=homeservermanager serve -addr $ADDR:\${PORT} ; }"
[ "$1" != is-active ]
S
cat >"$T/bin/ufw" <<'S'
#!/bin/sh
[ "$1" = status ] && { echo "$UFW"; [ -n "$UFW" ]; exit; }
echo "$*" >>"$FWLOG"
S
printf '#!/bin/sh\necho port 2222\n' >"$T/bin/sshd"
chmod +x "$T"/bin/*
export UFW="Status: active"
: >"$FWLOG"
./hsmctl firewall install 8787 8787
UFW="Status: inactive" ./hsmctl firewall install 8787 8787
[ ! -s "$FWLOG" ] || fail "an update changed the firewall: $(cat "$FWLOG")"
./hsmctl firewall install 8790 8787
./hsmctl firewall install 8787 ""
grep -q '^allow from 192.168.0.0/16 to any port 8787 ' "$FWLOG" || fail "first install did not open the port for the LAN"
if grep -Eq '^allow [0-9]|port (22|2222) |enable' "$FWLOG"; then fail "opened a port to everyone or changed SSH with ufw on: $(cat "$FWLOG")"; fi
: >"$FWLOG"
if UFW="" ./hsmctl firewall install 8787 "" 2>/dev/null; then fail "went on without knowing the ufw status"; fi
[ ! -s "$FWLOG" ] || fail "changed the firewall without knowing its status"
UFW="Status: inactive" ./hsmctl firewall install 8787 "" >/dev/null
[ "$(tr '\n' ';' <"$FWLOG")" = "allow 2222/tcp;allow 22/tcp;--force enable;" ] || fail "first install with ufw off: $(cat "$FWLOG")"

# install.sh must not take an update for a first install when the settings file has lost its port.
for c in ss ip gcc go ffmpeg pdftoppm; do ln -sf sleep "$T/bin/$c"; done
sed -i '/^PORT=/d' "$T/etc/homeservermanager/homeservermanager.conf"
if out=$(./install.sh --port 8787 2>&1); then fail "updated without knowing the old port"; fi
[[ $out == *"no PORT= line"* ]] || fail "update without the old port: $out"
echo "hsmctl: ok"
