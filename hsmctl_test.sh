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
echo "hsmctl: ok"
